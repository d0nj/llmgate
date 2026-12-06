package usage

import (
	"math"
	"testing"

	"llmgate/internal/provider"
	"llmgate/internal/tokens"
)

func TestCost(t *testing.T) {
	model := provider.Model{
		InputPrice:       2,
		OutputPrice:      8,
		CachedInputPrice: 0.5,
	}
	got := Cost(tokens.Usage{Prompt: 1_000_000, Completion: 500_000, Cached: 200_000}, model)
	want := 5.7
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("Cost() = %v, want %v", got, want)
	}
}

func TestCostCachedFallsBackToInputPrice(t *testing.T) {
	model := provider.Model{InputPrice: 2, OutputPrice: 4}
	got := Cost(tokens.Usage{Prompt: 1_000_000, Cached: 500_000}, model)
	want := 2.0
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("Cost() = %v, want %v", got, want)
	}
}

func TestCostCachedAbovePrompt(t *testing.T) {
	model := provider.Model{InputPrice: 1, OutputPrice: 0, CachedInputPrice: 0.5}
	got := Cost(tokens.Usage{Prompt: 100, Cached: 500}, model)
	want := 100 * 0.5 / 1e6
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("Cost() = %v, want %v", got, want)
	}
}

func TestCostCacheWriteChargedAtInputPrice(t *testing.T) {
	model := provider.Model{InputPrice: 2, OutputPrice: 8, CachedInputPrice: 0.5}
	got := Cost(tokens.Usage{Prompt: 1_000_000, Completion: 0, Cached: 200_000, CacheWrite: 300_000}, model)
	want := 0.5*2 + 0.2*0.5 + 0.3*2
	if math.Abs(got-want) > 1e-12 {
		t.Fatalf("Cost() = %v, want %v", got, want)
	}
}

func TestCostZeroPrices(t *testing.T) {
	got := Cost(tokens.Usage{Prompt: 1_000_000, Completion: 1_000_000, Cached: 500_000}, provider.Model{})
	if got != 0 {
		t.Fatalf("Cost() = %v, want 0", got)
	}
}

func TestCostNegativeTokens(t *testing.T) {
	model := provider.Model{InputPrice: 1, OutputPrice: 1}
	got := Cost(tokens.Usage{Prompt: -10, Completion: -20, Cached: -5}, model)
	if got != 0 {
		t.Fatalf("Cost() = %v, want 0", got)
	}
}

func TestCostIgnoresInvalidPrices(t *testing.T) {
	model := provider.Model{
		InputPrice:       -2,
		OutputPrice:      math.Inf(1),
		CachedInputPrice: math.NaN(),
	}
	if got := Cost(tokens.Usage{Prompt: 1_000_000, Completion: 1_000_000}, model); got != 0 {
		t.Fatalf("Cost() = %v, want 0", got)
	}
	if got := Cost(tokens.Usage{Prompt: 1, Completion: 1}, provider.Model{InputPrice: 1e12, OutputPrice: 1e12}); got != 2 {
		t.Fatalf("Cost() with oversized prices = %v, want 2", got)
	}
}
