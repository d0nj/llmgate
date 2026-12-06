package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

type fakeSource struct {
	definition    *provider.Provider
	definitionErr error
	key           string
	keyErr        error
	saveErr       error
	saved         []provider.Provider
}

func (f *fakeSource) ProviderDefinition(context.Context, string) (*provider.Provider, error) {
	return f.definition, f.definitionErr
}

func (f *fakeSource) SaveProvider(_ context.Context, definition provider.Provider) error {
	f.saved = append(f.saved, definition)
	f.definition = &definition
	return f.saveErr
}

func (f *fakeSource) FirstProviderKey(context.Context, string) (string, error) {
	return f.key, f.keyErr
}

type fakePricer struct {
	entries    map[string]PriceEntry
	err        error
	providerID string
	ids        []string
}

func (f *fakePricer) Lookup(_ context.Context, providerID string, modelIDs []string) (map[string]PriceEntry, error) {
	f.providerID = providerID
	f.ids = append([]string(nil), modelIDs...)
	if f.err != nil {
		return nil, f.err
	}
	return f.entries, nil
}

type fakeBenchmarks struct {
	entries  map[string]BenchmarkEntry
	err      error
	disabled bool
	ids      []string
}

func (f *fakeBenchmarks) Enabled() bool {
	return !f.disabled
}

func (f *fakeBenchmarks) Lookup(_ context.Context, modelIDs []string) (map[string]BenchmarkEntry, error) {
	f.ids = append([]string(nil), modelIDs...)
	if f.err != nil {
		return nil, f.err
	}
	return f.entries, nil
}

func modelServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

func syncProvider(t *testing.T, server *httptest.Server) provider.Provider {
	t.Helper()
	return provider.Provider{
		ID:      "p",
		BaseURL: server.URL + "/v1/chat/completions",
		Format:  types.FormatOpenAI,
		Auth:    provider.Auth{Header: "Authorization", Scheme: "bearer"},
	}
}

func findModel(models []provider.Model, id string) (provider.Model, bool) {
	for _, model := range models {
		if model.ID == id {
			return model, true
		}
	}
	return provider.Model{}, false
}

func floatPtr(value float64) *float64 { return &value }

func TestSyncMergesEnrichesAndPreservesLockedModels(t *testing.T) {
	server := modelServer(t, `{"data":[
		{"id":"keep","display_name":"New Keep"},
		{"id":"new","display_name":"Brand New"},
		{"id":"locked","display_name":"Upstream Locked"},
		{"id":"bare"}
	]}`)

	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{
				{
					ID: "keep", Name: "Old Keep", UpstreamID: "keep-upstream", Kind: "llm",
					Capabilities: []string{"vision"}, ContextWindow: 100, MaxOutputTokens: 10,
					InputPrice: 9, OutputPrice: 9, CachedInputPrice: 9,
					IntelligenceIndex: 50, Speed: 5,
				},
				{
					ID: "locked", Name: "Operator Locked", Kind: "llm", ContextWindow: 111,
					Capabilities: []string{"tools"}, InputPrice: 3, IntelligenceIndex: 77, Speed: 9,
					ManualOverride: true,
				},
				{
					ID: "locked-absent", Name: "Operator Only", Kind: "custom",
					InputPrice: 4, ManualOverride: true,
				},
				{ID: "gone", Name: "Gone", Kind: "llm"},
			},
		},
	}
	pricer := &fakePricer{entries: map[string]PriceEntry{
		"keep": {
			Name: "Priced Keep", HasCost: true, Input: 1, Output: 2, Cached: 0.5, Context: 128000,
			MaxOutput: 4096, ToolCall: true, Vision: true,
		},
		"new": {
			Name: "Priced New", HasCost: true, Input: 10, Output: 20, Cached: 5, Context: 64000,
			MaxOutput: 2048, Reasoning: true,
		},
		"bare": {Name: "Priced Bare", HasCost: true, Input: 0.1, Output: 0.2, ToolCall: true},
		"locked": {
			Name: "Priced Locked", HasCost: true, Input: 99, Output: 99, Context: 999, ToolCall: true,
		},
		"locked-absent": {Name: "Priced Absent", HasCost: true, Input: 99, Context: 999},
	}}
	benchmarks := &fakeBenchmarks{entries: map[string]BenchmarkEntry{
		"keep":          {IntelligenceIndex: floatPtr(88), OutputSpeed: floatPtr(120)},
		"new":           {IntelligenceIndex: floatPtr(55), OutputSpeed: floatPtr(80)},
		"bare":          {IntelligenceIndex: floatPtr(11)},
		"locked":        {IntelligenceIndex: floatPtr(99), OutputSpeed: floatPtr(999)},
		"locked-absent": {IntelligenceIndex: floatPtr(99)},
	}}
	catalog := New(source, pricer, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Fetched != 4 || result.Total != 5 || result.Removed != 1 {
		t.Errorf("result counts = %+v", result)
	}
	if result.Priced != 3 || result.Scored != 3 {
		t.Errorf("enrichment counts = %+v", result)
	}
	if result.PricingError != "" || result.BenchmarkError != "" {
		t.Errorf("unexpected errors = %+v", result)
	}
	if pricer.providerID != "p" {
		t.Errorf("pricer provider = %q", pricer.providerID)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}

	models := source.saved[0].Models
	if len(models) != 5 {
		t.Fatalf("models = %#v", models)
	}
	if _, ok := findModel(models, "gone"); ok {
		t.Error("unlocked model missing upstream survived")
	}

	keep, ok := findModel(models, "keep")
	if !ok {
		t.Fatal("keep missing")
	}
	if keep.Name != "New Keep" {
		t.Errorf("unlocked name = %q, want fetched name", keep.Name)
	}
	if keep.UpstreamID != "keep-upstream" {
		t.Errorf("metadata lost: %#v", keep)
	}
	if keep.InputPrice != 1 || keep.OutputPrice != 2 || keep.CachedInputPrice != 0.5 {
		t.Errorf("prices = %#v", keep)
	}
	if keep.ContextWindow != 128000 || keep.MaxOutputTokens != 4096 {
		t.Errorf("limits = %#v", keep)
	}
	if len(keep.Capabilities) != 2 || keep.Capabilities[0] != "vision" || keep.Capabilities[1] != "tools" {
		t.Errorf("capabilities = %#v", keep.Capabilities)
	}
	if keep.IntelligenceIndex != 88 || keep.Speed != 120 {
		t.Errorf("benchmarks = %#v", keep)
	}

	created, ok := findModel(models, "new")
	if !ok {
		t.Fatal("new missing")
	}
	if created.Name != "Brand New" || created.Kind != "llm" {
		t.Errorf("new model = %#v", created)
	}
	if created.InputPrice != 10 || created.ContextWindow != 64000 {
		t.Errorf("new model enrichment = %#v", created)
	}
	if len(created.Capabilities) != 1 || created.Capabilities[0] != "reasoning" {
		t.Errorf("new capabilities = %#v", created.Capabilities)
	}

	bare, ok := findModel(models, "bare")
	if !ok {
		t.Fatal("bare missing")
	}
	if bare.Name != "Priced Bare" {
		t.Errorf("priced name = %q", bare.Name)
	}

	locked, ok := findModel(models, "locked")
	if !ok {
		t.Fatal("locked missing")
	}
	if locked.Name != "Operator Locked" {
		t.Errorf("locked name = %q", locked.Name)
	}
	if locked.InputPrice != 3 || locked.ContextWindow != 111 {
		t.Errorf("locked was enriched: %#v", locked)
	}
	if locked.IntelligenceIndex != 77 || locked.Speed != 9 {
		t.Errorf("locked benchmarks changed: %#v", locked)
	}
	if len(locked.Capabilities) != 1 || locked.Capabilities[0] != "tools" {
		t.Errorf("locked capabilities = %#v", locked.Capabilities)
	}

	absent, ok := findModel(models, "locked-absent")
	if !ok {
		t.Fatal("locked model missing upstream was dropped")
	}
	if absent.Name != "Operator Only" || absent.Kind != "custom" || absent.InputPrice != 4 {
		t.Errorf("locked absent changed: %#v", absent)
	}
}

func TestSyncMatchesVariantUpstreamIDs(t *testing.T) {
	server := modelServer(t, `{"data":[
		{"id":"gpt-4-1","display_name":"GPT 4.1 Upstream"},
		{"id":"claude-haiku-4-5","display_name":"Upstream Haiku"},
		{"id":"models/gemini-2-5-pro","display_name":"Gemini 2.5 Pro"}
	]}`)

	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{
				{ID: "gpt-4.1", Name: "Old GPT", Kind: "llm", ContextWindow: 100, InputPrice: 2},
				{
					ID: "claude-haiku-4.5", Name: "Operator Haiku", Kind: "llm",
					ContextWindow: 200, InputPrice: 3, ManualOverride: true,
				},
				{ID: "gemini-2.5-pro", Name: "Old Gemini", Kind: "llm", UpstreamID: "pinned-upstream"},
			},
		},
	}
	catalog := New(source, nil, nil)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Fetched != 3 || result.Total != 3 || result.Removed != 0 {
		t.Errorf("result counts = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	models := source.saved[0].Models
	if len(models) != 3 {
		t.Fatalf("models = %#v", models)
	}

	gpt, ok := findModel(models, "gpt-4.1")
	if !ok {
		t.Fatal("persisted gpt-4.1 was replaced by the upstream spelling")
	}
	if gpt.Name != "GPT 4.1 Upstream" || gpt.UpstreamID != "gpt-4-1" {
		t.Errorf("unlocked variant = %#v", gpt)
	}
	if gpt.ContextWindow != 100 || gpt.InputPrice != 2 {
		t.Errorf("unlocked variant lost persisted fields: %#v", gpt)
	}

	haiku, ok := findModel(models, "claude-haiku-4.5")
	if !ok {
		t.Fatal("locked model did not match its variant")
	}
	if haiku.Name != "Operator Haiku" || haiku.UpstreamID != "" {
		t.Errorf("locked variant changed: %#v", haiku)
	}
	if haiku.ContextWindow != 200 || haiku.InputPrice != 3 || !haiku.ManualOverride {
		t.Errorf("locked variant lost fields: %#v", haiku)
	}

	gemini, ok := findModel(models, "gemini-2.5-pro")
	if !ok {
		t.Fatal("prefixed upstream ID removed the persisted model")
	}
	if gemini.UpstreamID != "pinned-upstream" || gemini.Name != "Gemini 2.5 Pro" {
		t.Errorf("prefixed variant = %#v", gemini)
	}
}

func TestEditAndReplaceMatchVariants(t *testing.T) {
	source := &fakeSource{
		definition: &provider.Provider{
			ID: "p",
			Models: []provider.Model{
				{ID: "gpt-4.1", Name: "Dotted", Kind: "llm"},
				{ID: "gpt-4-1", Name: "Dashed", Kind: "llm"},
				{ID: "other", Name: "Other", Kind: "llm"},
			},
		},
	}
	catalog := New(source, nil, nil)

	model, err := catalog.Edit(context.Background(), "p", "gpt-4-1", Patch{Name: stringPtr("Exact Edit")})
	if err != nil {
		t.Fatal(err)
	}
	if model.ID != "gpt-4-1" || model.Name != "Exact Edit" {
		t.Errorf("exact edit = %#v", model)
	}
	dotted, _ := findModel(source.saved[0].Models, "gpt-4.1")
	if dotted.Name != "Dotted" {
		t.Errorf("variant edit hit the wrong model: %#v", dotted)
	}

	source.definition.Models = []provider.Model{{ID: "gpt-4.1", Name: "Dotted", Kind: "llm"}}
	model, err = catalog.Edit(context.Background(), "p", "gpt-4-1", Patch{Name: stringPtr("Variant Edit")})
	if err != nil {
		t.Fatal(err)
	}
	if model.ID != "gpt-4.1" || model.Name != "Variant Edit" {
		t.Errorf("variant edit = %#v", model)
	}

	err = catalog.Replace(context.Background(), "p", provider.Model{ID: "gpt-4-1", Name: "Replacement"})
	if err != nil {
		t.Fatal(err)
	}
	last := source.saved[len(source.saved)-1].Models
	if len(last) != 1 {
		t.Fatalf("models after variant replace = %#v", last)
	}
	if last[0].ID != "gpt-4-1" || last[0].Name != "Replacement" || last[0].Kind != "llm" {
		t.Errorf("replacement = %#v", last[0])
	}
	if _, ok := findModel(last, "gpt-4.1"); ok {
		t.Error("variant replace left the old entry behind")
	}
}

func TestSyncPricingWithoutCostKeepsPrices(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"m"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{{
				ID: "m", Name: "m", Kind: "llm",
				InputPrice: 7, OutputPrice: 8, CachedInputPrice: 9,
				ContextWindow: 10, MaxOutputTokens: 20,
				Capabilities: []string{"vision"}, IntelligenceIndex: 5,
			}},
		},
	}
	pricer := &fakePricer{entries: map[string]PriceEntry{
		"m": {
			Name: "Catalog M", HasCost: false, Input: 1, Output: 2, Cached: 3,
			Context: 64000, MaxOutput: 4096, ToolCall: true, Reasoning: true,
		},
	}}
	benchmarks := &fakeBenchmarks{entries: map[string]BenchmarkEntry{
		"m": {IntelligenceIndex: floatPtr(42)},
	}}
	catalog := New(source, pricer, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Priced != 0 || result.PricingError != "" {
		t.Errorf("pricing result = %+v", result)
	}
	if result.Scored != 1 {
		t.Errorf("benchmark result = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	model, _ := findModel(source.saved[0].Models, "m")
	if model.InputPrice != 7 || model.OutputPrice != 8 || model.CachedInputPrice != 9 {
		t.Errorf("prices changed without cost data: %#v", model)
	}
	if model.ContextWindow != 64000 || model.MaxOutputTokens != 4096 {
		t.Errorf("limits not applied: %#v", model)
	}
	if len(model.Capabilities) != 3 || model.Capabilities[0] != "vision" ||
		model.Capabilities[1] != "tools" || model.Capabilities[2] != "reasoning" {
		t.Errorf("capabilities = %#v", model.Capabilities)
	}
	if model.Name != "Catalog M" {
		t.Errorf("name = %q", model.Name)
	}
	if model.IntelligenceIndex != 42 {
		t.Errorf("benchmark not applied: %#v", model)
	}
}

func TestSyncPricingErrorStillSaves(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"m"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{{ID: "m", Name: "M", Kind: "llm", InputPrice: 7}},
		},
	}
	pricer := &fakePricer{err: errors.New("pricing down")}
	benchmarks := &fakeBenchmarks{entries: map[string]BenchmarkEntry{
		"m": {IntelligenceIndex: floatPtr(42)},
	}}
	catalog := New(source, pricer, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.PricingError != "pricing down" || result.Priced != 0 {
		t.Errorf("pricing result = %+v", result)
	}
	if result.Scored != 1 || result.BenchmarkError != "" {
		t.Errorf("benchmark result = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	model, _ := findModel(source.saved[0].Models, "m")
	if model.InputPrice != 7 {
		t.Errorf("price changed after pricing failure: %#v", model)
	}
	if model.IntelligenceIndex != 42 {
		t.Errorf("benchmark not applied: %#v", model)
	}
}

func TestSyncBenchmarkErrorStillSaves(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"m"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{{ID: "m", Name: "M", Kind: "llm", IntelligenceIndex: 3}},
		},
	}
	pricer := &fakePricer{entries: map[string]PriceEntry{"m": {HasCost: true, Input: 2, Output: 4}}}
	benchmarks := &fakeBenchmarks{err: errors.New("benchmarks down")}
	catalog := New(source, pricer, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.BenchmarkError != "benchmarks down" || result.Scored != 0 {
		t.Errorf("benchmark result = %+v", result)
	}
	if result.Priced != 1 || result.PricingError != "" {
		t.Errorf("pricing result = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	model, _ := findModel(source.saved[0].Models, "m")
	if model.IntelligenceIndex != 3 {
		t.Errorf("benchmark changed after failure: %#v", model)
	}
	if model.InputPrice != 2 || model.OutputPrice != 4 {
		t.Errorf("pricing not applied: %#v", model)
	}
}

func TestSyncPreservesStaleBenchmarks(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"scored"},{"id":"stale"},{"id":"locked"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{
				{ID: "scored", Name: "Scored", Kind: "llm", IntelligenceIndex: 70, Speed: 40},
				{ID: "stale", Name: "Stale", Kind: "llm", IntelligenceIndex: 70, Speed: 40},
				{ID: "locked", Name: "Locked", Kind: "llm", IntelligenceIndex: 70, Speed: 40, ManualOverride: true},
			},
		},
	}
	benchmarks := &fakeBenchmarks{entries: map[string]BenchmarkEntry{
		"scored": {IntelligenceIndex: floatPtr(62)},
		"stale":  {OutputSpeed: floatPtr(158)},
	}}
	catalog := New(source, nil, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Scored != 2 || result.BenchmarkError != "" {
		t.Errorf("benchmark result = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	models := source.saved[0].Models

	scored, _ := findModel(models, "scored")
	if scored.IntelligenceIndex != 62 || scored.Speed != 40 {
		t.Errorf("scored model = %#v", scored)
	}

	stale, _ := findModel(models, "stale")
	if stale.IntelligenceIndex != 70 || stale.Speed != 158 {
		t.Errorf("stale model = %#v", stale)
	}

	locked, _ := findModel(models, "locked")
	if locked.IntelligenceIndex != 70 || locked.Speed != 40 {
		t.Errorf("locked model = %#v", locked)
	}
}

func TestSyncIgnoresInvalidPricesAndScores(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"invalid"},{"id":"partial"},{"id":"zero"},{"id":"absent"},{"id":"partial-absent"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{
				{
					ID: "invalid", Name: "Invalid", Kind: "llm",
					InputPrice: 5, OutputPrice: 6, CachedInputPrice: 7,
					IntelligenceIndex: 50, Speed: 60,
				},
				{
					ID: "partial", Name: "Partial", Kind: "llm",
					InputPrice: 8, OutputPrice: 9, CachedInputPrice: 10,
					IntelligenceIndex: 20, Speed: 30,
				},
				{
					ID: "zero", Name: "Zero", Kind: "llm",
					InputPrice: 4, OutputPrice: 5, CachedInputPrice: 6,
					IntelligenceIndex: 12, Speed: 34,
				},
				{
					ID: "absent", Name: "Absent", Kind: "llm",
					InputPrice: 1, OutputPrice: 2, CachedInputPrice: 3,
					IntelligenceIndex: 14, Speed: 56,
				},
				{
					ID: "partial-absent", Name: "Partial Absent", Kind: "llm",
					InputPrice: 9, OutputPrice: 7, CachedInputPrice: 5,
				},
			},
		},
	}
	pricer := &fakePricer{entries: map[string]PriceEntry{
		"invalid":        {HasCost: true, Input: -1, Output: 1e9, Cached: math.NaN()},
		"partial":        {HasCost: true, Input: math.Inf(1), Output: 2, Cached: -0.5},
		"zero":           {HasCost: true, Input: 0, InputSet: true, Output: 0, OutputSet: true, Cached: 0, CachedSet: true},
		"partial-absent": {HasCost: true, Input: 3, InputSet: true},
	}}
	benchmarks := &fakeBenchmarks{entries: map[string]BenchmarkEntry{
		"invalid": {IntelligenceIndex: floatPtr(-5), OutputSpeed: floatPtr(1001)},
		"partial": {IntelligenceIndex: floatPtr(77), OutputSpeed: floatPtr(math.Inf(-1))},
		"zero":    {IntelligenceIndex: floatPtr(0), OutputSpeed: floatPtr(0)},
	}}
	catalog := New(source, pricer, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Priced != 3 || result.Scored != 2 {
		t.Errorf("enrichment counts = %+v", result)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	models := source.saved[0].Models

	invalid, _ := findModel(models, "invalid")
	if invalid.InputPrice != 5 || invalid.OutputPrice != 6 || invalid.CachedInputPrice != 7 {
		t.Errorf("invalid prices assigned: %#v", invalid)
	}
	if invalid.IntelligenceIndex != 50 || invalid.Speed != 60 {
		t.Errorf("invalid scores assigned: %#v", invalid)
	}

	partial, _ := findModel(models, "partial")
	if partial.InputPrice != 8 || partial.OutputPrice != 2 || partial.CachedInputPrice != 10 {
		t.Errorf("partial prices = %#v", partial)
	}
	if partial.IntelligenceIndex != 77 || partial.Speed != 30 {
		t.Errorf("partial scores = %#v", partial)
	}

	zero, _ := findModel(models, "zero")
	if zero.InputPrice != 0 || zero.OutputPrice != 0 || zero.CachedInputPrice != 0 {
		t.Errorf("explicit zero prices = %#v", zero)
	}
	if zero.IntelligenceIndex != 0 || zero.Speed != 0 {
		t.Errorf("explicit zero scores = %#v", zero)
	}

	absent, _ := findModel(models, "absent")
	if absent.InputPrice != 1 || absent.OutputPrice != 2 || absent.CachedInputPrice != 3 {
		t.Errorf("absent prices = %#v", absent)
	}
	if absent.IntelligenceIndex != 14 || absent.Speed != 56 {
		t.Errorf("absent scores = %#v", absent)
	}

	partialAbsent, _ := findModel(models, "partial-absent")
	if partialAbsent.InputPrice != 3 || partialAbsent.OutputPrice != 7 || partialAbsent.CachedInputPrice != 5 {
		t.Errorf("partial absent prices = %#v", partialAbsent)
	}
}

func TestSyncKeepsBenchmarksWhenDisabled(t *testing.T) {
	server := modelServer(t, `{"data":[{"id":"m"}]}`)
	source := &fakeSource{
		key: "sk-test",
		definition: &provider.Provider{
			ID: "p", BaseURL: server.URL + "/v1/chat/completions", Format: types.FormatOpenAI,
			Models: []provider.Model{{ID: "m", Name: "M", Kind: "llm", IntelligenceIndex: 62, Speed: 40}},
		},
	}
	benchmarks := &fakeBenchmarks{disabled: true, entries: map[string]BenchmarkEntry{}}
	catalog := New(source, nil, benchmarks)

	result, err := catalog.Sync(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if result.Scored != 0 || result.BenchmarkError != "" {
		t.Errorf("benchmark result = %+v", result)
	}
	if len(benchmarks.ids) != 0 {
		t.Errorf("disabled benchmarks were queried: %v", benchmarks.ids)
	}
	model, _ := findModel(source.saved[0].Models, "m")
	if model.IntelligenceIndex != 62 || model.Speed != 40 {
		t.Errorf("benchmarks changed while disabled: %#v", model)
	}
}

func TestSyncErrors(t *testing.T) {
	t.Run("provider not found", func(t *testing.T) {
		source := &fakeSource{definitionErr: nil, definition: nil}
		_, err := New(source, nil, nil).Sync(context.Background(), "missing")
		if !errors.Is(err, ErrProviderNotFound) {
			t.Errorf("err = %v", err)
		}
		if len(source.saved) != 0 {
			t.Errorf("saved = %d", len(source.saved))
		}
	})

	t.Run("load error", func(t *testing.T) {
		source := &fakeSource{definitionErr: errors.New("db down")}
		_, err := New(source, nil, nil).Sync(context.Background(), "p")
		if err == nil || errors.Is(err, ErrProviderNotFound) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("provider key", func(t *testing.T) {
		source := &fakeSource{
			definition: &provider.Provider{ID: "p", BaseURL: "http://example.test"},
			keyErr:     errors.New("no key"),
		}
		_, err := New(source, nil, nil).Sync(context.Background(), "p")
		if !errors.Is(err, ErrProviderKey) {
			t.Errorf("err = %v", err)
		}
		if len(source.saved) != 0 {
			t.Errorf("saved = %d", len(source.saved))
		}
	})

	t.Run("fetch", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		}))
		defer server.Close()
		source := &fakeSource{
			key:        "sk-test",
			definition: &provider.Provider{ID: "p", BaseURL: server.URL + "/v1/chat/completions"},
		}
		_, err := New(source, nil, nil).Sync(context.Background(), "p")
		if !errors.Is(err, ErrFetch) {
			t.Errorf("err = %v", err)
		}
		if len(source.saved) != 0 {
			t.Errorf("saved = %d", len(source.saved))
		}
	})

	t.Run("save", func(t *testing.T) {
		server := modelServer(t, `{"data":[{"id":"m"}]}`)
		source := &fakeSource{
			key:        "sk-test",
			definition: &provider.Provider{ID: "p", BaseURL: server.URL + "/v1/chat/completions"},
			saveErr:    errors.New("write failed"),
		}
		_, err := New(source, nil, nil).Sync(context.Background(), "p")
		if err == nil || err.Error() != "write failed" {
			t.Errorf("err = %v", err)
		}
		if len(source.saved) != 1 {
			t.Errorf("save attempts = %d", len(source.saved))
		}
	})
}

func TestEditAppliesPatchAndPreservesUnsetFields(t *testing.T) {
	format := types.FormatClaude
	source := &fakeSource{
		definition: &provider.Provider{
			ID: "p",
			Models: []provider.Model{{
				ID: "alpha", Name: "Alpha", UpstreamID: "upstream-alpha", Kind: "llm",
				TargetFormat: types.FormatOpenAI, Capabilities: []string{"tools"},
				InputPrice: 1, OutputPrice: 2, CachedInputPrice: 0.5,
				ContextWindow: 1000, MaxOutputTokens: 100,
				IntelligenceIndex: 50, Speed: 10,
			}},
		},
	}
	catalog := New(source, nil, nil)

	model, err := catalog.Edit(context.Background(), "p", "alpha", Patch{
		Name:           stringPtr("  Alpha Pro  "),
		Capabilities:   &[]string{" tools ", " vision ", ""},
		InputPrice:     floatPtr(3),
		ManualOverride: boolPtr(true),
		TargetFormat:   &format,
	})
	if err != nil {
		t.Fatal(err)
	}
	if model.Name != "Alpha Pro" {
		t.Errorf("name = %q", model.Name)
	}
	if model.TargetFormat != types.FormatClaude {
		t.Errorf("targetFormat = %q", model.TargetFormat)
	}
	if len(model.Capabilities) != 2 || model.Capabilities[0] != "tools" || model.Capabilities[1] != "vision" {
		t.Errorf("capabilities = %#v", model.Capabilities)
	}
	if model.InputPrice != 3 {
		t.Errorf("input price = %v", model.InputPrice)
	}
	if model.OutputPrice != 2 || model.CachedInputPrice != 0.5 {
		t.Errorf("unset prices changed: %#v", model)
	}
	if model.UpstreamID != "upstream-alpha" || model.ContextWindow != 1000 || model.MaxOutputTokens != 100 {
		t.Errorf("unset fields changed: %#v", model)
	}
	if model.IntelligenceIndex != 50 || model.Speed != 10 {
		t.Errorf("benchmarks changed: %#v", model)
	}
	if !model.ManualOverride {
		t.Error("manual override not set")
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	saved, _ := findModel(source.saved[0].Models, "alpha")
	if saved.Name != "Alpha Pro" || saved.InputPrice != 3 || !saved.ManualOverride {
		t.Errorf("saved model = %#v", saved)
	}
}

func TestEditNotFound(t *testing.T) {
	source := &fakeSource{}
	catalog := New(source, nil, nil)

	if _, err := catalog.Edit(context.Background(), "missing", "alpha", Patch{}); !errors.Is(err, ErrProviderNotFound) {
		t.Errorf("provider err = %v", err)
	}

	source.definition = &provider.Provider{ID: "p"}
	if _, err := catalog.Edit(context.Background(), "p", "missing", Patch{}); !errors.Is(err, ErrModelNotFound) {
		t.Errorf("model err = %v", err)
	}
	if len(source.saved) != 0 {
		t.Errorf("saved = %d", len(source.saved))
	}
}

func TestReplaceExactMatchAndAppend(t *testing.T) {
	source := &fakeSource{
		definition: &provider.Provider{
			ID: "p",
			Models: []provider.Model{
				{ID: "alpha", Name: "Alpha", Kind: "llm"},
				{ID: "beta", Name: "Beta", Kind: "llm"},
			},
		},
	}
	catalog := New(source, nil, nil)

	err := catalog.Replace(context.Background(), "p", provider.Model{ID: "alpha", Name: "Alpha Replacement"})
	if err != nil {
		t.Fatal(err)
	}
	if len(source.saved) != 1 {
		t.Fatalf("save count = %d", len(source.saved))
	}
	models := source.saved[0].Models
	if len(models) != 2 {
		t.Fatalf("models = %#v", models)
	}
	alpha, _ := findModel(models, "alpha")
	if alpha.Name != "Alpha Replacement" || alpha.Kind != "llm" {
		t.Errorf("replaced model = %#v", alpha)
	}

	err = catalog.Replace(context.Background(), "p", provider.Model{ID: "gamma", Name: "Gamma"})
	if err != nil {
		t.Fatal(err)
	}
	models = source.saved[1].Models
	if len(models) != 3 {
		t.Fatalf("models after append = %#v", models)
	}
	gamma, ok := findModel(models, "gamma")
	if !ok || gamma.Kind != "llm" {
		t.Errorf("appended model = %#v", gamma)
	}
	if len(source.saved) != 2 {
		t.Errorf("save count = %d", len(source.saved))
	}
}

func TestReplaceUnknownProvider(t *testing.T) {
	source := &fakeSource{}
	err := New(source, nil, nil).Replace(context.Background(), "missing", provider.Model{ID: "alpha"})
	if !errors.Is(err, ErrProviderNotFound) {
		t.Errorf("err = %v", err)
	}
	if len(source.saved) != 0 {
		t.Errorf("saved = %d", len(source.saved))
	}
}

func stringPtr(value string) *string { return &value }

func boolPtr(value bool) *bool { return &value }
