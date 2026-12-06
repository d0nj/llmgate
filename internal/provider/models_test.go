package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestModelsURL(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		want    string
	}{
		{"openai", "https://api.openai.com/v1/chat/completions", "https://api.openai.com/v1/models"},
		{"anthropic", "https://api.anthropic.com/v1/messages", "https://api.anthropic.com/v1/models"},
		{"responses", "https://api.openai.com/v1/responses", "https://api.openai.com/v1/models"},
		{"models", "https://api.example.com/v1/models", "https://api.example.com/v1/models"},
		{"root", "https://api.example.com", "https://api.example.com/models"},
		{
			"gemini",
			"https://generativelanguage.googleapis.com/v1beta/models",
			"https://generativelanguage.googleapis.com/v1beta/models?pageSize=1000",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ModelsURL(Provider{ID: tc.name, BaseURL: tc.baseURL})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("ModelsURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFetchModelsOpenAI(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"gpt-4o-mini","display_name":"GPT-4o mini"}]}`))
	}))
	defer server.Close()

	models, err := FetchModels(context.Background(), Provider{
		ID:      "openai",
		BaseURL: server.URL + "/v1/chat/completions",
		Auth:    Auth{Header: "Authorization", Scheme: "bearer"},
	}, "sk-test")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/models" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if len(models) != 2 || models[0].ID != "gpt-4o" || models[1].Name != "GPT-4o mini" {
		t.Errorf("models = %#v", models)
	}
}

func TestFetchModelsRefusesCrossHostRedirect(t *testing.T) {
	var hits int32
	var sinkAuth string
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sinkAuth = r.Header.Get("Authorization")
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"gpt-4o"}]}`))
	}))
	defer sink.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(sink.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	_, err := FetchModels(context.Background(), Provider{
		ID:      "openai",
		BaseURL: origin.URL + "/v1/chat/completions",
		Auth:    Auth{Header: "Authorization", Scheme: "bearer"},
	}, "sk-secret")
	if err == nil {
		t.Fatal("expected cross-origin redirect error")
	}
	if !strings.Contains(err.Error(), "refusing cross-origin redirect") {
		t.Errorf("err = %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 0 {
		t.Errorf("sink hits = %d, want 0", got)
	}
	if sinkAuth != "" {
		t.Errorf("credential reached the sink: %q", sinkAuth)
	}
}

func TestFetchModelsGemini(t *testing.T) {
	var gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-pro","displayName":"Gemini 2.5 Pro"}]}`))
	}))
	defer server.Close()

	models, err := FetchModels(context.Background(), Provider{
		ID:      "gemini",
		BaseURL: server.URL + "/v1beta/models",
		Auth:    Auth{Header: "x-goog-api-key", Scheme: "raw"},
	}, "google-key")
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "google-key" {
		t.Errorf("key = %q", gotKey)
	}
	if len(models) != 1 || models[0].ID != "gemini-2.5-pro" {
		t.Errorf("models = %#v", models)
	}
}
