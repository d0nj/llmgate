package catalog

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"llmgate/internal/modelid"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

var (
	ErrProviderNotFound = errors.New("provider not found")
	ErrModelNotFound    = errors.New("model not found")
	ErrProviderKey      = errors.New("provider key unavailable")
	ErrFetch            = errors.New("fetch models")
)

type Source interface {
	ProviderDefinition(ctx context.Context, id string) (*provider.Provider, error)
	SaveProvider(ctx context.Context, definition provider.Provider) error
	FirstProviderKey(ctx context.Context, id string) (string, error)
}

type PriceEntry struct {
	Name      string
	HasCost   bool
	Input     float64
	InputSet  bool
	Output    float64
	OutputSet bool
	Cached    float64
	CachedSet bool
	Context   int
	MaxOutput int
	ToolCall  bool
	Reasoning bool
	Vision    bool
}

func (e PriceEntry) input() (float64, bool) {
	if e.InputSet || e.Input != 0 {
		return e.Input, true
	}
	return 0, false
}

func (e PriceEntry) output() (float64, bool) {
	if e.OutputSet || e.Output != 0 {
		return e.Output, true
	}
	return 0, false
}

func (e PriceEntry) cached() (float64, bool) {
	if e.CachedSet || e.Cached != 0 {
		return e.Cached, true
	}
	return 0, false
}

type BenchmarkEntry struct {
	IntelligenceIndex *float64
	OutputSpeed       *float64
}

type Pricer interface {
	Lookup(ctx context.Context, providerID string, modelIDs []string) (map[string]PriceEntry, error)
}

type Benchmarks interface {
	Enabled() bool
	Lookup(ctx context.Context, modelIDs []string) (map[string]BenchmarkEntry, error)
}

type Catalog struct {
	source     Source
	pricer     Pricer
	benchmarks Benchmarks
}

type Result struct {
	Fetched        int
	Total          int
	Removed        int
	Priced         int
	Scored         int
	PricingError   string
	BenchmarkError string
}

type Patch struct {
	Name              *string
	UpstreamID        *string
	Kind              *string
	TargetFormat      *types.Format
	Capabilities      *[]string
	InputPrice        *float64
	OutputPrice       *float64
	CachedInputPrice  *float64
	IntelligenceIndex *float64
	Speed             *float64
	ContextWindow     *int
	MaxOutputTokens   *int
	ManualOverride    *bool
}

func New(source Source, pricer Pricer, benchmarks Benchmarks) *Catalog {
	return &Catalog{source: source, pricer: pricer, benchmarks: benchmarks}
}

func (c *Catalog) Sync(ctx context.Context, providerID string) (Result, error) {
	providerID = strings.TrimSpace(providerID)
	definition, err := c.load(ctx, providerID)
	if err != nil {
		return Result{}, err
	}
	key, err := c.source.FirstProviderKey(ctx, providerID)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrProviderKey, err)
	}
	fetched, err := provider.FetchModels(ctx, *definition, key)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrFetch, err)
	}

	merged, removed := mergeModels(definition.Models, fetched)
	result := Result{Fetched: len(fetched), Total: len(merged), Removed: removed}
	if c.pricer != nil {
		result.Priced, result.PricingError = c.applyPricing(ctx, providerID, merged)
	}
	if c.benchmarks != nil {
		result.Scored, result.BenchmarkError = c.applyBenchmarks(ctx, merged)
	}

	definition.Models = merged
	if err := c.source.SaveProvider(ctx, *definition); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (c *Catalog) Edit(ctx context.Context, providerID, modelID string, patch Patch) (provider.Model, error) {
	providerID = strings.TrimSpace(providerID)
	modelID = strings.TrimSpace(modelID)
	definition, err := c.load(ctx, providerID)
	if err != nil {
		return provider.Model{}, err
	}
	index := findModelIndex(definition.Models, modelID)
	if index < 0 {
		return provider.Model{}, fmt.Errorf("%w: %q", ErrModelNotFound, modelID)
	}

	model := definition.Models[index]
	applyPatch(&model, patch)
	definition.Models[index] = model
	if err := c.source.SaveProvider(ctx, *definition); err != nil {
		return provider.Model{}, err
	}
	return model, nil
}

func (c *Catalog) Replace(ctx context.Context, providerID string, model provider.Model) error {
	providerID = strings.TrimSpace(providerID)
	definition, err := c.load(ctx, providerID)
	if err != nil {
		return err
	}
	if model.Kind == "" {
		model.Kind = "llm"
	}
	if index := findModelIndex(definition.Models, model.ID); index >= 0 {
		definition.Models[index] = model
		return c.source.SaveProvider(ctx, *definition)
	}
	definition.Models = append(definition.Models, model)
	return c.source.SaveProvider(ctx, *definition)
}

func (c *Catalog) load(ctx context.Context, providerID string) (*provider.Provider, error) {
	definition, err := c.source.ProviderDefinition(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if definition == nil {
		return nil, fmt.Errorf("%w: %q", ErrProviderNotFound, providerID)
	}
	return definition, nil
}

func mergeModels(existing, fetched []provider.Model) ([]provider.Model, int) {
	previous := make(map[string]provider.Model, len(existing))
	for _, model := range existing {
		previous[model.ID] = model
	}

	merged := make([]provider.Model, 0, len(fetched))
	matched := make(map[string]bool, len(existing))
	for _, model := range fetched {
		if old, ok := previous[model.ID]; ok && !matched[old.ID] {
			merged = append(merged, applyFetched(old, model))
			matched[old.ID] = true
			continue
		}
		var old provider.Model
		found := false
		for _, candidate := range existing {
			if matched[candidate.ID] {
				continue
			}
			if modelid.Equal(candidate.ID, model.ID) {
				old = candidate
				found = true
				break
			}
		}
		if found {
			merged = append(merged, applyFetched(old, model))
			matched[old.ID] = true
			continue
		}
		if model.Kind == "" {
			model.Kind = "llm"
		}
		merged = append(merged, model)
		matched[model.ID] = true
	}

	removed := 0
	for _, model := range existing {
		if matched[model.ID] {
			continue
		}
		if !model.ManualOverride {
			removed++
			continue
		}
		merged = append(merged, model)
		matched[model.ID] = true
	}
	return merged, removed
}

func applyFetched(old, fetched provider.Model) provider.Model {
	if old.ManualOverride {
		return old
	}
	if fetched.Name != "" {
		old.Name = fetched.Name
	}
	if old.UpstreamID == "" && fetched.ID != old.ID {
		old.UpstreamID = fetched.ID
	}
	return old
}

func findModelIndex(models []provider.Model, modelID string) int {
	for i := range models {
		if models[i].ID == modelID {
			return i
		}
	}
	for i := range models {
		if modelid.Equal(models[i].ID, modelID) {
			return i
		}
	}
	return -1
}

func (c *Catalog) applyPricing(ctx context.Context, providerID string, models []provider.Model) (int, string) {
	ids := make([]string, 0, len(models))
	for i := range models {
		if models[i].ManualOverride {
			continue
		}
		ids = append(ids, models[i].ID)
	}
	if len(ids) == 0 {
		return 0, ""
	}
	entries, err := c.pricer.Lookup(ctx, providerID, ids)
	if err != nil {
		return 0, err.Error()
	}

	priced := 0
	for i := range models {
		if models[i].ManualOverride {
			continue
		}
		entry, ok := entries[models[i].ID]
		if !ok {
			continue
		}
		if entry.HasCost {
			applied := false
			if value, ok := entry.input(); ok && validPrice(value) {
				models[i].InputPrice = value
				applied = true
			}
			if value, ok := entry.output(); ok && validPrice(value) {
				models[i].OutputPrice = value
				applied = true
			}
			if value, ok := entry.cached(); ok && validPrice(value) {
				models[i].CachedInputPrice = value
				applied = true
			}
			if applied {
				priced++
			}
		}
		if entry.Context > 0 {
			models[i].ContextWindow = entry.Context
		}
		if entry.MaxOutput > 0 {
			models[i].MaxOutputTokens = entry.MaxOutput
		}
		models[i].Capabilities = mergeCapabilities(models[i].Capabilities, entry)
		if (models[i].Name == "" || models[i].Name == models[i].ID) && entry.Name != "" {
			models[i].Name = entry.Name
		}
	}
	return priced, ""
}

func (c *Catalog) applyBenchmarks(ctx context.Context, models []provider.Model) (int, string) {
	if !c.benchmarks.Enabled() {
		return 0, ""
	}
	ids := make([]string, 0, len(models))
	for i := range models {
		if models[i].ManualOverride {
			continue
		}
		ids = append(ids, models[i].ID)
	}
	if len(ids) == 0 {
		return 0, ""
	}
	entries, err := c.benchmarks.Lookup(ctx, ids)
	if err != nil {
		return 0, err.Error()
	}

	scored := 0
	for i := range models {
		if models[i].ManualOverride {
			continue
		}
		entry, ok := entries[models[i].ID]
		if !ok {
			continue
		}
		valid := false
		if entry.IntelligenceIndex != nil && validScore(*entry.IntelligenceIndex) {
			models[i].IntelligenceIndex = *entry.IntelligenceIndex
			valid = true
		}
		if entry.OutputSpeed != nil && validScore(*entry.OutputSpeed) {
			models[i].Speed = *entry.OutputSpeed
			valid = true
		}
		if valid {
			scored++
		}
	}
	return scored, ""
}

func validPrice(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1e6
}

func validScore(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1000
}

func mergeCapabilities(existing []string, entry PriceEntry) []string {
	merged := append([]string(nil), existing...)
	add := func(value string) {
		for _, item := range merged {
			if item == value {
				return
			}
		}
		merged = append(merged, value)
	}
	if entry.ToolCall {
		add("tools")
	}
	if entry.Reasoning {
		add("reasoning")
	}
	if entry.Vision {
		add("vision")
	}
	return merged
}

func applyPatch(model *provider.Model, patch Patch) {
	if patch.Name != nil {
		model.Name = strings.TrimSpace(*patch.Name)
	}
	if patch.UpstreamID != nil {
		model.UpstreamID = strings.TrimSpace(*patch.UpstreamID)
	}
	if patch.Kind != nil {
		model.Kind = strings.TrimSpace(*patch.Kind)
		if model.Kind == "" {
			model.Kind = "llm"
		}
	}
	if patch.TargetFormat != nil {
		model.TargetFormat = *patch.TargetFormat
	}
	if patch.Capabilities != nil {
		model.Capabilities = trimmedStrings(*patch.Capabilities)
	}
	if patch.InputPrice != nil {
		model.InputPrice = *patch.InputPrice
	}
	if patch.OutputPrice != nil {
		model.OutputPrice = *patch.OutputPrice
	}
	if patch.CachedInputPrice != nil {
		model.CachedInputPrice = *patch.CachedInputPrice
	}
	if patch.IntelligenceIndex != nil {
		model.IntelligenceIndex = *patch.IntelligenceIndex
	}
	if patch.Speed != nil {
		model.Speed = *patch.Speed
	}
	if patch.ContextWindow != nil {
		model.ContextWindow = *patch.ContextWindow
	}
	if patch.MaxOutputTokens != nil {
		model.MaxOutputTokens = *patch.MaxOutputTokens
	}
	if patch.ManualOverride != nil {
		model.ManualOverride = *patch.ManualOverride
	}
}

func trimmedStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text := strings.TrimSpace(value); text != "" {
			out = append(out, text)
		}
	}
	return out
}
