package modelsdev

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const fixture = `{
  "openai": {"models": {
    "gpt-4o": {"id":"gpt-4o","name":"GPT-4o","tool_call":true,"modalities":{"input":["text","image"]},"limit":{"context":128000},"cost":{"input":2.5,"output":10,"cache_read":1.25}},
    "gpt-4o-2024-08-06": {"id":"gpt-4o-2024-08-06","name":"GPT-4o dated","cost":{"input":4,"output":16}},
    "gpt-4.1": {"id":"gpt-4.1","name":"GPT-4.1","cost":{"input":3,"output":12}}
  }},
  "google": {"models": {
    "gemini-2.5-pro": {"id":"gemini-2.5-pro","name":"Gemini 2.5 Pro","reasoning":true,"limit":{"context":1000000},"cost":{"input":1.25,"output":10}}
  }},
  "anthropic": {"models": {
    "claude-opus-4-5": {"id":"claude-opus-4-5","name":"Claude Opus 4.5","cost":{"input":5,"output":25}},
    "claude-haiku-4-5-20251001": {"id":"claude-haiku-4-5-20251001","name":"Claude Haiku 4.5","cost":{"input":1,"output":5}}
  }},
  "zhipuai": {"models": {
    "glm-4.5": {"id":"glm-4.5","name":"GLM-4.5","cost":{"input":0.6,"output":2.2}}
  }},
  "openrouter": {"models": {
    "openai/gpt-4o:free": {"id":"openai/gpt-4o:free","name":"GPT-4o (free)","cost":{"input":0,"output":0}}
  }}
}`

func newFixtureClient(t *testing.T) (*Client, *int32) {
	t.Helper()
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(fixture))
	}))
	t.Cleanup(server.Close)
	return NewClient(server.URL), &requests
}

func TestLookupAliasesAndNormalization(t *testing.T) {
	client, _ := newFixtureClient(t)
	ctx := context.Background()

	models, err := client.Lookup(ctx, "gemini", []string{"gemini-2.5-pro"})
	if err != nil {
		t.Fatal(err)
	}
	if models["gemini-2.5-pro"].Cost == nil || models["gemini-2.5-pro"].Cost.Input == nil || *models["gemini-2.5-pro"].Cost.Input != 1.25 {
		t.Errorf("gemini lookup = %#v", models)
	}

	models, err = client.Lookup(ctx, "glm", []string{"GLM-4.5"})
	if err != nil {
		t.Fatal(err)
	}
	if models["GLM-4.5"].Cost == nil || models["GLM-4.5"].Cost.Input == nil || *models["GLM-4.5"].Cost.Input != 0.6 {
		t.Errorf("glm lookup = %#v", models)
	}

	models, err = client.Lookup(ctx, "openai", []string{"gpt-4o-2024-08-06"})
	if err != nil {
		t.Fatal(err)
	}
	if models["gpt-4o-2024-08-06"].Cost == nil || models["gpt-4o-2024-08-06"].Cost.Input == nil || *models["gpt-4o-2024-08-06"].Cost.Input != 4 {
		t.Errorf("exact dated lookup = %#v", models)
	}

	models, err = client.Lookup(ctx, "anthropic", []string{"claude-opus-4-5-2025-11-01"})
	if err != nil {
		t.Fatal(err)
	}
	if models["claude-opus-4-5-2025-11-01"].Cost == nil || models["claude-opus-4-5-2025-11-01"].Cost.Output == nil || *models["claude-opus-4-5-2025-11-01"].Cost.Output != 25 {
		t.Errorf("normalized lookup = %#v", models)
	}

	models, err = client.Lookup(ctx, "openai", []string{"gpt-4-1"})
	if err != nil {
		t.Fatal(err)
	}
	if models["gpt-4-1"].Cost == nil || models["gpt-4-1"].Cost.Input == nil || *models["gpt-4-1"].Cost.Input != 3 {
		t.Errorf("variant lookup = %#v", models)
	}

	models, err = client.Lookup(ctx, "anthropic", []string{"claude-haiku-4-5"})
	if err != nil {
		t.Fatal(err)
	}
	if models["claude-haiku-4-5"].Cost == nil || models["claude-haiku-4-5"].Cost.Output == nil || *models["claude-haiku-4-5"].Cost.Output != 5 {
		t.Errorf("dated key lookup = %#v", models)
	}
}

func TestLookupDoesNotMatchFreeVariant(t *testing.T) {
	client, _ := newFixtureClient(t)
	models, err := client.Lookup(context.Background(), "openrouter", []string{"openai/gpt-4o"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := models["openai/gpt-4o"]; ok {
		t.Errorf("paid model matched free variant: %#v", models)
	}
}

func TestLookupRefusesCrossHostRedirect(t *testing.T) {
	var hits int32
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(fixture))
	}))
	defer sink.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(sink.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	client := NewClient(origin.URL)
	if _, err := client.Lookup(context.Background(), "openai", []string{"gpt-4o"}); err == nil {
		t.Fatal("expected cross-origin redirect error")
	} else if !strings.Contains(err.Error(), "refusing cross-origin redirect") {
		t.Errorf("err = %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("sink hits = %d, want 0", got)
	}
}

func TestLookupCachesCatalog(t *testing.T) {
	client, requests := newFixtureClient(t)
	for i := 0; i < 2; i++ {
		if _, err := client.Lookup(context.Background(), "openai", []string{"gpt-4o"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(requests); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}
