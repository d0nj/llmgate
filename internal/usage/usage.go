package usage

import (
	"math"

	"llmgate/internal/provider"
	"llmgate/internal/tokens"
)

const maxPricePerMillion = 1_000_000

func price(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0
	}
	if value > maxPricePerMillion {
		return maxPricePerMillion
	}
	return value
}

func Cost(usage tokens.Usage, model provider.Model) float64 {
	prompt := usage.Prompt
	if prompt < 0 {
		prompt = 0
	}
	completion := usage.Completion
	if completion < 0 {
		completion = 0
	}
	cached := usage.Cached
	if cached < 0 {
		cached = 0
	}
	if cached > prompt {
		cached = prompt
	}
	inputPrice := price(model.InputPrice)
	cachedPrice := price(model.CachedInputPrice)
	if cachedPrice == 0 {
		cachedPrice = inputPrice
	}
	cost := float64(prompt-cached)/1e6*inputPrice +
		float64(cached)/1e6*cachedPrice +
		float64(completion)/1e6*price(model.OutputPrice)
	if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
		return 0
	}
	return cost
}
