package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/types"
)

func setupQuotaGateway(t *testing.T) (*Gateway, *atomic.Int32, string) {
	t.Helper()
	g, st, secret := setupP0(t)
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	t.Cleanup(upstream.Close)
	setProviderURL(t, st, "openai", upstream.URL)
	return g, &hits, secret
}

func TestBudgetedKeyRejectsUnlistedModel(t *testing.T) {
	g, hits, secret := setupQuotaGateway(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"budget","monthlyBudgetUsd":0.01}`)

	recorder := chatRequest(t, g, key, "openai/not-in-catalog")
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if hits.Load() != 0 {
		t.Errorf("upstream hits = %d, want 0", hits.Load())
	}
}

func TestUnbudgetedKeyAllowsUnlistedModel(t *testing.T) {
	g, hits, secret := setupQuotaGateway(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"open"}`)

	recorder := chatRequest(t, g, key, "openai/not-in-catalog")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestConcurrentRequestsCannotExceedRPM(t *testing.T) {
	g, hits, secret := setupQuotaGateway(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"rpm","rpmLimit":1}`)

	const workers = 10
	codes := make(chan int, workers)
	var wait sync.WaitGroup
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			codes <- chatRequest(t, g, key, "openai/gpt-4o").Code
		}()
	}
	wait.Wait()
	close(codes)

	ok, limited := 0, 0
	for code := range codes {
		switch code {
		case http.StatusOK:
			ok++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Errorf("unexpected status %d", code)
		}
	}
	if ok != 1 || limited != workers-1 {
		t.Errorf("ok = %d limited = %d, want 1/%d", ok, limited, workers-1)
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestBudgetReservationClampsCompletion(t *testing.T) {
	g, st, secret := setupP0(t)
	var seen atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			if value, ok := body["max_tokens"].(float64); ok {
				seen.Store(int64(value))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	t.Cleanup(upstream.Close)
	setProviderURL(t, st, "openai", upstream.URL)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"small","monthlyBudgetUsd":0.1}`)

	body := fmt.Sprintf(`{"model":"openai/gpt-4o","max_tokens":100000,"messages":[{"role":"user","content":"hi"}]}`)
	recorder := post(t, g, "/v1/chat/completions", body, map[string]string{"Authorization": "Bearer " + key})
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if seen.Load() <= 0 || seen.Load() > 13000 {
		t.Errorf("upstream max_tokens = %d, want a value bounded by the budget", seen.Load())
	}
}

func TestExhaustedBudgetStillAllowsFreeModel(t *testing.T) {
	g, st, secret := setupP0(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	t.Cleanup(upstream.Close)
	ctx := context.Background()
	definition := provider.Provider{
		ID: "openai", Alias: "openai", BaseURL: upstream.URL, Format: types.FormatOpenAI,
		Models: []provider.Model{{ID: "gpt-4o", Name: "gpt-4o", Kind: "llm"}},
	}
	if err := st.SaveProvider(ctx, definition); err != nil {
		t.Fatal(err)
	}
	keyID, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"free","monthlyBudgetUsd":0.01}`)
	seed := store.UsageEvent{ID: "seed", CreatedAt: time.Now().UnixMilli(), ClientKeyID: &keyID, Status: 200, CostUSD: 1}
	if err := st.RecordUsage(ctx, seed); err != nil {
		t.Fatal(err)
	}

	recorder := chatRequest(t, g, key, "openai/gpt-4o")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestTPMOnlyKeyAllowsDefaultCompletion(t *testing.T) {
	g, hits, secret := setupQuotaGateway(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"tpm","tpmLimit":1000}`)

	recorder := chatRequest(t, g, key, "openai/gpt-4o")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestSmallBudgetAllowsClampedCompletion(t *testing.T) {
	g, hits, secret := setupQuotaGateway(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"tiny","monthlyBudgetUsd":0.01}`)

	recorder := chatRequest(t, g, key, "openai/gpt-4o")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hits = %d, want 1", hits.Load())
	}
}

func TestClampTranslatedTokens(t *testing.T) {
	body := map[string]any{
		"max_tokens":            float64(100),
		"max_completion_tokens": float64(200),
		"max_output_tokens":     float64(300),
	}
	clampTranslatedTokens(body, 50, types.FormatOpenAI)
	for _, key := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if body[key].(float64) != 50 {
			t.Errorf("%s = %v, want 50", key, body[key])
		}
	}

	gemini := map[string]any{"generationConfig": map[string]any{"maxOutputTokens": float64(100)}}
	clampTranslatedTokens(gemini, 50, types.FormatGemini)
	if got := gemini["generationConfig"].(map[string]any)["maxOutputTokens"]; got != float64(50) {
		t.Errorf("gemini maxOutputTokens = %v, want 50", got)
	}

	claude := map[string]any{"thinking": map[string]any{"budget_tokens": float64(4000)}}
	clampTranslatedTokens(claude, 50, types.FormatClaude)
	if _, ok := claude["thinking"]; ok {
		t.Errorf("thinking should be dropped when the ceiling is too small")
	}
	if claude["max_tokens"] != float64(50) {
		t.Errorf("claude max_tokens = %v, want 50", claude["max_tokens"])
	}

	responses := map[string]any{}
	clampTranslatedTokens(responses, 50, types.FormatOpenAIResponses)
	if responses["max_output_tokens"] != float64(50) {
		t.Errorf("responses max_output_tokens = %v", responses["max_output_tokens"])
	}

	openai := map[string]any{}
	clampTranslatedTokens(openai, 50, types.FormatOpenAI)
	if openai["max_tokens"] != float64(50) {
		t.Errorf("openai max_tokens = %v", openai["max_tokens"])
	}
}

func TestUnlimitedKeyHasNoReservation(t *testing.T) {
	g := newGateway(&Config{Providers: map[string][]string{}}, nil, nil)
	_, allowed, status, message, ok := g.reserveClientQuota(context.Background(), &store.ClientKey{ID: 1}, quotaEstimate{
		completionTokens: 4096,
	})
	if !ok || allowed != 0 || status != 0 || message != "" {
		t.Fatalf("ok=%v allowed=%d status=%d message=%q", ok, allowed, status, message)
	}
}

func TestCompletionBudgetClamped(t *testing.T) {
	body := map[string]any{"max_tokens": float64(999999999), "max_output_tokens": float64(500)}
	if got := requestedCompletionBudget(body); got != maxCompletionTokens {
		t.Errorf("budget = %d, want %d", got, maxCompletionTokens)
	}
	if got := body["max_tokens"].(float64); got != float64(maxCompletionTokens) {
		t.Errorf("body max_tokens = %v", got)
	}
}
