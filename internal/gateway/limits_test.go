package gateway

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func TestReadJSONBodyAcceptsNormalRequest(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	body, err := readJSONBody(httptest.NewRecorder(), request)
	if err != nil {
		t.Fatal(err)
	}
	if body["model"] != "gpt-4o" {
		t.Errorf("model = %v", body["model"])
	}
}

func TestReadJSONBodyRejectsComplexJSON(t *testing.T) {
	t.Run("many nodes", func(t *testing.T) {
		values := make([]string, 200_000)
		for i := range values {
			values[i] = "0"
		}
		payload := `{"model":"gpt-4o","values":[` + strings.Join(values, ",") + `]}`
		request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(payload))
		_, err := readJSONBody(httptest.NewRecorder(), request)
		if !errors.Is(err, errJSONTooComplex) {
			t.Fatalf("err = %v, want %v", err, errJSONTooComplex)
		}
	})

	t.Run("deep nesting", func(t *testing.T) {
		var payload strings.Builder
		for i := 0; i < 80; i++ {
			payload.WriteString(`{"a":`)
		}
		payload.WriteString("1")
		for i := 0; i < 80; i++ {
			payload.WriteString("}")
		}
		request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(payload.String()))
		_, err := readJSONBody(httptest.NewRecorder(), request)
		if !errors.Is(err, errJSONTooComplex) {
			t.Fatalf("err = %v, want %v", err, errJSONTooComplex)
		}
	})
}

func TestReadAdminBodyRejectsTrailingData(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/admin", strings.NewReader(`{"action":"list"} {}`))
	_, err := readAdminBody(httptest.NewRecorder(), request)
	if err == nil || !strings.Contains(err.Error(), "trailing data") {
		t.Fatalf("err = %v, want trailing data error", err)
	}

	request = httptest.NewRequest(http.MethodPost, "/admin", strings.NewReader(`{"action":"list"}`+"\n"))
	data, err := readAdminBody(httptest.NewRecorder(), request)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"action":"list"}`+"\n" {
		t.Errorf("data = %q", data)
	}
}

func TestReadSSEEventRejectsLongLine(t *testing.T) {
	previous := maxSSELineBytes
	maxSSELineBytes = 64
	defer func() { maxSSELineBytes = previous }()

	reader := bufio.NewReader(strings.NewReader("data: " + strings.Repeat("x", 128) + "\n\n"))
	event, err := readSSEEvent(reader, maxStreamBytes)
	if !errors.Is(err, errSSELineTooLong) {
		t.Fatalf("err = %v, want %v", err, errSSELineTooLong)
	}
	if event.data != "" {
		t.Errorf("event data = %q", event.data)
	}
}

func TestReadSSEEventStopsAtBudget(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader(strings.Repeat("data: "+strings.Repeat("x", 64)+"\n", 100)))
	event, err := readSSEEvent(reader, 128)
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("err = %v, want %v", err, errResponseTooLarge)
	}
	if event.data != "" {
		t.Errorf("event data = %q", event.data)
	}
}

func TestRelayStreamRejectsOversizedStream(t *testing.T) {
	previous := maxStreamBytes
	maxStreamBytes = 1024
	defer func() { maxStreamBytes = previous }()

	const chunks = 50
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		content := strings.Repeat("x", 512)
		for i := 0; i < chunks; i++ {
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%q}}]}\n\n", content)
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	response, err := http.Post(upstream.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()

	gateway := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	route := &provider.Route{
		Provider:   &provider.Provider{ID: "openai"},
		Model:      &provider.Model{ID: "gpt-4o"},
		UpstreamID: "gpt-4o",
		Target:     types.FormatOpenAI,
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	_, committed, err := gateway.relayStream(recorder, request, response.Body, route, response.Header, types.FormatOpenAI, 1, false, 0, &streamSession{})
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("err = %v, want %v", err, errResponseTooLarge)
	}
	if !committed {
		t.Fatal("expected the stream to commit before the cap")
	}
	if recorder.Body.Len() >= chunks*512 {
		t.Errorf("retained %d bytes of %d sent", recorder.Body.Len(), chunks*512)
	}
}

func TestRecordStreamChunkCapsPartial(t *testing.T) {
	session := &streamSession{}
	text := strings.Repeat("a", 1024)
	chunk := map[string]any{
		"choices": []any{map[string]any{
			"index": 0,
			"delta": map[string]any{"content": text},
		}},
	}
	for i := 0; i < 300; i++ {
		recordStreamChunk(types.FormatOpenAI, chunk, session)
	}
	if session.partial.Len() > maxPartialBytes {
		t.Errorf("partial len = %d, want <= %d", session.partial.Len(), maxPartialBytes)
	}
	if !session.disqualified {
		t.Error("session was not disqualified after exceeding the partial cap")
	}
}

func TestFailRouteCapsHealthEntries(t *testing.T) {
	gateway := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	models := make([]provider.Model, 5000)
	for i := range models {
		models[i] = provider.Model{ID: "model-" + strconv.Itoa(i)}
	}
	definition := &provider.Provider{ID: "cap", Models: models}
	for i := range models {
		model := models[i]
		gateway.failRoute(&provider.Route{Provider: definition, Model: &model, UpstreamID: model.ID}, time.Minute)
	}
	if len(gateway.health) != maxRouteHealthEntries {
		t.Fatalf("health entries = %d, want %d", len(gateway.health), maxRouteHealthEntries)
	}
}

func TestFailRouteIgnoresSynthesizedModel(t *testing.T) {
	gateway := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	route := &provider.Route{
		Provider:   &provider.Provider{ID: "known", Models: []provider.Model{{ID: "catalog-model"}}},
		Model:      &provider.Model{ID: "synthesized-model"},
		UpstreamID: "synthesized-model",
	}
	for i := 0; i < 3; i++ {
		gateway.failRoute(route, time.Minute)
	}
	if len(gateway.health) != 0 {
		t.Fatalf("health entries = %d, want 0", len(gateway.health))
	}
}

func TestFailRouteSweepsIdleEntries(t *testing.T) {
	gateway := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	idle := &provider.Route{
		Provider:   &provider.Provider{ID: "p", Models: []provider.Model{{ID: "idle"}}},
		Model:      &provider.Model{ID: "idle"},
		UpstreamID: "idle",
	}
	gateway.failRoute(idle, time.Minute)
	idleKey := routeHealthKey(idle)
	gateway.health[idleKey].lastSeen = time.Now().Add(-routeHealthIdleTTL - time.Minute)

	active := &provider.Route{
		Provider:   &provider.Provider{ID: "p", Models: []provider.Model{{ID: "active"}}},
		Model:      &provider.Model{ID: "active"},
		UpstreamID: "active",
	}
	gateway.failRoute(active, time.Minute)
	if _, ok := gateway.health[idleKey]; ok {
		t.Fatal("idle entry was not swept")
	}
	if len(gateway.health) != 1 {
		t.Errorf("health entries = %d, want 1", len(gateway.health))
	}
}
