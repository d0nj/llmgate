package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func TestModelsAuthorization(t *testing.T) {
	g, _, secret := setupP0(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"models"}`)

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	recorder := httptest.NewRecorder()
	g.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("without key status = %d, want 401", recorder.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Errorf("with key status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/models/openai/gpt-4o", nil)
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("model detail without key status = %d, want 401", recorder.Code)
	}
}

func TestCountTokensAuthorization(t *testing.T) {
	g, _, secret := setupP0(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"count"}`)

	withoutKey := post(t, g, "/v1/messages/count_tokens", `{"model":"openai/gpt-4o","messages":[]}`, nil)
	if withoutKey.Code != http.StatusUnauthorized {
		t.Errorf("without key status = %d, want 401", withoutKey.Code)
	}
	withKey := post(t, g, "/v1/messages/count_tokens", `{"model":"openai/gpt-4o","messages":[]}`, map[string]string{
		"Authorization": "Bearer " + key,
	})
	if withKey.Code != http.StatusOK {
		t.Errorf("with key status = %d body = %s", withKey.Code, withKey.Body.String())
	}
}

func TestDisableAPIKeyAuthOnlyAppliesLocally(t *testing.T) {
	g, _, secret := setupP0(t)
	_, key := createClientKey(t, g, secret, `{"action":"add-client-key","name":"local"}`)

	rec := adminPost(t, g, secret, `{"action":"set-settings","disableApiKeyAuth":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable auth status = %d body = %s", rec.Code, rec.Body.String())
	}

	local := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	local.Host = "localhost:20127"
	recorder := httptest.NewRecorder()
	g.ServeHTTP(recorder, local)
	if recorder.Code != http.StatusOK {
		t.Errorf("local without key status = %d, want 200", recorder.Code)
	}

	localInvalid := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	localInvalid.Host = "127.0.0.1:20127"
	localInvalid.Header.Set("Authorization", "Bearer wrong")
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, localInvalid)
	if recorder.Code != http.StatusOK {
		t.Errorf("local with invalid key status = %d, want 200", recorder.Code)
	}

	remote := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	remote.Host = "gateway.example.com"
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, remote)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("remote without key status = %d, want 401", recorder.Code)
	}

	remote.Header.Set("Authorization", "Bearer "+key)
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, remote)
	if recorder.Code != http.StatusOK {
		t.Errorf("remote with key status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	rec = adminPost(t, g, secret, `{"action":"set-settings","disableApiKeyAuth":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable auth status = %d body = %s", rec.Code, rec.Body.String())
	}
	after := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	after.Host = "localhost:20127"
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, after)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("local without key after re-enable status = %d, want 401", recorder.Code)
	}
}

func TestRemoteHostsCannotUseOpenMode(t *testing.T) {
	g, _, _ := setupP0(t)

	for _, host := range []string{
		"localhost",
		"localhost.",
		"app.localhost",
		"127.0.0.1:20127",
		"127.1.2.3",
		"[::1]:20127",
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Host = host
		recorder := httptest.NewRecorder()
		g.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusOK {
			t.Errorf("local host %q status = %d, want 200", host, recorder.Code)
		}
	}

	for _, host := range []string{
		"10.0.0.5:20127",
		"172.16.0.5:20127",
		"192.168.1.10:20127",
		"169.254.1.1",
		"0.0.0.0:20127",
		"fd00::1",
		"fe80::1",
		"gateway.example.com",
	} {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Host = host
		recorder := httptest.NewRecorder()
		g.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("non-local host %q status = %d, want 401", host, recorder.Code)
		}
	}
}

func TestForwardedHostDeterminesLocal(t *testing.T) {
	t.Setenv("TRUST_PROXY", "true")
	g, _, _ := setupP0(t)

	remote := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	remote.Host = "127.0.0.1:20127"
	remote.Header.Set("X-Forwarded-Host", "gateway.example.com, proxy.internal")
	recorder := httptest.NewRecorder()
	g.ServeHTTP(recorder, remote)
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("forwarded remote status = %d, want 401", recorder.Code)
	}

	local := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	local.Host = "127.0.0.1:20127"
	local.Header.Set("X-Forwarded-Host", "app.localhost")
	recorder = httptest.NewRecorder()
	g.ServeHTTP(recorder, local)
	if recorder.Code != http.StatusOK {
		t.Errorf("forwarded local status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestAdminRejectsCrossOriginAndNonJSON(t *testing.T) {
	g, _, secret := setupP0(t)
	cookie := sessionCookie(secret)
	body := `{"action":"usage"}`

	crossOrigin := post(t, g, "/admin", body, map[string]string{
		"Cookie": cookie, "Origin": "https://evil.example",
	})
	if crossOrigin.Code != http.StatusForbidden {
		t.Errorf("cross-origin status = %d, want 403", crossOrigin.Code)
	}

	plain := post(t, g, "/admin", body, map[string]string{
		"Cookie": cookie, "Origin": "http://example.com", "Content-Type": "text/plain",
	})
	if plain.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain status = %d, want 415", plain.Code)
	}

	sameOrigin := post(t, g, "/admin", body, map[string]string{
		"Cookie": cookie, "Origin": "http://localhost",
	})
	if sameOrigin.Code != http.StatusOK {
		t.Errorf("same-origin status = %d body = %s", sameOrigin.Code, sameOrigin.Body.String())
	}
}

func TestCORSAllowlist(t *testing.T) {
	req := httptest.NewRequest(http.MethodOptions, "/v1/models", nil)
	req.Header.Set("Origin", "https://app.example")
	recorder := httptest.NewRecorder()
	setCORS(recorder, req, "")
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("default ACAO = %q, want empty", got)
	}

	origins := " https://other.example , https://allowed.example "

	req = httptest.NewRequest(http.MethodOptions, "/v1/models", nil)
	req.Header.Set("Origin", "https://app.example")
	recorder = httptest.NewRecorder()
	setCORS(recorder, req, origins)
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unlisted ACAO = %q, want empty", got)
	}

	req = httptest.NewRequest(http.MethodOptions, "/v1/models", nil)
	req.Header.Set("Origin", "https://allowed.example")
	recorder = httptest.NewRecorder()
	setCORS(recorder, req, origins)
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "https://allowed.example" {
		t.Errorf("allowed ACAO = %q", got)
	}

	req = httptest.NewRequest(http.MethodOptions, "/v1/models", nil)
	req.Header.Set("Origin", "https://allowed.example.evil.example")
	recorder = httptest.NewRecorder()
	setCORS(recorder, req, origins)
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("prefix ACAO = %q, want empty", got)
	}

	req = httptest.NewRequest(http.MethodOptions, "/admin", nil)
	req.Header.Set("Origin", "https://allowed.example")
	recorder = httptest.NewRecorder()
	setCORS(recorder, req, origins)
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("admin ACAO = %q, want empty", got)
	}
}

func TestProviderToolsRejectedForClaude(t *testing.T) {
	g, _, secret := setupP0(t)
	ctx := context.Background()
	definition := provider.Provider{
		ID:      "anthropic",
		Alias:   "anthropic",
		BaseURL: "http://127.0.0.1:1",
		Format:  types.FormatClaude,
		Models: []provider.Model{{
			ID: "claude-test", Name: "claude-test", Kind: "llm",
		}},
	}
	if err := g.store.SaveProvider(ctx, definition); err != nil {
		t.Fatal(err)
	}
	if _, err := g.store.AddProviderKey(ctx, definition.ID, "claude-key"); err != nil {
		t.Fatal(err)
	}

	body := `{"model":"anthropic/claude-test","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"web_search_20250305","name":"web_search"}]}`
	recorder := post(t, g, "/v1/messages", body, nil)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	recorder = adminPost(t, g, secret, `{"action":"set-settings","allowProviderServerTools":true}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("allow provider tools status = %d body = %s", recorder.Code, recorder.Body.String())
	}
	recorder = post(t, g, "/v1/messages", body, nil)
	if recorder.Code == http.StatusBadRequest {
		t.Fatalf("opt-in still rejected: %s", recorder.Body.String())
	}
}

func TestGeminiModelSaveValidation(t *testing.T) {
	g, _, secret := setupP0(t)
	saveTransportProvider(t, g, "http://127.0.0.1:1")

	recorder := adminPost(t, g, secret, `{"action":"set-model","provider":"gemini","model":{"id":"../bad","name":"bad","kind":"llm"}}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s", recorder.Code, recorder.Body.String())
	}

	recorder = adminPost(t, g, secret, `{"action":"update-model","provider":"gemini","model":"gemini-2.5-pro","upstreamId":"../bad"}`)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("update status = %d body = %s", recorder.Code, recorder.Body.String())
	}
}
