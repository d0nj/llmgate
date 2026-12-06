package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func adminGet(t *testing.T, handler http.Handler, sessionSecret string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req.Header.Set("Cookie", sessionCookie(sessionSecret))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAdminGetReturnsMethodNotAllowed(t *testing.T) {
	g, _, sessionSecret := setupP0(t)
	rec := adminGet(t, g, sessionSecret)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestAdminSetProviderStoresDisplayName(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	rec := adminPost(t, g, sessionSecret, `{
		"action":"set-provider",
		"provider":{
			"id":"acme",
			"alias":"acme",
			"displayName":"Acme AI",
			"baseUrl":"https://api.acme.test/v1/chat/completions",
			"format":"openai",
			"auth":{"header":"Authorization","scheme":"bearer"},
			"models":[]
		}
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["ok"] != true {
		t.Errorf("body = %v", body)
	}
	definition, err := st.ProviderDefinition(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil {
		t.Fatal("provider was not saved")
	}
	if definition.DisplayName != "Acme AI" {
		t.Errorf("displayName = %q", definition.DisplayName)
	}
}

func TestAdminConnectProviderSavesDefinitionAndKey(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	rec := adminPost(t, g, sessionSecret, `{
		"action":"connect-provider",
		"provider":{
			"id":"acme",
			"displayName":"Acme AI",
			"baseUrl":"https://api.acme.test/v1/chat/completions",
			"format":"openai",
			"auth":{"header":"Authorization","scheme":"bearer"},
			"models":[{"id":"acme-1","name":"Acme 1","kind":"llm"}]
		},
		"key":"sk-acme"
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["ok"] != true {
		t.Errorf("body = %v", body)
	}
	definition, err := st.ProviderDefinition(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil {
		t.Fatal("provider was not saved")
	}
	if definition.Alias != "acme" {
		t.Errorf("alias = %q, want provider id", definition.Alias)
	}
	if definition.DisplayName != "Acme AI" {
		t.Errorf("displayName = %q", definition.DisplayName)
	}
	count, err := st.ProviderKeyCount(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("key count = %d, want 1", count)
	}
	key, err := st.FirstProviderKey(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if key != "sk-acme" {
		t.Errorf("key = %q", key)
	}
}

func TestAdminConnectProviderRejectsEmptyKey(t *testing.T) {
	g, st, sessionSecret := setupP0(t)
	rec := adminPost(t, g, sessionSecret, `{
		"action":"connect-provider",
		"provider":{
			"id":"beta",
			"displayName":"Beta AI",
			"baseUrl":"https://api.beta.test/v1/chat/completions",
			"format":"openai"
		},
		"key":"   "
	}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	definition, err := st.ProviderDefinition(t.Context(), "beta")
	if err != nil {
		t.Fatal(err)
	}
	if definition != nil {
		t.Errorf("provider was saved despite invalid key: %+v", definition)
	}
	count, err := st.ProviderKeyCount(t.Context(), "beta")
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("key count = %d, want 0", count)
	}
}

func TestSyncModelsResponseEnrichesAndReportsRemoval(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models-dev.json":
			fmt.Fprint(w, `{"openai":{"models":{
				"gpt-4o":{"id":"gpt-4o","name":"GPT-4o","cost":{"input":2.5,"output":10,"cache_read":1.25},"limit":{"context":128000,"output":16384},"tool_call":true,"modalities":{"input":["text","image"]}},
				"new-model":{"id":"new-model","name":"New Model","cost":{"input":1,"output":2},"limit":{"context":64000,"output":8192}}
			}}}`)
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gpt-4o"},{"id":"new-model","display_name":"New Model"}]}`)
		default:
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	defer upstream.Close()
	t.Setenv("MODELS_DEV_URL", upstream.URL+"/models-dev.json")
	t.Setenv("ARTIFICIAL_ANALYSIS_API_KEY", "")

	g, st, sessionSecret := setupP0(t)
	setProviderURL(t, st, "openai", upstream.URL+"/v1/chat/completions")
	definition, err := st.ProviderDefinition(t.Context(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	definition.Models = append(definition.Models, provider.Model{ID: "stale", Name: "Stale", Kind: "llm"})
	if err := st.SaveProvider(t.Context(), *definition); err != nil {
		t.Fatal(err)
	}

	rec := adminPost(t, g, sessionSecret, `{"action":"sync-models","provider":"openai"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["count"] != float64(2) || body["total"] != float64(2) || body["removed"] != float64(1) {
		t.Errorf("sync counts = %v", body)
	}
	if body["priced"] != float64(2) || body["scored"] != float64(0) {
		t.Errorf("enrichment counts = %v", body)
	}

	definition, err = st.ProviderDefinition(t.Context(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	if len(definition.Models) != 2 {
		t.Fatalf("models = %#v", definition.Models)
	}
	var gpt, created *provider.Model
	for i := range definition.Models {
		switch definition.Models[i].ID {
		case "gpt-4o":
			gpt = &definition.Models[i]
		case "new-model":
			created = &definition.Models[i]
		case "stale":
			t.Error("stale model survived sync")
		}
	}
	if gpt == nil || created == nil {
		t.Fatalf("models = %#v", definition.Models)
	}
	if gpt.Name != "GPT-4o" || gpt.InputPrice != 2.5 || gpt.CachedInputPrice != 1.25 {
		t.Errorf("gpt-4o enriched = %#v", gpt)
	}
	if gpt.ContextWindow != 128000 || gpt.MaxOutputTokens != 16384 {
		t.Errorf("gpt-4o limits = %#v", gpt)
	}
	if !slices.Contains(gpt.Capabilities, "tools") || !slices.Contains(gpt.Capabilities, "vision") {
		t.Errorf("gpt-4o capabilities = %#v", gpt.Capabilities)
	}
	if created.Kind != "llm" || created.ContextWindow != 64000 {
		t.Errorf("new model = %#v", created)
	}
}

func TestSyncModelsErrorMapping(t *testing.T) {
	g, st, sessionSecret := setupP0(t)

	rec := adminPost(t, g, sessionSecret, `{"action":"sync-models","provider":"missing"}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown provider status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = adminPost(t, g, sessionSecret, `{"action":"set-provider","provider":{"id":"keyless","baseUrl":"https://api.keyless.test/v1/chat/completions","format":"openai"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create keyless status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = adminPost(t, g, sessionSecret, `{"action":"sync-models","provider":"keyless"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing key status = %d, body = %s", rec.Code, rec.Body.String())
	}

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	setProviderURL(t, st, "openai", upstream.URL+"/v1/chat/completions")
	rec = adminPost(t, g, sessionSecret, `{"action":"sync-models","provider":"openai"}`)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("fetch failure status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestAdminSetProviderBaseURLUpdatesJSONForSyncAndChat(t *testing.T) {
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models-dev.json":
			fmt.Fprint(w, `{}`)
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"gpt-4o"}]}`)
		default:
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	defer upstream.Close()
	t.Setenv("MODELS_DEV_URL", upstream.URL+"/models-dev.json")

	g, st, sessionSecret := setupP0(t)
	baseURL := upstream.URL + "/v1/chat/completions"
	rec := adminPost(t, g, sessionSecret, `{"action":"set-provider-base-url","provider":"openai","baseUrl":"`+baseURL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decode(t, rec)
	if body["ok"] != true {
		t.Errorf("body = %v", body)
	}
	if len(paths) != 0 {
		t.Fatalf("set-provider-base-url made upstream requests: %v", paths)
	}

	definition, err := st.ProviderDefinition(t.Context(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil {
		t.Fatal("openai definition missing")
	}
	if definition.BaseURL != baseURL {
		t.Errorf("stored baseUrl = %q, want %q", definition.BaseURL, baseURL)
	}

	rec = adminPost(t, g, sessionSecret, `{"action":"sync-models","provider":"openai"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync status = %d, body = %s", rec.Code, rec.Body.String())
	}

	_, clientKey := createClientKey(t, g, sessionSecret, "")
	rec = chatRequest(t, g, clientKey, "openai/gpt-4o")
	if rec.Code != http.StatusOK {
		t.Fatalf("chat status = %d, body = %s", rec.Code, rec.Body.String())
	}
	joined := strings.Join(paths, " ")
	if !strings.Contains(joined, "/v1/models") || !strings.Contains(joined, "/v1/chat/completions") {
		t.Errorf("upstream paths = %v, want sync and chat on the stored base URL", paths)
	}
}

func TestAdminValidation(t *testing.T) {
	g, _, sessionSecret := setupP0(t)
	cases := []struct {
		name string
		body string
	}{
		{
			name: "provider bad url",
			body: `{"action":"set-provider","provider":{"id":"badurl","baseUrl":"not-a-url","format":"openai"}}`,
		},
		{
			name: "provider bad format",
			body: `{"action":"set-provider","provider":{"id":"badformat","baseUrl":"https://api.example.test/v1/chat/completions","format":"graphql"}}`,
		},
		{
			name: "provider negative price",
			body: `{"action":"set-provider","provider":{"id":"badprice","baseUrl":"https://api.example.test/v1/chat/completions","format":"openai","models":[{"id":"m","inputPrice":-1}]}}`,
		},
		{
			name: "provider bad alias",
			body: `{"action":"set-provider","provider":{"id":"badalias","alias":"Bad Alias","baseUrl":"https://api.example.test/v1/chat/completions","format":"openai"}}`,
		},
		{
			name: "connect bad url",
			body: `{"action":"connect-provider","provider":{"id":"badconnect","baseUrl":"ftp://api.example.test","format":"openai"},"key":"sk-x"}`,
		},
		{
			name: "base url bad url",
			body: `{"action":"set-provider-base-url","provider":"openai","baseUrl":"nope"}`,
		},
		{
			name: "combo bad strategy",
			body: `{"action":"set-combo","name":"mix","strategy":"random","models":["openai/gpt-4o"]}`,
		},
		{
			name: "combo negative filter",
			body: `{"action":"set-combo","name":"mix","strategy":"cheapest","models":["openai/gpt-4o"],"config":{"minQuality":-1}}`,
		},
		{
			name: "combo empty models",
			body: `{"action":"set-combo","name":"mix","strategy":"fallback","models":[]}`,
		},
		{
			name: "model bad target format",
			body: `{"action":"set-model","provider":"openai","model":{"id":"candidate","targetFormat":"graphql"}}`,
		},
		{
			name: "model negative price",
			body: `{"action":"set-model","provider":"openai","model":{"id":"candidate","outputPrice":-2}}`,
		},
		{
			name: "update model bad target format",
			body: `{"action":"update-model","provider":"openai","model":"gpt-4o","targetFormat":"graphql"}`,
		},
		{
			name: "update model negative context",
			body: `{"action":"update-model","provider":"openai","model":"gpt-4o","contextWindow":-1}`,
		},
		{
			name: "delete provider missing id",
			body: `{"action":"delete-provider"}`,
		},
		{
			name: "delete provider key missing id",
			body: `{"action":"delete-provider-key","id":0}`,
		},
		{
			name: "delete client key missing id",
			body: `{"action":"delete-client-key","id":-1}`,
		},
		{
			name: "update client key missing id",
			body: `{"action":"update-client-key","revoked":true}`,
		},
		{
			name: "client key missing name",
			body: `{"action":"add-client-key"}`,
		},
		{
			name: "client key negative budget",
			body: `{"action":"add-client-key","name":"app","monthlyBudgetUsd":-1}`,
		},
		{
			name: "client key negative rpm",
			body: `{"action":"add-client-key","name":"app","rpmLimit":-1}`,
		},
		{
			name: "alias missing target",
			body: `{"action":"set-alias","alias":"fast"}`,
		},
		{
			name: "delete alias missing alias",
			body: `{"action":"delete-alias"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := adminPost(t, g, sessionSecret, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAdminHandleModelResolvesLegacyAlias(t *testing.T) {
	registry := provider.NewRegistry([]provider.Provider{{
		ID:          "sambanova",
		DisplayName: "SambaNova",
		Alias:       "samba",
		BaseURL:     "https://api.sambanova.test/v1/chat/completions",
		Format:      types.FormatOpenAI,
		Models: []provider.Model{{
			ID:   "Meta-Llama-3.3-70B-Instruct",
			Name: "Meta Llama 3.3 70B Instruct",
			Kind: "llm",
		}},
	}})
	g := New(&Config{Providers: map[string][]string{}}, registry)

	for _, requestPath := range []string{
		"/v1/models/samba/Meta-Llama-3.3-70B-Instruct",
		"/v1/models/sambanova/Meta-Llama-3.3-70B-Instruct",
	} {
		req := httptest.NewRequest(http.MethodGet, requestPath, nil)
		req.Host = "localhost"
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", requestPath, rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["id"] != "sambanova/Meta-Llama-3.3-70B-Instruct" {
			t.Errorf("%s: id = %v", requestPath, body["id"])
		}
	}
}
