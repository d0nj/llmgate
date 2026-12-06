package gateway

import (
	"testing"

	"llmgate/internal/combo"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func routeFor(id string, model provider.Model) *provider.Route {
	return &provider.Route{
		Provider:   &provider.Provider{ID: id},
		Model:      &model,
		UpstreamID: model.ID,
		Target:     types.FormatOpenAI,
	}
}

func TestRankCheapest(t *testing.T) {
	routes := []*provider.Route{
		routeFor("a", provider.Model{ID: "unknown"}),
		routeFor("b", provider.Model{ID: "pricey", InputPrice: 5, OutputPrice: 5}),
		routeFor("c", provider.Model{ID: "cheap", InputPrice: 1, OutputPrice: 1}),
	}
	ranked := rankRoutes(routes, "cheapest", combo.Config{})
	if len(ranked) != 2 {
		t.Fatalf("ranked %d routes, want 2 (unknown price dropped)", len(ranked))
	}
	if ranked[0].Model.ID != "cheap" || ranked[1].Model.ID != "pricey" {
		t.Errorf("order = %s, %s", ranked[0].Model.ID, ranked[1].Model.ID)
	}
}

func TestRankQualityAndSpeed(t *testing.T) {
	routes := []*provider.Route{
		routeFor("a", provider.Model{ID: "low", IntelligenceIndex: 20, Speed: 90}),
		routeFor("b", provider.Model{ID: "high", IntelligenceIndex: 80, Speed: 10}),
	}
	quality := rankRoutes(routes, "quality", combo.Config{})
	if quality[0].Model.ID != "high" {
		t.Errorf("quality order = %s", quality[0].Model.ID)
	}
	speed := rankRoutes(routes, "fastest", combo.Config{})
	if speed[0].Model.ID != "low" {
		t.Errorf("speed order = %s", speed[0].Model.ID)
	}
}

func TestRankCustomFilterAndSort(t *testing.T) {
	models := []*provider.Route{
		routeFor("a", provider.Model{ID: "a", IntelligenceIndex: 60, InputPrice: 4, OutputPrice: 4, ContextWindow: 128000, Capabilities: []string{"tools"}}),
		routeFor("b", provider.Model{ID: "b", IntelligenceIndex: 30, InputPrice: 1, OutputPrice: 1, ContextWindow: 128000, Capabilities: []string{"tools"}}),
		routeFor("c", provider.Model{ID: "c", IntelligenceIndex: 70, InputPrice: 2, OutputPrice: 2, ContextWindow: 32000, Capabilities: []string{"tools"}}),
		routeFor("d", provider.Model{ID: "d", IntelligenceIndex: 90, InputPrice: 8, OutputPrice: 8, ContextWindow: 200000}),
	}
	config := combo.Config{
		MinQuality:       40,
		MaxBlendedPrice:  20,
		MinContextWindow: 64000,
		Capabilities:     []string{"tools"},
		SortBy:           "price",
	}
	ranked := rankRoutes(models, "custom", config)
	if len(ranked) != 1 || ranked[0].Model.ID != "a" {
		t.Fatalf("custom ranked = %v", modelIDs(ranked))
	}

	config = combo.Config{MinQuality: 40, SortBy: "quality"}
	ranked = rankRoutes(models, "custom", config)
	if len(ranked) != 3 || ranked[0].Model.ID != "d" {
		t.Errorf("custom quality = %v", modelIDs(ranked))
	}
}

func TestRankCustomSortPriceDescending(t *testing.T) {
	routes := []*provider.Route{
		routeFor("a", provider.Model{ID: "a", InputPrice: 1, OutputPrice: 1, IntelligenceIndex: 50}),
		routeFor("b", provider.Model{ID: "b", InputPrice: 3, OutputPrice: 3, IntelligenceIndex: 50}),
	}
	ranked := rankRoutes(routes, "custom", combo.Config{SortBy: "price", SortDesc: true})
	if ranked[0].Model.ID != "b" {
		t.Errorf("descending order = %v", modelIDs(ranked))
	}
}

func TestNormalizeStrategy(t *testing.T) {
	cases := map[string]string{
		"":            "ordered",
		"fallback":    "ordered",
		"ordered":     "ordered",
		"cheapest":    "cheapest",
		"round-robin": "round-robin",
	}
	for input, want := range cases {
		if got := normalizeStrategy(input); got != want {
			t.Errorf("normalizeStrategy(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestModelAllowlist(t *testing.T) {
	route := routeFor("openai", provider.Model{ID: "gpt-4o"})
	patterns := []string{"openai/gpt-4o"}
	if !keyAllowsModel(patterns, "anything", route) {
		t.Error("provider/model should match")
	}
	if !keyAllowsModel([]string{"openai/*"}, "anything", route) {
		t.Error("provider wildcard should match")
	}
	if !keyAllowsModel([]string{"*"}, "anything", route) {
		t.Error("global wildcard should match")
	}
	if keyAllowsModel([]string{"groq/*"}, "openai/gpt-4o", route) {
		t.Error("other provider should not match")
	}
	if !patternMatch("combo-name", "combo-name") {
		t.Error("exact pattern should match")
	}
}

func modelIDs(routes []*provider.Route) []string {
	ids := make([]string, len(routes))
	for i, route := range routes {
		ids[i] = route.Model.ID
	}
	return ids
}
