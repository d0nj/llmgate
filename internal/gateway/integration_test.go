package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"llmgate/internal/combo"
	"llmgate/internal/provider"
)

var integrationRegistry = provider.NewRegistry([]provider.Provider{
	{
		ID: "openai", Alias: "openai", BaseURL: "https://api.openai.com/v1/chat/completions",
		Format: "openai", ForceStream: true, Auth: provider.Auth{Header: "Authorization", Scheme: "bearer"},
		Models: []provider.Model{{ID: "gpt-4o", Name: "gpt-4o", Kind: "llm"}},
	},
	{
		ID: "anthropic", Alias: "anthropic", BaseURL: "https://api.anthropic.com/v1/messages",
		Format: "claude", Headers: map[string]string{"anthropic-version": "2023-06-01"},
		Auth:   provider.Auth{Header: "x-api-key", Scheme: "raw"},
		Models: []provider.Model{{ID: "claude-sonnet-4-20250514", Name: "claude-sonnet-4-20250514", Kind: "llm"}},
	},
	{
		ID: "groq", Alias: "groq", BaseURL: "https://api.groq.com/openai/v1/chat/completions",
		Format: "openai", Auth: provider.Auth{Header: "Authorization", Scheme: "bearer"},
		Models: []provider.Model{{ID: "llama-3.3-70b-versatile", Name: "llama-3.3-70b-versatile", Kind: "llm"}},
	},
})

func testGateway(t *testing.T, cfg *Config) *Gateway {
	t.Helper()
	if cfg.Aliases == nil {
		cfg.Aliases = map[string]string{}
	}
	if cfg.Combos == nil {
		cfg.Combos = map[string]combo.Combo{}
	}
	return New(cfg, integrationRegistry)
}

func useProviderURL(t *testing.T, id, url string) {
	t.Helper()
	p := integrationRegistry.Provider(id)
	if p == nil {
		t.Fatalf("provider %q missing from registry", id)
	}
	original := p.BaseURL
	p.BaseURL = url
	t.Cleanup(func() { p.BaseURL = original })
}

func post(t *testing.T, handler http.Handler, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Host = "localhost"
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON response %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestModelsEndpoint(t *testing.T) {
	g := testGateway(t, &Config{Providers: map[string][]string{}})
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := decode(t, rec)
	data, ok := body["data"].([]any)
	if !ok || len(data) < 3 {
		t.Fatalf("models data = %v", body["data"])
	}
	found := false
	for _, raw := range data {
		model := raw.(map[string]any)
		if model["id"] == "openai/gpt-4o" {
			found = true
		}
	}
	if !found {
		t.Error("openai/gpt-4o missing from /v1/models")
	}
}

func TestAuthRequired(t *testing.T) {
	g := testGateway(t, &Config{ClientKeys: []string{"sk-local"}, Providers: map[string][]string{}})

	rec := post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing key status = %d", rec.Code)
	}

	rec = post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o"}`, map[string]string{"Authorization": "Bearer wrong"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong key status = %d", rec.Code)
	}
}

func TestOpenAIPassthroughNonStream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk-up" {
			t.Errorf("upstream auth = %q", got)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "gpt-4o" {
			t.Errorf("upstream model = %v", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-up"}}})
	rec := post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	choices := body["choices"].([]any)
	message := choices[0].(map[string]any)["message"].(map[string]any)
	if message["content"] != "hello" {
		t.Errorf("content = %v", message["content"])
	}
}

func TestOpenAIStreamPassthrough(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"gpt-4o","choices":[{"index":0,"delta":{"role":"assistant","content":"he"},"finish_reason":null}]}`,
			`{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"gpt-4o","choices":[{"index":0,"delta":{"content":"llo"},"finish_reason":null}]}`,
			`{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1,"model":"gpt-4o","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
			time.Sleep(5 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-up"}}})
	rec := post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-transform") {
		t.Errorf("cache-control = %q", got)
	}
	text := rec.Body.String()
	if !strings.Contains(text, `"content":"he"`) || !strings.Contains(text, `"content":"llo"`) {
		t.Errorf("stream body = %s", text)
	}
	if !strings.Contains(text, "data: [DONE]") {
		t.Errorf("missing DONE: %s", text)
	}
}

func TestClaudeIngressToOpenAI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-9","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-up"}}})
	rec := post(t, g, "/v1/messages", `{"model":"openai/gpt-4o","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["type"] != "message" {
		t.Fatalf("claude body = %v", body)
	}
	content := body["content"].([]any)
	first := content[0].(map[string]any)
	if first["text"] != "Hello" {
		t.Errorf("text = %v", first["text"])
	}
}

func TestOpenAIToClaude(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "sk-ant" {
			t.Errorf("anthropic key header = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got == "" {
			t.Error("missing anthropic-version")
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["max_tokens"] == nil {
			t.Error("missing max_tokens")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"Hi"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "anthropic", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"anthropic": {"sk-ant"}}})
	rec := post(t, g, "/v1/chat/completions", `{"model":"anthropic/claude-sonnet-4-20250514","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	choices := body["choices"].([]any)
	message := choices[0].(map[string]any)["message"].(map[string]any)
	if message["content"] != "Hi" {
		t.Errorf("content = %v", message["content"])
	}
}

func TestResponsesIngressToOpenAI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-3","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"resp"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-up"}}})
	rec := post(t, g, "/v1/responses", `{"model":"openai/gpt-4o","input":"hi"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["object"] != "response" {
		t.Fatalf("responses body = %v", body)
	}
	output := body["output"].([]any)
	item := output[0].(map[string]any)
	content := item["content"].([]any)
	part := content[0].(map[string]any)
	if part["text"] != "resp" {
		t.Errorf("text = %v", part["text"])
	}
}

func TestAccountFallback(t *testing.T) {
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		seen = append(seen, key)
		if key == "sk-bad" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-bad", "sk-good"}}})
	rec := post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(seen) != 2 || seen[0] != "sk-bad" || seen[1] != "sk-good" {
		t.Errorf("upstream keys = %v", seen)
	}
}

func TestComboFallback(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":{"message":"boom"}}`)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-2","object":"chat.completion","created":1,"model":"llama-3.3-70b-versatile","choices":[{"index":0,"message":{"role":"assistant","content":"from-groq"},"finish_reason":"stop"}]}`)
	}))
	defer good.Close()
	useProviderURL(t, "openai", bad.URL)
	useProviderURL(t, "groq", good.URL)

	g := testGateway(t, &Config{
		Providers: map[string][]string{"openai": {"sk-a"}, "groq": {"gsk-b"}},
		Combos: map[string]combo.Combo{
			"smart": {Strategy: "fallback", Models: []string{"openai/gpt-4o", "groq/llama-3.3-70b-versatile"}},
		},
	})
	rec := post(t, g, "/v1/chat/completions", `{"model":"smart","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	message := body["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if message["content"] != "from-groq" {
		t.Errorf("content = %v", message["content"])
	}
}

func TestRequestScopedErrorStops(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"context length exceeded"}}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-a", "sk-b"}}})
	rec := post(t, g, "/v1/chat/completions", `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Errorf("upstream calls = %d, want 1 (request-scoped must not rotate accounts)", calls)
	}
}

func TestClientDisconnectCancelsUpstream(t *testing.T) {
	upstreamDone := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		for i := 0; i < 200; i++ {
			select {
			case <-r.Context().Done():
				close(upstreamDone)
				return
			default:
			}
			fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"tick\"},\"finish_reason\":null}]}\n\n")
			flusher.Flush()
			time.Sleep(20 * time.Millisecond)
		}
		close(upstreamDone)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-up"}}})
	server := httptest.NewServer(g)
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(resp.Body)
	reader.ReadString('\n')
	reader.ReadString('\n')
	cancel()
	resp.Body.Close()

	select {
	case <-upstreamDone:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream request was not canceled after client disconnect")
	}
}
