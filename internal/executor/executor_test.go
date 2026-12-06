package executor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"llmgate/internal/auth"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func newTestExecutor(cfg Config) *Executor {
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = time.Second
	}
	if cfg.TTFBTimeout == 0 {
		cfg.TTFBTimeout = time.Second
	}
	return New(cfg)
}

func testRequest(url string, stream bool) *Request {
	return &Request{
		Provider: &provider.Provider{ID: "test", BaseURL: url, Format: types.FormatOpenAI},
		Model:    &provider.Model{ID: "test-model"},
		Body:     map[string]any{"model": "test-model"},
		Stream:   stream,
		Account:  &auth.Account{ID: "0", Key: "key"},
	}
}

func TestTransportBaseURLWinsOverProviderBaseURL(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if got := r.Header.Get("X-Transport"); got != "yes" {
			t.Errorf("X-Transport = %q", got)
		}
		if got := r.Header.Get("x-custom-key"); got != "transport-secret" {
			t.Errorf("x-custom-key = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"ok"}`)
	}))
	defer server.Close()

	result, err := newTestExecutor(Config{}).Do(context.Background(), &Request{
		Provider: &provider.Provider{
			ID:      "multi",
			BaseURL: server.URL + "/provider",
			Format:  types.FormatOpenAI,
			Headers: map[string]string{"X-Transport": "no"},
			Auth:    provider.Auth{Header: "Authorization", Scheme: "bearer"},
		},
		Transport: &provider.Transport{
			Format:  types.FormatOpenAI,
			BaseURL: server.URL + "/transport",
			Headers: map[string]string{"X-Transport": "yes"},
			Auth:    &provider.Auth{Header: "x-custom-key", Scheme: "raw"},
		},
		Target:  types.FormatOpenAI,
		Model:   &provider.Model{ID: "m"},
		Body:    map[string]any{"model": "m"},
		Account: &auth.Account{ID: "0", Key: "transport-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if len(paths) != 1 || paths[0] != "/transport" {
		t.Errorf("upstream paths = %v, want [/transport]", paths)
	}
}

func TestTargetFormatDrivesURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.5-pro:generateContent" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[]}`)
	}))
	defer server.Close()

	result, err := newTestExecutor(Config{}).Do(context.Background(), &Request{
		Provider: &provider.Provider{ID: "gemini", BaseURL: server.URL + "/v1beta/models", Format: types.FormatOpenAI},
		Target:   types.FormatGemini,
		Model:    &provider.Model{ID: "gemini-2.5-pro", TargetFormat: types.FormatClaude},
		Body:     map[string]any{"contents": []any{}},
		Account:  &auth.Account{ID: "0", Key: "gkey"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if result.JSON == nil {
		t.Fatal("expected JSON result")
	}
}

func TestOpenAIRequest(t *testing.T) {
	var received map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "llmgate/0.1" {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("X-Custom"); got != "yes" {
			t.Errorf("X-Custom = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"id\":\"x\"}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	body := map[string]any{
		"model":          "gpt-4o",
		"messages":       []any{},
		"stream_options": map[string]any{"include_usage": true},
	}
	result, err := newTestExecutor(Config{}).Do(context.Background(), &Request{
		Provider: &provider.Provider{
			ID:      "openai",
			BaseURL: server.URL,
			Format:  types.FormatOpenAI,
			Headers: map[string]string{"X-Custom": "yes"},
		},
		Model:   &provider.Model{ID: "gpt-4o"},
		Body:    body,
		Stream:  true,
		Account: &auth.Account{ID: "0", Key: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()

	if result.Status != http.StatusOK {
		t.Fatalf("status = %d", result.Status)
	}
	if received["stream"] != true {
		t.Errorf("stream = %v", received["stream"])
	}
	if _, ok := received["stream_options"]; !ok {
		t.Error("stream_options was removed from a streaming request")
	}
	if _, ok := body["stream"]; ok {
		t.Error("caller body was mutated")
	}
}

func TestClaudeRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "claude-secret" {
			t.Errorf("x-api-key = %q", got)
		}
		if got := r.Header.Get("anthropic-version"); got != "2023-06-01" {
			t.Errorf("anthropic-version = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"msg_1","type":"message"}`)
	}))
	defer server.Close()

	result, err := newTestExecutor(Config{}).Do(context.Background(), &Request{
		Provider: &provider.Provider{
			ID:      "anthropic",
			BaseURL: server.URL,
			Format:  types.FormatClaude,
			Headers: map[string]string{"anthropic-version": "2023-06-01"},
		},
		Model:   &provider.Model{ID: "claude-sonnet-4"},
		Body:    map[string]any{"model": "claude-sonnet-4"},
		Account: &auth.Account{ID: "0", Key: "claude-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()

	if result.JSON["id"] != "msg_1" {
		t.Fatalf("JSON = %v", result.JSON)
	}
}

func TestGeminiURL(t *testing.T) {
	cases := []struct {
		name    string
		model   string
		stream  bool
		path    string
		query   string
		wantErr bool
	}{
		{"generate", "gemini-2.5-pro", false, "/v1beta/models/gemini-2.5-pro:generateContent", "", false},
		{"stream", "gemini-2.5-pro", true, "/v1beta/models/gemini-2.5-pro:streamGenerateContent", "alt=sse", false},
		{"version", "gemini-2.5-pro@001", false, "/v1beta/models/gemini-2.5-pro@001:generateContent", "", false},
		{"traversal", "../../files/abc", false, "", "", true},
		{"query", "x?alt=media", false, "", "", true},
		{"query and fragment", "x?alt=media#", true, "", "", true},
		{"fragment", "x#", false, "", "", true},
		{"percent", "x%2F..%2Fy", false, "", "", true},
		{"leading dot", ".hidden", false, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if got := r.URL.Path; got != tc.path {
					t.Errorf("decoded path = %q, want %q", got, tc.path)
				}
				if got := r.URL.EscapedPath(); got != tc.path {
					t.Errorf("escaped path = %q, want %q", got, tc.path)
				}
				if r.URL.RawQuery != tc.query {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.query)
				}
				if got := r.Header.Get("x-goog-api-key"); got != "gkey" {
					t.Errorf("x-goog-api-key = %q", got)
				}
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: [DONE]\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"candidates":[]}`)
			}))
			defer server.Close()

			result, err := newTestExecutor(Config{}).Do(context.Background(), &Request{
				Provider: &provider.Provider{ID: "gemini", BaseURL: server.URL + "/v1beta/models", Format: types.FormatGemini},
				Model:    &provider.Model{ID: tc.model},
				Body:     map[string]any{"contents": []any{}},
				Stream:   tc.stream,
				Account:  &auth.Account{ID: "0", Key: "gkey"},
			})
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected invalid model error")
				}
				if !errors.Is(err, ErrInvalidModel) {
					t.Fatalf("err = %v, want ErrInvalidModel", err)
				}
				if hits.Load() != 0 {
					t.Fatalf("upstream hits = %d, want 0", hits.Load())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer result.Body.Close()
			if !tc.stream && result.JSON == nil {
				t.Fatal("expected JSON result")
			}
		})
	}
}

func TestRedirectPolicy(t *testing.T) {
	t.Run("same origin", func(t *testing.T) {
		var hits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/moved" {
				http.Redirect(w, r, "/moved", http.StatusTemporaryRedirect)
				return
			}
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"redirected"}`)
		}))
		defer server.Close()

		result, err := newTestExecutor(Config{}).Do(context.Background(), testRequest(server.URL, false))
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		if result.JSON["id"] != "redirected" {
			t.Errorf("JSON = %v", result.JSON)
		}
		if got := hits.Load(); got != 1 {
			t.Errorf("redirect target hits = %d, want 1", got)
		}
	})

	t.Run("cross host", func(t *testing.T) {
		var hits atomic.Int32
		sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"leaked"}`)
		}))
		defer sink.Close()

		origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, strings.Replace(sink.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
		}))
		defer origin.Close()

		_, err := newTestExecutor(Config{}).Do(context.Background(), testRequest(origin.URL, false))
		if err == nil {
			t.Fatal("expected cross-origin redirect error")
		}
		if !errors.Is(err, ErrRedirectRefused) {
			t.Errorf("err = %v", err)
		}
		if got := hits.Load(); got != 0 {
			t.Errorf("redirect target hits = %d, want 0", got)
		}
	})
}

func TestNoInternalRetries(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "unavailable")
	}))
	defer server.Close()

	result, err := New(Config{}).Do(context.Background(), testRequest(server.URL, false))
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if got := attempts.Load(); got != 1 {
		t.Errorf("attempts = %d, want 1", got)
	}
	if result.Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d", result.Status)
	}
}

func TestTTFBTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	start := time.Now()
	_, err := New(Config{TTFBTimeout: 30 * time.Millisecond}).Do(context.Background(), testRequest(server.URL, false))
	if err == nil {
		t.Fatal("expected time to first byte timeout error")
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("returned after %s", elapsed)
	}
}

func TestTTFBStopsAtHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		time.Sleep(150 * time.Millisecond)
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	start := time.Now()
	result, err := New(Config{TTFBTimeout: 30 * time.Millisecond}).Do(context.Background(), testRequest(server.URL, true))
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if elapsed := time.Since(start); elapsed > 120*time.Millisecond {
		t.Errorf("returned after %s, want headers before body stall", elapsed)
	}
}

func TestNonStreamResponses(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"cmpl-1","object":"chat.completion"}`)
		}))
		defer server.Close()

		result, err := newTestExecutor(Config{}).Do(context.Background(), testRequest(server.URL, false))
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		if result.JSON["id"] != "cmpl-1" {
			t.Fatalf("JSON = %v", result.JSON)
		}
	})

	t.Run("sse fallback", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, `data: {"id":"cmpl-2","created":7,"model":"m","choices":[{"index":0,"delta":{"content":"Hello"}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"lookup","arguments":"{\"q\":\"x\"}"}}]}}]}

data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}

data: [DONE]

`)
		}))
		defer server.Close()

		result, err := newTestExecutor(Config{}).Do(context.Background(), testRequest(server.URL, false))
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		choice := result.JSON["choices"].([]any)[0].(map[string]any)
		message := choice["message"].(map[string]any)
		if message["content"] != "Hello" {
			t.Errorf("content = %v", message["content"])
		}
		if choice["finish_reason"] != "tool_calls" {
			t.Errorf("finish_reason = %v", choice["finish_reason"])
		}
		toolCalls := message["tool_calls"].([]any)
		if len(toolCalls) != 1 {
			t.Fatalf("tool_calls = %v", toolCalls)
		}
		usage := result.JSON["usage"].(map[string]any)
		if usage["total_tokens"] != float64(5) {
			t.Errorf("usage = %v", usage)
		}
	})

	t.Run("stream request json response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"cmpl-3","object":"chat.completion"}`)
		}))
		defer server.Close()

		result, err := newTestExecutor(Config{}).Do(context.Background(), testRequest(server.URL, true))
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		if result.JSON["id"] != "cmpl-3" {
			t.Fatalf("JSON = %v", result.JSON)
		}
	})
}

func TestReadOpenAIStream(t *testing.T) {
	stream := `data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":123,"model":"gpt-4o","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel","reasoning_content":"think"}}]}
data: {"choices":[{"index":0,"delta":{"content":"lo","reasoning_content":"ing"}}]}
data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"second","arguments":"{}"}}]}}]}
data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"get_weather","arguments":"{\"city\":"}}]}}]}
data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Paris\"}"}}]}}]}
data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}
data: {"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}
data: not-json
data: [DONE]
`
	result, err := ReadOpenAIStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}

	if result["id"] != "chatcmpl-1" || result["model"] != "gpt-4o" || result["created"] != float64(123) {
		t.Errorf("metadata = %v", result)
	}
	choice := result["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "tool_calls" {
		t.Errorf("finish_reason = %v", choice["finish_reason"])
	}
	message := choice["message"].(map[string]any)
	if message["content"] != "Hello" {
		t.Errorf("content = %v", message["content"])
	}
	if message["reasoning_content"] != "thinking" {
		t.Errorf("reasoning = %v", message["reasoning_content"])
	}
	calls := message["tool_calls"].([]any)
	if len(calls) != 2 {
		t.Fatalf("tool_calls = %v", calls)
	}
	first := calls[0].(map[string]any)
	if first["id"] != "call_a" {
		t.Errorf("first id = %v", first["id"])
	}
	function := first["function"].(map[string]any)
	if function["name"] != "get_weather" || function["arguments"] != `{"city":"Paris"}` {
		t.Errorf("first function = %v", function)
	}
	second := calls[1].(map[string]any)
	if second["id"] != "call_b" {
		t.Errorf("second id = %v", second["id"])
	}
	usage := result["usage"].(map[string]any)
	if usage["total_tokens"] != float64(15) {
		t.Errorf("usage = %v", usage)
	}
}
