package gateway

import (
	"context"
	"os"

	"llmgate/internal/artificialanalysis"
	"llmgate/internal/catalog"
	"llmgate/internal/modelsdev"
)

type catalogPricer struct {
	client *modelsdev.Client
}

func (p catalogPricer) Lookup(ctx context.Context, providerID string, modelIDs []string) (map[string]catalog.PriceEntry, error) {
	if p.client == nil {
		return map[string]catalog.PriceEntry{}, nil
	}
	entries, err := p.client.Lookup(ctx, providerID, modelIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]catalog.PriceEntry, len(entries))
	for id, entry := range entries {
		price := catalog.PriceEntry{
			Name:      entry.Name,
			HasCost:   entry.Cost != nil,
			Context:   entry.Limit.Context,
			MaxOutput: entry.Limit.Output,
			ToolCall:  entry.ToolCall,
			Reasoning: entry.Reasoning,
			Vision:    hasVision(entry.Modalities.Input),
		}
		if entry.Cost != nil {
			if entry.Cost.Input != nil {
				price.Input = *entry.Cost.Input
				price.InputSet = true
			}
			if entry.Cost.Output != nil {
				price.Output = *entry.Cost.Output
				price.OutputSet = true
			}
			if entry.Cost.CacheRead != nil {
				price.Cached = *entry.Cost.CacheRead
				price.CachedSet = true
			}
		}
		out[id] = price
	}
	return out, nil
}

type catalogBenchmarks struct {
	client *artificialanalysis.Client
}

func (b catalogBenchmarks) Enabled() bool {
	return b.client != nil && b.client.Enabled()
}

func (b catalogBenchmarks) Lookup(ctx context.Context, modelIDs []string) (map[string]catalog.BenchmarkEntry, error) {
	if b.client == nil || !b.client.Enabled() {
		return map[string]catalog.BenchmarkEntry{}, nil
	}
	scores, err := b.client.Lookup(ctx, modelIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]catalog.BenchmarkEntry, len(scores))
	for id, score := range scores {
		out[id] = catalog.BenchmarkEntry{
			IntelligenceIndex: score.IntelligenceIndex,
			OutputSpeed:       score.OutputSpeed,
		}
	}
	return out, nil
}

func newCatalog(source catalog.Source) *catalog.Catalog {
	return catalog.New(
		source,
		catalogPricer{client: modelsdev.NewClient(os.Getenv("MODELS_DEV_URL"))},
		catalogBenchmarks{client: artificialanalysis.NewClient(
			os.Getenv("ARTIFICIAL_ANALYSIS_API_KEY"),
			os.Getenv("ARTIFICIAL_ANALYSIS_URL"),
		)},
	)
}

func hasVision(modalities []string) bool {
	for _, modality := range modalities {
		if modality == "image" {
			return true
		}
	}
	return false
}
