package provider

import (
	"strings"
	"testing"

	"llmgate/internal/types"
)

func TestLoadRegistry(t *testing.T) {
	r := fixtureRegistry()
	if r == nil {
		t.Fatal("Load returned nil")
	}
	for _, id := range []string{
		"openai", "anthropic", "gemini", "openrouter", "groq", "deepseek",
		"mistral", "fireworks", "together", "cerebras", "xai", "nebius",
		"nvidia", "hyperbolic", "sambanova", "glm", "minimax",
		"vercel-ai-gateway",
	} {
		if r.Provider(id) == nil {
			t.Errorf("provider %q missing", id)
		}
	}
	if len(r.providers) < 15 {
		t.Fatalf("registry has %d providers, want at least 15", len(r.providers))
	}
}

func TestProviderLookupByAlias(t *testing.T) {
	r := fixtureRegistry()
	cases := map[string]string{
		"samba":  "sambanova",
		"ds":     "deepseek",
		"vercel": "vercel-ai-gateway",
		"glm":    "glm",
	}
	for lookup, want := range cases {
		p := r.Provider(lookup)
		if p == nil {
			t.Fatalf("provider %q not found", lookup)
		}
		if p.ID != want {
			t.Errorf("Provider(%q).ID = %q, want %q", lookup, p.ID, want)
		}
	}
	if r.Provider("cf") != nil {
		t.Error("cloudflare-ai should not be registered")
	}
}

func TestAuthDescriptors(t *testing.T) {
	r := fixtureRegistry()
	cases := []struct {
		provider string
		header   string
		scheme   string
	}{
		{"openai", "Authorization", "bearer"},
		{"anthropic", "x-api-key", "raw"},
		{"gemini", "x-goog-api-key", "raw"},
	}
	for _, tc := range cases {
		p := r.Provider(tc.provider)
		if p.Auth.Header != tc.header || p.Auth.Scheme != tc.scheme {
			t.Errorf("%s auth = %+v, want %s/%s", tc.provider, p.Auth, tc.header, tc.scheme)
		}
	}
	if got := r.Provider("anthropic").Headers["anthropic-version"]; got != "2023-06-01" {
		t.Errorf("anthropic-version = %q", got)
	}
}

func TestResolveModelIDVariants(t *testing.T) {
	r := NewRegistry([]Provider{{
		ID: "openai", Alias: "openai",
		Models: []Model{
			{ID: "gpt-4.1", Name: "GPT-4.1", Kind: "llm"},
			{ID: "gpt-4-1", Name: "Exact", Kind: "llm", UpstreamID: "exact-upstream"},
		},
	}})

	route, err := r.Resolve("openai/gpt-4-1", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Model.ID != "gpt-4-1" || route.UpstreamID != "exact-upstream" {
		t.Errorf("exact ID did not win: %+v", route.Model)
	}

	route, err = r.Resolve("openai/gpt-4.1", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Model.ID != "gpt-4.1" {
		t.Errorf("exact dotted ID did not win: %+v", route.Model)
	}

	variant := NewRegistry([]Provider{{
		ID:     "openai",
		Alias:  "openai",
		Models: []Model{{ID: "gpt-4.1", Name: "GPT-4.1", Kind: "llm"}},
	}})
	route, err = variant.Resolve("openai/gpt-4-1", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Model.ID != "gpt-4.1" {
		t.Errorf("variant resolved to %q, want persisted gpt-4.1", route.Model.ID)
	}
	if route.UpstreamID != "gpt-4.1" {
		t.Errorf("upstream = %q, want persisted ID", route.UpstreamID)
	}
}

func TestResolvePrefixed(t *testing.T) {
	r := fixtureRegistry()
	route, err := r.Resolve("groq/llama-3.3-70b-versatile", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Provider.ID != "groq" {
		t.Errorf("provider = %q", route.Provider.ID)
	}
	if route.Model.ID != "llama-3.3-70b-versatile" {
		t.Errorf("model = %q", route.Model.ID)
	}
	if route.UpstreamID != "llama-3.3-70b-versatile" {
		t.Errorf("upstream = %q", route.UpstreamID)
	}
	if route.Target != types.FormatOpenAI || route.Transport != nil {
		t.Errorf("target = %q, transport = %v", route.Target, route.Transport)
	}

	route, err = r.Resolve("openrouter/openai/gpt-4o", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Provider.ID != "openrouter" || route.Model.ID != "openai/gpt-4o" {
		t.Errorf("got %q/%q", route.Provider.ID, route.Model.ID)
	}
	if route.Model.Kind != "llm" {
		t.Errorf("synthesized kind = %q", route.Model.Kind)
	}

	route, err = r.Resolve("deepseek/deepseek-v4.1-flash", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.UpstreamID != "deepseek-flash" {
		t.Errorf("upstream = %q", route.UpstreamID)
	}

	_, err = r.Resolve("nope/some-model", nil, types.FormatOpenAI)
	if err == nil || err.Error() != `unknown provider "nope" in model "nope/some-model"` {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestResolveBareInference(t *testing.T) {
	r := fixtureRegistry()
	cases := map[string]string{
		"claude-sonnet-4-20250514": "anthropic",
		"gemini-2.5-pro":           "gemini",
		"gpt-4o":                   "openai",
		"o3-mini":                  "openai",
		"deepseek-chat":            "deepseek",
		"some-local-model":         "openai",
	}
	for model, want := range cases {
		route, err := r.Resolve(model, nil, types.FormatOpenAI)
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		if route.Provider.ID != want {
			t.Errorf("%s resolved to %q, want %q", model, route.Provider.ID, want)
		}
	}

	route, err := r.Resolve("claude-sonnet-4-5", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Provider.ID != "anthropic" || route.Model.ID != "claude-sonnet-4-5" {
		t.Errorf("got %q/%q", route.Provider.ID, route.Model.ID)
	}
}

func TestResolveAliases(t *testing.T) {
	r := fixtureRegistry()
	aliases := map[string]string{
		"fast": "groq/llama-3.3-70b-versatile",
		"self": "self",
	}
	route, err := r.Resolve("fast", aliases, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Provider.ID != "groq" || route.Model.ID != "llama-3.3-70b-versatile" {
		t.Errorf("got %q/%q", route.Provider.ID, route.Model.ID)
	}

	if _, err := r.Resolve("self", aliases, types.FormatOpenAI); err != nil {
		t.Errorf("self alias should terminate: %v", err)
	}

	if _, err := r.Resolve("missing", map[string]string{"missing": "nope/x"}, types.FormatOpenAI); err == nil {
		t.Error("expected unknown provider error for alias target")
	}
}

func TestResolveEmpty(t *testing.T) {
	if _, err := fixtureRegistry().Resolve("", nil, types.FormatOpenAI); err == nil {
		t.Fatal("expected error")
	}
}

func TestResolveTransportSelection(t *testing.T) {
	r := fixtureRegistry()

	route, err := r.Resolve("deepseek/deepseek-chat", nil, types.FormatClaude)
	if err != nil {
		t.Fatal(err)
	}
	if route.Target != types.FormatClaude || route.Transport == nil {
		t.Fatalf("target = %q, transport = %v", route.Target, route.Transport)
	}
	if !strings.Contains(route.Transport.BaseURL, "anthropic") {
		t.Errorf("base url = %q", route.Transport.BaseURL)
	}
	if route.Transport.Auth == nil || route.Transport.Auth.Header != "x-api-key" {
		t.Errorf("transport auth = %+v", route.Transport.Auth)
	}

	route, err = r.Resolve("deepseek/deepseek-chat", nil, types.FormatOpenAIResponses)
	if err != nil {
		t.Fatal(err)
	}
	if route.Target != types.FormatOpenAI || route.Transport == nil {
		t.Errorf("fallback target = %q", route.Target)
	}

	route, err = r.Resolve("anthropic/claude-sonnet-4-20250514", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Target != types.FormatClaude || route.Transport != nil {
		t.Errorf("target = %q, transport = %v", route.Target, route.Transport)
	}

	synthetic := newRegistry([]byte(`[
		{
			"id": "synth",
			"alias": "synth",
			"baseUrl": "https://synth.example/api",
			"format": "openai",
			"headers": {},
			"auth": {"header": "Authorization", "scheme": "bearer"},
			"models": [
				{"id": "weird", "name": "Weird", "kind": "llm", "targetFormat": "claude"},
				{"id": "plain", "name": "Plain", "kind": "llm"}
			]
		}
	]`))
	route, err = synthetic.Resolve("synth/weird", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Target != types.FormatClaude || route.Transport != nil {
		t.Errorf("model target = %q, transport = %v", route.Target, route.Transport)
	}

	route, err = synthetic.Resolve("synth/plain", nil, types.FormatOpenAI)
	if err != nil {
		t.Fatal(err)
	}
	if route.Target != types.FormatOpenAI {
		t.Errorf("provider fallback target = %q", route.Target)
	}
}

func TestList(t *testing.T) {
	r := fixtureRegistry()
	infos := r.List()
	if len(infos) < 15 {
		t.Fatalf("List returned %d models, want at least 15", len(infos))
	}

	byID := make(map[string]ModelInfo, len(infos))
	for _, info := range infos {
		byID[info.ID] = info
	}
	info, ok := byID["openai/gpt-4o"]
	if !ok {
		t.Fatal("openai/gpt-4o missing from List")
	}
	if info.Object != "model" || info.OwnedBy != "openai" || info.Provider != "openai" {
		t.Errorf("unexpected info: %+v", info)
	}
	if _, ok := byID["sambanova/Meta-Llama-3.3-70B-Instruct"]; !ok {
		t.Error("ID-prefixed model missing from List")
	}
	if _, ok := byID["samba/Meta-Llama-3.3-70B-Instruct"]; ok {
		t.Error("List must not use the provider alias as prefix")
	}
}

func TestListUsesProviderIDWhenAliasDiffers(t *testing.T) {
	r := NewRegistry([]Provider{{
		ID:     "stable-id",
		Alias:  "alias-label",
		Models: []Model{{ID: "model-a", Name: "Model A", Kind: "llm"}},
	}})
	infos := r.List()
	if len(infos) != 1 {
		t.Fatalf("List returned %d models", len(infos))
	}
	if infos[0].ID != "stable-id/model-a" {
		t.Errorf("ID = %q, want stable-id/model-a", infos[0].ID)
	}
	if infos[0].Provider != "stable-id" || infos[0].OwnedBy != "stable-id" {
		t.Errorf("info = %+v", infos[0])
	}
	if r.Provider("alias-label") == nil {
		t.Error("alias lookup no longer resolves")
	}
}

func fixtureRegistry() *Registry {
	return NewRegistry([]Provider{
		{
			ID: "openai", Alias: "openai", Category: "apikey", AuthType: "apikey",
			BaseURL: "https://api.openai.com/v1/chat/completions", Format: types.FormatOpenAI,
			ForceStream: true, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("gpt-4o", "gpt-4.1"),
		},
		{
			ID: "anthropic", Alias: "anthropic", Category: "apikey", AuthType: "apikey",
			BaseURL: "https://api.anthropic.com/v1/messages", Format: types.FormatClaude,
			Headers: map[string]string{"anthropic-version": "2023-06-01"},
			Auth:    Auth{Header: "x-api-key", Scheme: "raw"},
			Models:  testModels("claude-sonnet-4-20250514"),
		},
		{
			ID: "gemini", Alias: "gemini", Category: "apikey", AuthType: "apikey",
			BaseURL: "https://generativelanguage.googleapis.com/v1beta/models", Format: types.FormatGemini,
			Auth:   Auth{Header: "x-goog-api-key", Scheme: "raw"},
			Models: testModels("gemini-2.5-pro"),
		},
		{
			ID: "openrouter", Alias: "openrouter", Category: "apikey", AuthType: "apikey",
			BaseURL: "https://openrouter.ai/api/v1/chat/completions", Format: types.FormatOpenAI,
			Auth: Auth{Header: "Authorization", Scheme: "bearer"},
		},
		{
			ID: "groq", Alias: "groq", Category: "apikey", AuthType: "apikey",
			BaseURL: "https://api.groq.com/openai/v1/chat/completions", Format: types.FormatOpenAI,
			Auth:   Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("llama-3.3-70b-versatile"),
		},
		{
			ID: "deepseek", Alias: "deepseek", Aliases: []string{"ds"}, Category: "apikey", AuthType: "apikey",
			BaseURL: "https://api.deepseek.com/chat/completions", Format: types.FormatOpenAI,
			Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: []Model{
				{ID: "deepseek-chat", Name: "deepseek-chat", Kind: "llm"},
				{ID: "deepseek-v4.1-flash", Name: "deepseek-v4.1-flash", Kind: "llm", UpstreamID: "deepseek-flash"},
			},
			Transports: []Transport{
				{Format: types.FormatOpenAI, BaseURL: "https://api.deepseek.com/chat/completions", Auth: &Auth{Header: "Authorization", Scheme: "bearer"}},
				{Format: types.FormatClaude, BaseURL: "https://api.deepseek.com/anthropic/v1/messages", Auth: &Auth{Header: "x-api-key", Scheme: "raw"}},
			},
		},
		{
			ID: "mistral", Alias: "mistral", BaseURL: "https://api.mistral.ai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("mistral-large-latest"),
		},
		{
			ID: "fireworks", Alias: "fireworks", BaseURL: "https://api.fireworks.ai/inference/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("accounts/fireworks/models/llama-v3p3-70b-instruct"),
		},
		{
			ID: "together", Alias: "together", BaseURL: "https://api.together.xyz/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("meta-llama/Llama-3.3-70B-Instruct-Turbo"),
		},
		{
			ID: "cerebras", Alias: "cerebras", BaseURL: "https://api.cerebras.ai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("llama-3.3-70b"),
		},
		{
			ID: "xai", Alias: "xai", BaseURL: "https://api.x.ai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("grok-3"),
		},
		{
			ID: "nebius", Alias: "nebius", BaseURL: "https://api.studio.nebius.ai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("meta-llama/Llama-3.3-70B-Instruct"),
		},
		{
			ID: "nvidia", Alias: "nvidia", BaseURL: "https://integrate.api.nvidia.com/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("meta/llama-3.3-70b-instruct"),
		},
		{
			ID: "hyperbolic", Alias: "hyperbolic", BaseURL: "https://api.hyperbolic.xyz/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("meta-llama/Llama-3.3-70B-Instruct"),
		},
		{
			ID: "sambanova", Alias: "samba", BaseURL: "https://api.sambanova.ai/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("Meta-Llama-3.3-70B-Instruct"),
		},
		{
			ID: "glm", Alias: "glm", BaseURL: "https://open.bigmodel.cn/api/paas/v4/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("glm-4-plus"),
		},
		{
			ID: "minimax", Alias: "minimax", BaseURL: "https://api.minimax.io/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
			Models: testModels("MiniMax-M2"),
		},
		{
			ID: "vercel-ai-gateway", Alias: "vercel", BaseURL: "https://ai-gateway.vercel.sh/v1/chat/completions",
			Format: types.FormatOpenAI, Auth: Auth{Header: "Authorization", Scheme: "bearer"},
		},
	})
}

func testModels(ids ...string) []Model {
	models := make([]Model, len(ids))
	for i, id := range ids {
		models[i] = Model{ID: id, Name: id, Kind: "llm"}
	}
	return models
}

func TestNewRegistryUnknownProvider(t *testing.T) {
	r := newRegistry([]byte(`[{"id":"alpha","alias":"a","aliases":["aa"],"format":"openai","models":[]}]`))
	if r.Provider("aa") == nil || r.Provider("a") == nil {
		t.Fatal("lookup keys missing")
	}
	_, err := r.Resolve("gemini/some-model", nil, types.FormatOpenAI)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "gemini") {
		t.Errorf("unexpected error: %v", err)
	}

	_, err = r.Resolve("claude-x", nil, types.FormatOpenAI)
	if err == nil || !strings.Contains(err.Error(), "anthropic") {
		t.Errorf("unexpected error: %v", err)
	}
}
