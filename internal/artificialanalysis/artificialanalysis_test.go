package artificialanalysis

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const fixture = `{
  "pagination": {"page": 1, "total_pages": 1, "has_more": false},
  "data": [
    {
      "id": "id-gpt41", "name": "GPT-4.1", "slug": "gpt-4-1",
      "model_creator": {"id": "openai", "name": "OpenAI"},
      "evaluations": {"artificial_analysis_intelligence_index": 57.2},
      "performance": {"median_output_tokens_per_second": 120.5}
    },
    {
      "id": "id-sonnet4", "name": "Claude Sonnet 4", "slug": "claude-4-sonnet",
      "model_creator": {"id": "anthropic", "name": "Anthropic"},
      "evaluations": {"artificial_analysis_intelligence_index": 58},
      "performance": {"median_output_tokens_per_second": 90}
    },
    {
      "id": "id-llama33", "name": "Llama 3.3 70B", "slug": "llama-3-3-70b",
      "model_creator": {"id": "meta", "name": "Meta"},
      "evaluations": {"artificial_analysis_intelligence_index": 40},
      "performance": {"median_output_tokens_per_second": 210}
    },
    {
      "id": "id-no-score", "name": "No Score", "slug": "no-score",
      "model_creator": {"id": "none", "name": "None"},
      "evaluations": {"artificial_analysis_intelligence_index": null},
      "performance": {}
    }
  ]
}`

func newFixture(t *testing.T) (*Client, *int32) {
	t.Helper()
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		if r.Header.Get("x-api-key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, fixture)
	}))
	t.Cleanup(server.Close)
	return NewClient("test-key", server.URL), &requests
}

func TestLookupScores(t *testing.T) {
	client, _ := newFixture(t)
	scores, err := client.Lookup(context.Background(), []string{
		"gpt-4.1",
		"claude-sonnet-4-20250514",
		"meta-llama/Llama-3.3-70B-Instruct-Turbo",
		"unknown-model",
	})
	if err != nil {
		t.Fatal(err)
	}

	if score := scores["gpt-4.1"]; score.IntelligenceIndex == nil || *score.IntelligenceIndex != 57.2 {
		t.Errorf("gpt-4.1 = %#v", score)
	}
	if score := scores["claude-sonnet-4-20250514"]; score.IntelligenceIndex == nil || *score.IntelligenceIndex != 58 {
		t.Errorf("claude = %#v", score)
	}
	if score := scores["meta-llama/Llama-3.3-70B-Instruct-Turbo"]; score.IntelligenceIndex == nil || *score.IntelligenceIndex != 40 {
		t.Errorf("llama = %#v", score)
	}
	if _, ok := scores["unknown-model"]; ok {
		t.Error("unknown model matched")
	}
	if _, ok := scores["no-score"]; ok {
		t.Error("unscored model matched")
	}
}

func TestLookupVariantMatch(t *testing.T) {
	client, _ := newFixture(t)
	scores, err := client.Lookup(context.Background(), []string{
		"openai/GPT-4_1",
		"accounts/openai/models/gpt-4.1-20250514",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"openai/GPT-4_1", "accounts/openai/models/gpt-4.1-20250514"} {
		if score := scores[id]; score.IntelligenceIndex == nil || *score.IntelligenceIndex != 57.2 {
			t.Errorf("%s = %#v", id, score)
		}
	}
}

func TestLookupCaches(t *testing.T) {
	client, requests := newFixture(t)
	for i := 0; i < 2; i++ {
		if _, err := client.Lookup(context.Background(), []string{"gpt-4.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(requests); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}

func TestDisabledWithoutKey(t *testing.T) {
	client := NewClient("", "")
	if client.Enabled() {
		t.Fatal("client should be disabled")
	}
	scores, err := client.Lookup(context.Background(), []string{"gpt-4.1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(scores) != 0 {
		t.Errorf("scores = %#v", scores)
	}
}

func TestLookupRefusesCrossHostRedirect(t *testing.T) {
	var hits int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, fixture)
	}))
	defer sink.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(sink.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	client := NewClient("test-key", origin.URL)
	if _, err := client.Lookup(context.Background(), []string{"gpt-4.1"}); err == nil {
		t.Fatal("expected cross-origin redirect error")
	} else if !strings.Contains(err.Error(), "refusing cross-origin redirect") {
		t.Errorf("err = %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("sink hits = %d, want 0", got)
	}
}

func TestLookupRejectsBadKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := NewClient("wrong", server.URL)
	if _, err := client.Lookup(context.Background(), []string{"gpt-4.1"}); err == nil {
		t.Fatal("expected an error")
	}
}
