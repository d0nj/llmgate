package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"llmgate/internal/provider"
)

func setGatewaySettings(g *Gateway, mutate func(*gatewaySettings)) {
	g.settingsMu.Lock()
	defer g.settingsMu.Unlock()
	settings := g.settingsCache
	mutate(&settings)
	g.settingsCache = settings
	g.settingsLoaded = time.Now().Add(time.Hour)
}

func setTestCombo(t *testing.T, g *Gateway, sessionSecret, name string, models ...string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"action":   "set-combo",
		"name":     name,
		"strategy": "ordered",
		"models":   models,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := adminPost(t, g, sessionSecret, string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("set-combo status = %d body = %s", rec.Code, rec.Body.String())
	}
}

type attemptRow struct {
	Attempt      int
	Status       int
	Outcome      string
	Class        string
	RetryAfterMS int64
	Error        string
}

func countAttempts(t *testing.T, path string) []attemptRow {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT attempt, status, outcome, COALESCE(error_class, ''), retry_after_ms, COALESCE(error, '')
		FROM request_attempts ORDER BY attempt`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	var attempts []attemptRow
	for rows.Next() {
		var item attemptRow
		if err := rows.Scan(&item.Attempt, &item.Status, &item.Outcome, &item.Class, &item.RetryAfterMS, &item.Error); err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, item)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return attempts
}

func TestStreamFallsBackBeforeContent(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	var firstCalls, secondCalls atomic.Int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: error\ndata: {\"error\":{\"message\":\"stream failed before content\"}}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"recovered\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	defer second.Close()

	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, sessionSecret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"content":"recovered"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	if got := rec.Header().Get("x-llmgate-fallback"); got != "true" {
		t.Errorf("x-llmgate-fallback = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-fallback-from"); got != "gpt-4o" {
		t.Errorf("x-llmgate-fallback-from = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got != "3" {
		t.Errorf("x-llmgate-attempts = %q, want 3", got)
	}
	if firstCalls.Load() != 2 || secondCalls.Load() != 1 {
		t.Errorf("calls = %d/%d, want 2/1", firstCalls.Load(), secondCalls.Load())
	}

	attempts := countAttempts(t, st.Path())
	if len(attempts) != 3 {
		t.Fatalf("attempts = %+v, want 3", attempts)
	}
	for i := 0; i < 2; i++ {
		if attempts[i].Status != http.StatusBadGateway || attempts[i].Outcome != "retry" ||
			!strings.Contains(attempts[i].Error, "stream failed before content") {
			t.Errorf("attempt %d = %+v", i, attempts[i])
		}
	}
	if attempts[2].Status != http.StatusOK || attempts[2].Outcome != "success" {
		t.Errorf("last attempt = %+v", attempts[2])
	}
}

func TestStreamErrorAfterToolCallDoesNotFallBack(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	var secondCalls atomic.Int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "event: error\ndata: {\"error\":{\"message\":\"stream broke after tool call\"}}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"wrong\"}}]}\n\n")
	}))
	defer second.Close()

	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, sessionSecret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tool_calls"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "stream broke after tool call") {
		t.Errorf("missing stream error: %s", rec.Body.String())
	}
	if secondCalls.Load() != 0 {
		t.Errorf("second provider called %d times after a tool call", secondCalls.Load())
	}
	if got := rec.Header().Get("x-llmgate-fallback"); got != "" {
		t.Errorf("x-llmgate-fallback = %q, want empty", got)
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got != "1" {
		t.Errorf("x-llmgate-attempts = %q, want 1", got)
	}
}

func TestStreamIdleTimeoutFallsBack(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	setGatewaySettings(g, func(settings *gatewaySettings) {
		settings.StreamIdleTimeout = 50 * time.Millisecond
	})
	var secondCalls atomic.Int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"after idle\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer second.Close()

	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, sessionSecret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	start := time.Now()
	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("idle timeout did not interrupt the upstream: %s", elapsed)
	}
	if !strings.Contains(rec.Body.String(), `"content":"after idle"`) {
		t.Errorf("body = %s", rec.Body.String())
	}
	if secondCalls.Load() != 1 {
		t.Errorf("second provider calls = %d, want 1", secondCalls.Load())
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got != "3" {
		t.Errorf("x-llmgate-attempts = %q, want 3", got)
	}
}

func TestStreamRequestDeadlineStopsFallback(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	setGatewaySettings(g, func(settings *gatewaySettings) {
		settings.RequestTimeout = time.Second
	})
	var secondCalls atomic.Int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"too late\"}}]}\n\n")
	}))
	defer second.Close()

	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, sessionSecret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if secondCalls.Load() != 0 {
		t.Errorf("second provider called %d times after deadline", secondCalls.Load())
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got != "1" {
		t.Errorf("x-llmgate-attempts = %q, want 1", got)
	}
}

func TestTransientRetrySameKey(t *testing.T) {
	g, st, _ := setupP0(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":{"message":"temporary outage"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer server.Close()
	setProviderURL(t, st, "openai", server.URL)

	rec := chatRequest(t, g, "", "openai/gpt-4o")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got != "2" {
		t.Errorf("x-llmgate-attempts = %q, want 2", got)
	}
	attempts := countAttempts(t, st.Path())
	if len(attempts) != 2 {
		t.Fatalf("attempts = %+v", attempts)
	}
	if attempts[0].Class != "transient" || attempts[0].Outcome != "retry" {
		t.Errorf("first attempt = %+v", attempts[0])
	}
	if attempts[1].Outcome != "success" {
		t.Errorf("second attempt = %+v", attempts[1])
	}
}

func TestRateLimitRetrySameKey(t *testing.T) {
	g, st, _ := setupP0(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"message":"rate limit"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer server.Close()
	setProviderURL(t, st, "openai", server.URL)

	rec := chatRequest(t, g, "", "openai/gpt-4o")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
	attempts := countAttempts(t, st.Path())
	if len(attempts) != 2 || attempts[0].Class != "rate_limit" || attempts[0].RetryAfterMS != 1000 {
		t.Errorf("attempts = %+v", attempts)
	}
}

func TestModelNotFoundDoesNotCoolKey(t *testing.T) {
	g, st, _ := setupP0(t)
	ctx := context.Background()
	definition, err := st.ProviderDefinition(ctx, "openai")
	if err != nil || definition == nil {
		t.Fatalf("provider definition: %v", err)
	}
	definition.Models = append(definition.Models, provider.Model{ID: "gpt-4o-mini", Name: "gpt-4o-mini", Kind: "llm"})
	if err := st.SaveProvider(ctx, *definition); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["model"] == "gpt-4o" {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"model not found"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o-mini","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer server.Close()
	setProviderURL(t, st, "openai", server.URL)

	if rec := chatRequest(t, g, "", "openai/gpt-4o"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing model status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec := chatRequest(t, g, "", "openai/gpt-4o-mini"); rec.Code != http.StatusOK {
		t.Fatalf("key was cooled after model 404: status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestCircuitBreakerSkipsFailingRoute(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	var failingCalls atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failingCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"error":{"message":"provider down"}}`)
	}))
	defer failing.Close()
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"llama","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer healthy.Close()

	setProviderURL(t, st, "openai", failing.URL)
	setProviderURL(t, st, "groq", healthy.URL)
	setTestCombo(t, g, sessionSecret, "breaker", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	for i := 0; i < 2; i++ {
		rec := post(t, g, "/v1/chat/completions", `{"model":"breaker","messages":[{"role":"user","content":"hi"}]}`, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d body = %s", i, rec.Code, rec.Body.String())
		}
	}
	before := failingCalls.Load()
	rec := post(t, g, "/v1/chat/completions", `{"model":"breaker","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("breaker request status = %d body = %s", rec.Code, rec.Body.String())
	}
	if failingCalls.Load() != before {
		t.Errorf("open breaker still called failing provider: %d -> %d", before, failingCalls.Load())
	}
}

func TestContextErrorFallsBack(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	var secondCalls atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"context length exceeded"}}`)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"llama","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer second.Close()
	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, sessionSecret, "context", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions", `{"model":"context","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if secondCalls.Load() != 1 {
		t.Errorf("second provider calls = %d, want 1", secondCalls.Load())
	}
	attempts := countAttempts(t, st.Path())
	if len(attempts) != 2 || attempts[0].Class != "context_window" {
		t.Errorf("attempts = %+v", attempts)
	}
}

func TestContextRoutesSkipSmallModels(t *testing.T) {
	small := routeFor("small", provider.Model{ID: "small", ContextWindow: 8000})
	large := routeFor("large", provider.Model{ID: "large", ContextWindow: 128000})
	routes := []*provider.Route{small, large}
	fits := contextRoutes(routes, 32000)
	if len(fits) != 1 || fits[0].Model.ID != "large" {
		t.Errorf("fits = %v", modelIDs(fits))
	}
	if got := contextRoutes(routes, 200000); len(got) != 2 {
		t.Errorf("no-fit fallback = %v", modelIDs(got))
	}
}

func TestMaxAttemptsBudget(t *testing.T) {
	g, st, _ := setupP0(t)
	setGatewaySettings(g, func(settings *gatewaySettings) {
		settings.MaxAttempts = 1
	})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	setProviderURL(t, st, "openai", server.URL)

	rec := chatRequest(t, g, "", "openai/gpt-4o")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestStreamingRequestAcceptedJSONResponse(t *testing.T) {
	g, st, _ := setupP0(t)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"json-content"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}}`)
	}))
	defer upstream.Close()

	setProviderURL(t, st, "openai", upstream.URL)

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"content":"json-content"`) {
		t.Errorf("body = %s", body)
	}
	if !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("missing terminal done: %s", body)
	}
}

func TestProbeIsClaimedOnlyWhenRouteIsTried(t *testing.T) {
	g := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	route := &provider.Route{Provider: &provider.Provider{ID: "probe"}, UpstreamID: "model"}
	key := routeHealthKey(route)
	g.health[key] = &routeHealth{failures: 3, openUntil: time.Now().Add(-time.Second), openFor: time.Second}

	filtered := g.filterHealthyRoutes([]*provider.Route{route})
	if len(filtered) != 1 {
		t.Fatalf("filtered = %d, want 1", len(filtered))
	}
	if g.health[key].probing {
		t.Fatal("filterHealthyRoutes claimed the probe")
	}
	if !g.claimRoute(route) {
		t.Fatal("claimRoute rejected the half-open route")
	}
	if !g.health[key].probing {
		t.Fatal("claimRoute did not mark the probe")
	}
	if g.claimRoute(route) {
		t.Fatal("claimRoute allowed a second probe")
	}
	g.clearProbe(route)
	if g.health[key].probing {
		t.Fatal("clearProbe left the probe claimed")
	}
}

func TestAllRoutesCoolingReturns503(t *testing.T) {
	g, _, secret := setupP0(t)
	now := time.Now()
	for _, key := range []string{"openai\x00gpt-4o", "groq\x00llama-3.3-70b-versatile"} {
		g.health[key] = &routeHealth{openUntil: now.Add(time.Minute), openFor: time.Minute}
	}
	setTestCombo(t, g, secret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "all routes are cooling down") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestStreamHeartbeatBeforeUpstreamHeaders(t *testing.T) {
	g, st, _ := setupP0(t)
	setGatewaySettings(g, func(settings *gatewaySettings) {
		settings.StreamIdleTimeout = 0
		settings.StreamHeartbeatInterval = 30 * time.Millisecond
	})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"after-headers\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	setProviderURL(t, st, "openai", upstream.URL)

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got == "" {
		t.Error("missing x-llmgate-attempts header")
	}
	body := rec.Body.String()
	heartbeat := strings.Index(body, ": keep-alive")
	content := strings.Index(body, `"content":"after-headers"`)
	if heartbeat < 0 {
		t.Fatalf("missing heartbeat before headers: %s", body)
	}
	if content < 0 || heartbeat > content {
		t.Fatalf("heartbeat=%d content=%d body=%s", heartbeat, content, body)
	}
}

func TestStreamHeartbeatKeepsSilentStreamAlive(t *testing.T) {
	g, st, _ := setupP0(t)
	setGatewaySettings(g, func(settings *gatewaySettings) {
		settings.StreamIdleTimeout = 0
		settings.StreamHeartbeatInterval = 30 * time.Millisecond
	})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(150 * time.Millisecond)
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"late\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	setProviderURL(t, st, "openai", upstream.URL)

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/event-stream; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-attempts"); got == "" {
		t.Error("missing x-llmgate-attempts header")
	}
	body := rec.Body.String()
	heartbeat := strings.Index(body, ": keep-alive")
	content := strings.Index(body, `"content":"late"`)
	if heartbeat < 0 {
		t.Fatalf("missing heartbeat: %s", body)
	}
	if content < 0 || heartbeat > content {
		t.Fatalf("heartbeat=%d content=%d body=%s", heartbeat, content, body)
	}
	if !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("missing terminal done: %s", body)
	}
}
