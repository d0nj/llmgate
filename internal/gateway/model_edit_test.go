package gateway

import (
	"context"
	"net/http"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func TestAdminUpdateModel(t *testing.T) {
	g, st, sessionSecret := setupP0(t)

	rec := adminPost(t, g, sessionSecret, `{
		"action":"update-model",
		"provider":"openai",
		"model":"gpt-4o",
		"name":"GPT-4o tuned",
		"upstreamId":"gpt-4o-2024-08-06",
		"targetFormat":"openai-responses",
		"capabilities":["tools","vision","reasoning"],
		"inputPrice":1.25,
		"outputPrice":5,
		"cachedInputPrice":0.5,
		"contextWindow":64000,
		"maxOutputTokens":4096,
		"intelligenceIndex":88.4,
		"manualOverride":true
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	definition, err := st.ProviderDefinition(context.Background(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil || len(definition.Models) != 1 {
		t.Fatalf("models = %#v", definition)
	}
	model := definition.Models[0]
	if model.Name != "GPT-4o tuned" || model.UpstreamID != "gpt-4o-2024-08-06" {
		t.Errorf("model = %#v", model)
	}
	if model.TargetFormat != types.FormatOpenAIResponses {
		t.Errorf("targetFormat = %q", model.TargetFormat)
	}
	if model.Kind != "llm" {
		t.Errorf("kind should be preserved, got %q", model.Kind)
	}
	if model.InputPrice != 1.25 || model.OutputPrice != 5 || model.CachedInputPrice != 0.5 {
		t.Errorf("prices = %#v", model)
	}
	if model.ContextWindow != 64000 || model.MaxOutputTokens != 4096 {
		t.Errorf("limits = %d / %d", model.ContextWindow, model.MaxOutputTokens)
	}
	if model.IntelligenceIndex != 88.4 {
		t.Errorf("intelligenceIndex = %v", model.IntelligenceIndex)
	}
	if model.Speed != 100 {
		t.Errorf("speed should be preserved, got %v", model.Speed)
	}
	if !model.ManualOverride {
		t.Error("manualOverride = false")
	}
	if len(model.Capabilities) != 3 {
		t.Errorf("capabilities = %#v", model.Capabilities)
	}
}

func TestAdminUpdateUnknownModel(t *testing.T) {
	g, _, sessionSecret := setupP0(t)
	rec := adminPost(t, g, sessionSecret, `{"action":"update-model","provider":"openai","model":"missing","inputPrice":1}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestAdminSetModelReplacesAndAppends(t *testing.T) {
	g, st, sessionSecret := setupP0(t)

	rec := adminPost(t, g, sessionSecret, `{
		"action":"set-model",
		"provider":"openai",
		"model":{"id":"gpt-4o","name":"Replaced","inputPrice":3}
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace status = %d, body = %s", rec.Code, rec.Body.String())
	}
	definition, err := st.ProviderDefinition(context.Background(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	if definition == nil || len(definition.Models) != 1 {
		t.Fatalf("models = %#v", definition)
	}
	if definition.Models[0].Name != "Replaced" || definition.Models[0].Kind != "llm" {
		t.Errorf("replaced model = %#v", definition.Models[0])
	}

	rec = adminPost(t, g, sessionSecret, `{
		"action":"set-model",
		"provider":"openai",
		"model":{"id":"gpt-4.1","name":"GPT-4.1"}
	}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("append status = %d, body = %s", rec.Code, rec.Body.String())
	}
	definition, err = st.ProviderDefinition(context.Background(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	if len(definition.Models) != 2 {
		t.Fatalf("models = %#v", definition.Models)
	}
	var appended *provider.Model
	for i := range definition.Models {
		if definition.Models[i].ID == "gpt-4.1" {
			appended = &definition.Models[i]
		}
	}
	if appended == nil || appended.Kind != "llm" {
		t.Errorf("appended model = %#v", appended)
	}

	rec = adminPost(t, g, sessionSecret, `{"action":"set-model","provider":"missing","model":{"id":"m"}}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown provider status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
