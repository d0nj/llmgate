package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func saveTransportProvider(t *testing.T, g *Gateway, baseURL string) {
	t.Helper()
	ctx := context.Background()
	definition := provider.Provider{
		ID:      "gemini",
		Alias:   "gemini",
		BaseURL: baseURL,
		Format:  types.FormatGemini,
		Models: []provider.Model{{
			ID: "gemini-2.5-pro", Name: "gemini-2.5-pro", Kind: "llm",
		}},
	}
	if err := g.store.SaveProvider(ctx, definition); err != nil {
		t.Fatal(err)
	}
	if _, err := g.store.AddProviderKey(ctx, definition.ID, "gemini-key"); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidGeminiModelIsClientErrorWithoutCooldown(t *testing.T) {
	g, _, _ := setupP0(t)
	saveTransportProvider(t, g, "http://127.0.0.1:1")

	for attempt := 0; attempt < 4; attempt++ {
		recorder := chatRequest(t, g, "", "gemini/a b")
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
		}
		if got := recorder.Header().Get("x-llmgate-attempts"); got != "1" {
			t.Errorf("attempts = %q, want 1", got)
		}
	}
	if health := g.routeHealthSnapshot(); len(health) != 0 {
		t.Errorf("health entries = %d, want 0", len(health))
	}
}

func TestCrossHostRedirectIsNotRetriedOrCooled(t *testing.T) {
	g, _, _ := setupP0(t)
	var sinkHits int
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sinkHits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[]}`))
	}))
	defer sink.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(sink.URL, "127.0.0.1", "localhost", 1), http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	saveTransportProvider(t, g, origin.URL)

	for attempt := 0; attempt < 2; attempt++ {
		recorder := chatRequest(t, g, "", "gemini/gemini-2.5-pro")
		if recorder.Code != http.StatusBadGateway {
			t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
		}
		if got := recorder.Header().Get("x-llmgate-attempts"); got != "1" {
			t.Errorf("attempts = %q, want 1", got)
		}
	}
	if sinkHits != 0 {
		t.Errorf("sink hits = %d, want 0", sinkHits)
	}
	health := g.routeHealthSnapshot()
	if len(health) != 0 {
		t.Errorf("health entries = %d, want 0", len(health))
	}
}
