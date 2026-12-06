package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/types"
)

func addClaudeProvider(t *testing.T, st *store.Store, baseURL string) {
	t.Helper()
	addClaudeProviderModel(t, st, baseURL, "claude-sonnet")
}

func addClaudeProviderModel(t *testing.T, st *store.Store, baseURL, modelID string) {
	t.Helper()
	addClaudeProviderWithKeys(t, st, "anthropic", baseURL, modelID, "key-1", "key-2")
}

func addClaudeProviderWithKeys(t *testing.T, st *store.Store, providerID, baseURL, modelID string, keys ...string) {
	t.Helper()
	definition := provider.Provider{
		ID: providerID, Alias: providerID, BaseURL: baseURL,
		Format:  types.FormatClaude,
		Headers: map[string]string{"anthropic-version": "2023-06-01"},
		Auth:    provider.Auth{Header: "x-api-key", Scheme: "raw"},
		Models: []provider.Model{{
			ID: modelID, Name: modelID, Kind: "llm",
			ContextWindow: 200000, Capabilities: []string{"tools"},
			InputPrice: 3, OutputPrice: 15,
		}},
	}
	if err := st.SaveProvider(context.Background(), definition); err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if _, err := st.AddProviderKey(context.Background(), providerID, key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStreamContinuationAfterContent(t *testing.T) {
	g, st, secret := setupP0(t)
	var firstCalls, secondCalls atomic.Int32
	var continuationBody map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if apiKey := r.Header.Get("x-api-key"); apiKey == "key-1" {
			firstCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
			fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
			w.(http.Flusher).Flush()
			fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"provider broke after content\"}}\n\n")
			w.(http.Flusher).Flush()
			return
		}
		secondCalls.Add(1)
		_ = json.Unmarshal(body, &continuationBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":8,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	addClaudeProvider(t, st, upstream.URL)
	setTestCombo(t, g, secret, "claude", "anthropic/claude-sonnet")

	rec := post(t, g, "/v1/messages",
		`{"model":"claude","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "provider broke after content") {
		t.Errorf("error surfaced instead of continuation: %s", body)
	}
	if !strings.Contains(body, "message_stop") {
		t.Errorf("missing terminal message_stop: %s", body)
	}
	if firstCalls.Load() != 1 || secondCalls.Load() != 1 {
		t.Fatalf("calls = %d/%d, want 1/1", firstCalls.Load(), secondCalls.Load())
	}
	messages, _ := continuationBody["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("continuation messages = %#v", continuationBody["messages"])
	}
	last, _ := messages[1].(map[string]any)
	if last["role"] != "assistant" || last["content"] != "hello" {
		t.Errorf("continuation last message = %#v", last)
	}
	if maxTokens, _ := continuationBody["max_tokens"].(float64); maxTokens >= 100 {
		t.Errorf("max_tokens = %v, want reduced", continuationBody["max_tokens"])
	}
}

func TestStreamContinuationForOpenAITarget(t *testing.T) {
	g, st, secret := setupP0(t)
	var secondCalls atomic.Int32
	var continuationBody map[string]any

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "event: error\ndata: {\"error\":{\"message\":\"stream broke after content\"}}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &continuationBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"y\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\" world\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"y\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"llama\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	defer second.Close()

	setProviderURL(t, st, "openai", first.URL)
	setProviderURL(t, st, "groq", second.URL)
	setTestCombo(t, g, secret, "fallback", "openai/gpt-4o", "groq/llama-3.3-70b-versatile")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"fallback","stream":true,"max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "stream broke after content") {
		t.Errorf("error surfaced instead of continuation: %s", body)
	}
	if secondCalls.Load() != 1 {
		t.Fatalf("second provider calls = %d, want 1", secondCalls.Load())
	}
	messages, _ := continuationBody["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("continuation messages = %#v", continuationBody["messages"])
	}
	assistant, _ := messages[1].(map[string]any)
	if assistant["role"] != "assistant" || assistant["content"] != "hello" {
		t.Errorf("assistant message = %#v", assistant)
	}
	last, _ := messages[2].(map[string]any)
	if last["role"] != "user" {
		t.Errorf("last message = %#v", last)
	}
	if value, _ := last["content"].(string); !strings.Contains(value, "Continue the assistant response") {
		t.Errorf("continuation instruction = %#v", last["content"])
	}
}

func TestContinuationReducesOutputCeilingByEmittedTokens(t *testing.T) {
	body := map[string]any{
		"model":      "claude-sonnet",
		"max_tokens": 1000,
		"messages":   []any{map[string]any{"role": "user", "content": "hi"}},
	}
	result, ok := buildContinuationBody(types.FormatClaude, body, strings.Repeat("a", 400), "prompt", 100)
	if !ok {
		t.Fatal("buildContinuationBody declined")
	}
	if got := result["max_tokens"]; got != 900 {
		t.Errorf("max_tokens = %v, want 900", got)
	}
}

func TestEmptyContinuationSurfacesOriginalError(t *testing.T) {
	g, st, secret := setupP0(t)
	var secondCalls atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") == "key-1" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
			fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
			w.(http.Flusher).Flush()
			fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"provider broke after content\"}}\n\n")
			w.(http.Flusher).Flush()
			return
		}
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":8,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":1}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	addClaudeProvider(t, st, upstream.URL)
	setTestCombo(t, g, secret, "claude", "anthropic/claude-sonnet")

	rec := post(t, g, "/v1/messages",
		`{"model":"claude","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	body := rec.Body.String()
	if !strings.Contains(body, "hello") {
		t.Fatalf("body = %s", body)
	}
	if !strings.Contains(body, "provider broke after content") {
		t.Errorf("original error missing: %s", body)
	}
	if secondCalls.Load() != 1 {
		t.Errorf("second provider calls = %d, want 1", secondCalls.Load())
	}
}

func TestStreamContinuationSwitchesProvider(t *testing.T) {
	g, st, secret := setupP0(t)
	var secondCalls atomic.Int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
		w.(http.Flusher).Flush()
		fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"provider broke after content\"}}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer first.Close()

	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":8,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer second.Close()

	addClaudeProviderWithKeys(t, st, "anthropic", first.URL, "claude-sonnet", "key-1")
	addClaudeProviderWithKeys(t, st, "anthropic2", second.URL, "claude-sonnet", "key-2")
	setTestCombo(t, g, secret, "claude", "anthropic/claude-sonnet", "anthropic2/claude-sonnet")

	rec := post(t, g, "/v1/messages",
		`{"model":"claude","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "provider broke after content") {
		t.Errorf("error surfaced instead of cross-route continuation: %s", body)
	}
	if secondCalls.Load() != 1 {
		t.Errorf("second provider calls = %d, want 1", secondCalls.Load())
	}
}

func TestStreamContinuationWithoutPrefillSupport(t *testing.T) {
	g, st, secret := setupP0(t)
	var secondCalls atomic.Int32
	var continuationBody map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("x-api-key") == "key-1" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-opus-4-6\",\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
			fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
			w.(http.Flusher).Flush()
			fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"provider broke after content\"}}\n\n")
			w.(http.Flusher).Flush()
			return
		}
		secondCalls.Add(1)
		_ = json.Unmarshal(body, &continuationBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-opus-4-6\",\"usage\":{\"input_tokens\":8,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	addClaudeProviderModel(t, st, upstream.URL, "claude-opus-4-6")
	setTestCombo(t, g, secret, "claude-46", "anthropic/claude-opus-4-6")

	rec := post(t, g, "/v1/messages",
		`{"model":"claude-46","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "provider broke after content") {
		t.Errorf("error surfaced instead of continuation: %s", body)
	}
	if secondCalls.Load() != 1 {
		t.Fatalf("second provider calls = %d, want 1", secondCalls.Load())
	}
	messages, _ := continuationBody["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("continuation messages = %#v", continuationBody["messages"])
	}
	last, _ := messages[2].(map[string]any)
	if last["role"] != "user" {
		t.Errorf("last message = %#v, want a user continuation turn", last)
	}
	content := fmt.Sprint(last["content"])
	if !strings.Contains(content, "Continue the assistant response") {
		t.Errorf("continuation instruction = %#v", last["content"])
	}
}

func TestStreamContinuationForOpenAIClient(t *testing.T) {
	g, st, secret := setupP0(t)
	var secondCalls atomic.Int32
	var continuationBody map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("x-api-key") == "key-1" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n")
			fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n")
			w.(http.Flusher).Flush()
			fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"provider broke after content\"}}\n\n")
			w.(http.Flusher).Flush()
			return
		}
		secondCalls.Add(1)
		_ = json.Unmarshal(body, &continuationBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"claude-sonnet\",\"usage\":{\"input_tokens\":8,\"output_tokens\":1}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":2}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
		w.(http.Flusher).Flush()
	}))
	defer upstream.Close()

	addClaudeProvider(t, st, upstream.URL)
	setTestCombo(t, g, secret, "claude", "anthropic/claude-sonnet")

	rec := post(t, g, "/v1/chat/completions",
		`{"model":"claude","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "hello") || !strings.Contains(body, " world") {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(body, "provider broke after content") {
		t.Errorf("error surfaced instead of continuation: %s", body)
	}
	if !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("missing terminal done: %s", body)
	}
	if secondCalls.Load() != 1 {
		t.Fatalf("second provider calls = %d, want 1", secondCalls.Load())
	}
	messages, _ := continuationBody["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("continuation messages = %#v", continuationBody["messages"])
	}
	last, _ := messages[1].(map[string]any)
	if last["role"] != "assistant" {
		t.Errorf("continuation last message = %#v", last)
	}
	if !strings.Contains(fmt.Sprint(last["content"]), "hello") {
		t.Errorf("continuation last content = %#v", last["content"])
	}
}
