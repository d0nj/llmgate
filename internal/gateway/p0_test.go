package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"llmgate/internal/combo"
	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/types"
)

func applyGatewayMigrations(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	entries, err := os.ReadDir(filepath.Join("..", "..", "drizzle"))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join("..", "..", "drizzle", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(data), "--> statement-breakpoint") {
			statement = strings.TrimSpace(statement)
			if statement == "" {
				continue
			}
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("migration %s: %v", name, err)
			}
		}
	}
}

func p0Providers() []provider.Provider {
	return []provider.Provider{
		{
			ID: "openai", Alias: "openai", BaseURL: "https://api.openai.com/v1/chat/completions",
			Format: types.FormatOpenAI, ForceStream: true,
			Auth: provider.Auth{Header: "Authorization", Scheme: "bearer"},
			Models: []provider.Model{{
				ID: "gpt-4o", Name: "gpt-4o", Kind: "llm",
				ContextWindow: 128000, Capabilities: []string{"tools", "vision"},
				InputPrice: 2, OutputPrice: 8, CachedInputPrice: 1, IntelligenceIndex: 70, Speed: 100,
			}},
		},
		{
			ID: "groq", Alias: "groq", BaseURL: "https://api.groq.com/openai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: provider.Auth{Header: "Authorization", Scheme: "bearer"},
			Models: []provider.Model{{
				ID: "llama-3.3-70b-versatile", Name: "llama-3.3-70b-versatile", Kind: "llm",
				ContextWindow: 128000, Capabilities: []string{"tools"},
				InputPrice: 0.5, OutputPrice: 1.5, IntelligenceIndex: 40, Speed: 200,
			}},
		},
	}
}

func setupP0(t *testing.T) (*Gateway, *store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "llmgate.db")
	applyGatewayMigrations(t, path)
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	ctx := context.Background()
	for _, definition := range p0Providers() {
		if err := st.SaveProvider(ctx, definition); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AddProviderKey(ctx, definition.ID, "sk-"+definition.ID); err != nil {
			t.Fatal(err)
		}
	}
	sessionSecret, err := st.EnsureSessionSecret(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Aliases: map[string]string{}, Combos: map[string]combo.Combo{}, Providers: map[string][]string{}}
	return newGateway(cfg, nil, st), st, sessionSecret
}

func setProviderURL(t *testing.T, st *store.Store, providerID, url string) {
	t.Helper()
	ctx := context.Background()
	definition, err := st.ProviderDefinition(ctx, providerID)
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil {
		t.Fatalf("provider %q not found", providerID)
	}
	definition.BaseURL = url
	if err := st.SaveProvider(ctx, *definition); err != nil {
		t.Fatal(err)
	}
}

func sessionCookie(secret string) string {
	expires := time.Now().Add(time.Hour).UnixMilli()
	value := "v1." + strconv.FormatInt(expires, 10)
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write([]byte(value))
	return "llmgate_session=" + value + "." + hex.EncodeToString(mac.Sum(nil))
}

func adminPost(t *testing.T, handler http.Handler, secret, body string) *httptest.ResponseRecorder {
	t.Helper()
	return post(t, handler, "/admin", body, map[string]string{"Cookie": sessionCookie(secret)})
}

func createClientKey(t *testing.T, g *Gateway, sessionSecret, body string) (int64, string) {
	t.Helper()
	if body == "" {
		body = `{"action":"add-client-key","name":"test"}`
	}
	rec := adminPost(t, g, sessionSecret, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key status = %d body = %s", rec.Code, rec.Body.String())
	}
	var response struct {
		ID  int64  `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Key == "" {
		t.Fatal("plaintext key missing from create response")
	}
	return response.ID, response.Key
}

func chatRequest(t *testing.T, handler http.Handler, key, model string) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	return post(t, handler, "/v1/chat/completions",
		fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, model), headers)
}

func TestClientKeyIsHashedAndScoped(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	_, clientKey := createClientKey(t, g, sessionSecret, `{"action":"add-client-key","name":"app","allowedModels":["groq/*"]}`)

	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(st.Path()))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var storedHash string
	if err := db.QueryRow(`SELECT key_hash FROM client_keys LIMIT 1`).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	expected := fmt.Sprintf("sha512:%x", sha512.Sum512([]byte(clientKey)))
	if storedHash != expected {
		t.Errorf("stored hash = %q, want sha512 of the key", storedHash)
	}
	if storedHash == clientKey {
		t.Fatal("plaintext key stored")
	}

	rec := chatRequest(t, g, clientKey, "openai/gpt-4o")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("openai request status = %d body = %s", rec.Code, rec.Body.String())
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"llama","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
	}))
	defer upstream.Close()
	setProviderURL(t, g.store, "groq", upstream.URL)
	rec = chatRequest(t, g, clientKey, "groq/llama-3.3-70b-versatile")
	if rec.Code != http.StatusOK {
		t.Fatalf("groq request status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestRequestHeadersAndUsage(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	_, clientKey := createClientKey(t, g, sessionSecret, "")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1000,"completion_tokens":500,"total_tokens":1500}}`)
	}))
	defer upstream.Close()
	setProviderURL(t, g.store, "openai", upstream.URL)

	rec := chatRequest(t, g, clientKey, "openai/gpt-4o")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("x-llmgate-request-id") == "" {
		t.Error("missing request id header")
	}
	if got := rec.Header().Get("x-llmgate-provider"); got != "openai" {
		t.Errorf("provider header = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-model"); got != "gpt-4o" {
		t.Errorf("model header = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-strategy"); got != "direct" {
		t.Errorf("strategy header = %q", got)
	}

	totals, err := st.UsageTotalsSince(context.Background(), time.Now().Add(-time.Minute).UnixMilli(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if totals.Requests != 1 || totals.PromptTokens != 1000 || totals.CompletionTokens != 500 {
		t.Errorf("usage totals = %+v", totals)
	}
	if totals.CostUSD <= 0 {
		t.Errorf("cost = %v", totals.CostUSD)
	}

	usageRec := adminPost(t, g, sessionSecret, `{"action":"usage"}`)
	if usageRec.Code != http.StatusOK {
		t.Fatalf("usage status = %d", usageRec.Code)
	}
	body := decode(t, usageRec)
	if body["totals"] == nil || body["events"] == nil {
		t.Errorf("usage body = %v", body)
	}
}

func TestBudgetAndRateLimits(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	keyID, clientKey := createClientKey(t, g, sessionSecret,
		`{"action":"add-client-key","name":"limited","monthlyBudgetUsd":0.000001,"rpmLimit":1,"tpmLimit":10}`)

	seed := store.UsageEvent{
		ID: "seed", CreatedAt: time.Now().UnixMilli(), ClientKeyID: &keyID,
		Status: 200, CostUSD: 1, PromptTokens: 100,
	}
	if err := st.RecordUsage(context.Background(), seed); err != nil {
		t.Fatal(err)
	}

	rec := chatRequest(t, g, clientKey, "openai/gpt-4o")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestCheapestRoutingSelectsLowerPrice(t *testing.T) {
	g, _, sessionSecret := setupP0(t)
	_, clientKey := createClientKey(t, g, sessionSecret, "")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	ctx := context.Background()
	setProviderURL(t, g.store, "openai", upstream.URL)
	setProviderURL(t, g.store, "groq", upstream.URL)
	combo := combo.Combo{Strategy: "cheapest", Models: []string{"openai/gpt-4o", "groq/llama-3.3-70b-versatile"}}
	if err := g.store.SetCombo(ctx, "smart", combo.Strategy, combo.Models, combo.Config); err != nil {
		t.Fatal(err)
	}

	rec := chatRequest(t, g, clientKey, "smart")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("x-llmgate-strategy"); got != "cheapest" {
		t.Errorf("strategy header = %q", got)
	}
	if got := rec.Header().Get("x-llmgate-provider"); got != "groq" {
		t.Errorf("provider header = %q, want groq", got)
	}
}

func TestTransportBaseURLSurvivesProviderBaseURL(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	var transportPaths, providerPaths []string
	handler := func(paths *[]string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			*paths = append(*paths, r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"multi-1","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
	}
	transportServer := httptest.NewServer(handler(&transportPaths))
	defer transportServer.Close()
	providerServer := httptest.NewServer(handler(&providerPaths))
	defer providerServer.Close()

	ctx := context.Background()
	definition := provider.Provider{
		ID: "multi", Alias: "multi", BaseURL: providerServer.URL + "/provider",
		Format: types.FormatOpenAI,
		Auth:   provider.Auth{Header: "Authorization", Scheme: "bearer"},
		Models: []provider.Model{{ID: "multi-1", Name: "multi-1", Kind: "llm"}},
		Transports: []provider.Transport{{
			Format:  types.FormatOpenAI,
			BaseURL: transportServer.URL + "/transport",
		}},
	}
	if err := st.SaveProvider(ctx, definition); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProviderKey(ctx, "multi", "sk-multi"); err != nil {
		t.Fatal(err)
	}
	rec := adminPost(t, g, sessionSecret, `{"action":"set-provider-base-url","provider":"multi","baseUrl":"`+providerServer.URL+`/updated"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set base url status = %d, body = %s", rec.Code, rec.Body.String())
	}

	_, clientKey := createClientKey(t, g, sessionSecret, "")
	rec = chatRequest(t, g, clientKey, "multi/multi-1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(transportPaths) != 1 || transportPaths[0] != "/transport" {
		t.Errorf("transport paths = %v, want [/transport]", transportPaths)
	}
	if len(providerPaths) != 0 {
		t.Errorf("provider URL was used: %v", providerPaths)
	}
}

func TestStreamCarriesRequestHeaders(t *testing.T) {
	g, _, sessionSecret := setupP0(t)
	_, clientKey := createClientKey(t, g, sessionSecret, "")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":1}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer upstream.Close()
	setProviderURL(t, g.store, "openai", upstream.URL)

	body := `{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	rec := post(t, g, "/v1/chat/completions", body, map[string]string{"Authorization": "Bearer " + clientKey})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("x-llmgate-request-id") == "" || rec.Header().Get("x-llmgate-provider") != "openai" {
		t.Errorf("headers = %v", rec.Header())
	}
}
