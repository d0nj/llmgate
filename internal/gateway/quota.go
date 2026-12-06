package gateway

import (
	"context"
	"math"
	"net/http"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
	"llmgate/internal/usage"
)

const (
	defaultCompletionBudget = 4096
	maxCompletionTokens     = 131072
	quotaReservationTTL     = 25 * time.Hour
)

type quotaEstimate struct {
	promptTokens     int
	completionTokens int
	promptCost       float64
	outputTokenCost  float64
}

type quotaReservation struct {
	cost   float64
	tokens int
	at     time.Time
}

type quotaState struct {
	reservations map[uint64]quotaReservation
	next         uint64
}

func requestedCompletionBudget(body map[string]any) int {
	budget := 0
	for _, key := range []string{"max_completion_tokens", "max_tokens", "max_output_tokens"} {
		number, ok := body[key].(float64)
		if !ok {
			continue
		}
		if number < 0 {
			body[key] = float64(0)
			continue
		}
		if number > maxCompletionTokens {
			number = maxCompletionTokens
			body[key] = number
		}
		if int(number) > budget {
			budget = int(number)
		}
	}
	if budget <= 0 {
		return defaultCompletionBudget
	}
	return budget
}

func estimateQuota(routes []*provider.Route, prompt, completion int) quotaEstimate {
	estimate := quotaEstimate{promptTokens: prompt, completionTokens: completion}
	for _, route := range routes {
		if route == nil || route.Model == nil {
			continue
		}
		promptCost := usage.Cost(tokens.Usage{Prompt: prompt}, *route.Model)
		outputCost := usage.Cost(tokens.Usage{Completion: 1}, *route.Model)
		if promptCost > estimate.promptCost {
			estimate.promptCost = promptCost
		}
		if outputCost > estimate.outputTokenCost {
			estimate.outputTokenCost = outputCost
		}
	}
	if math.IsNaN(estimate.promptCost) || math.IsInf(estimate.promptCost, 0) || estimate.promptCost < 0 {
		estimate.promptCost = 0
	}
	if math.IsNaN(estimate.outputTokenCost) || math.IsInf(estimate.outputTokenCost, 0) || estimate.outputTokenCost < 0 {
		estimate.outputTokenCost = 0
	}
	return estimate
}

func (g *Gateway) reserveClientQuota(ctx context.Context, key *store.ClientKey, estimate quotaEstimate) (uint64, int, int, string, bool) {
	if g == nil || g.store == nil || key == nil {
		return 0, 0, 0, "", true
	}
	if key.MonthlyBudgetUSD == nil && key.RPMLimit == nil && key.TPMLimit == nil {
		return 0, 0, 0, "", true
	}

	now := time.Now().UTC()
	g.quotaMu.Lock()
	defer g.quotaMu.Unlock()

	if g.quota == nil {
		g.quota = map[int64]*quotaState{}
	}
	state := g.quota[key.ID]
	if state == nil {
		state = &quotaState{reservations: map[uint64]quotaReservation{}}
		g.quota[key.ID] = state
	}
	for id, reservation := range state.reservations {
		if now.Sub(reservation.at) > quotaReservationTTL {
			delete(state.reservations, id)
		}
	}

	var reservedCost float64
	reservedTokens := 0
	recent := 0
	for _, reservation := range state.reservations {
		reservedCost += reservation.cost
		reservedTokens += reservation.tokens
		if now.Sub(reservation.at) < time.Minute {
			recent++
		}
	}

	allowed := estimate.completionTokens
	if key.MonthlyBudgetUSD != nil {
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
		totals, err := g.store.UsageTotalsSince(ctx, monthStart, &key.ID)
		if err != nil {
			return 0, estimate.completionTokens, http.StatusInternalServerError, err.Error(), false
		}
		remaining := *key.MonthlyBudgetUSD - totals.CostUSD - reservedCost
		if remaining <= 0 && (estimate.promptCost > 0 || estimate.outputTokenCost > 0) {
			return 0, estimate.completionTokens, http.StatusTooManyRequests, "monthly budget exceeded for key \"" + keyLabel(key) + "\"", false
		}
		if estimate.promptCost > 0 && estimate.promptCost > remaining {
			return 0, estimate.completionTokens, http.StatusTooManyRequests, "monthly budget exceeded for key \"" + keyLabel(key) + "\"", false
		}
		if estimate.outputTokenCost > 0 {
			affordable := int((remaining - estimate.promptCost) / estimate.outputTokenCost)
			if affordable < allowed {
				allowed = affordable
			}
		}
	}

	if key.RPMLimit != nil || key.TPMLimit != nil {
		since := now.Add(-time.Minute).UnixMilli()
		requests, usedTokens, err := g.store.KeyUsageWindow(ctx, key.ID, since)
		if err != nil {
			return 0, estimate.completionTokens, http.StatusInternalServerError, err.Error(), false
		}
		if key.RPMLimit != nil && requests+recent >= *key.RPMLimit {
			return 0, estimate.completionTokens, http.StatusTooManyRequests, "requests per minute exceeded for key \"" + keyLabel(key) + "\"", false
		}
		if key.TPMLimit != nil {
			remaining := *key.TPMLimit - usedTokens - reservedTokens - estimate.promptTokens
			if remaining < 0 {
				return 0, estimate.completionTokens, http.StatusTooManyRequests, "tokens per minute exceeded for key \"" + keyLabel(key) + "\"", false
			}
			if remaining < allowed {
				allowed = remaining
			}
		}
	}

	if allowed < 1 {
		allowed = 1
	}

	state.next++
	id := state.next
	state.reservations[id] = quotaReservation{
		cost:   estimate.promptCost + float64(allowed)*estimate.outputTokenCost,
		tokens: estimate.promptTokens + allowed,
		at:     now,
	}
	return id, allowed, 0, "", true
}

func (g *Gateway) settleClientQuota(key *store.ClientKey, id uint64) {
	if g == nil || key == nil || id == 0 {
		return
	}
	g.quotaMu.Lock()
	defer g.quotaMu.Unlock()
	state := g.quota[key.ID]
	if state == nil {
		return
	}
	delete(state.reservations, id)
	if len(state.reservations) == 0 {
		delete(g.quota, key.ID)
	}
}

func clampTranslatedTokens(body map[string]any, limit int, target types.Format) {
	if limit < 1 {
		limit = 1
	}
	value := float64(limit)
	switch target {
	case types.FormatGemini:
		config, _ := body["generationConfig"].(map[string]any)
		if config == nil {
			config = map[string]any{}
			body["generationConfig"] = config
		}
		config["maxOutputTokens"] = value
	case types.FormatOpenAIResponses:
		body["max_output_tokens"] = value
	case types.FormatClaude:
		body["max_tokens"] = value
		thinking, _ := body["thinking"].(map[string]any)
		if thinking != nil {
			budget, _ := thinking["budget_tokens"].(float64)
			if limit <= 2048 || budget >= value {
				delete(body, "thinking")
			} else if budget > float64(limit-1024) {
				thinking["budget_tokens"] = float64(limit - 1024)
			}
		}
	default:
		_, completion := body["max_completion_tokens"].(float64)
		_, tokens := body["max_tokens"].(float64)
		if completion {
			body["max_completion_tokens"] = value
		}
		if tokens {
			body["max_tokens"] = value
		}
		if _, ok := body["max_output_tokens"].(float64); ok {
			body["max_output_tokens"] = value
		}
		if !completion && !tokens {
			delete(body, "max_completion_tokens")
			delete(body, "max_tokens")
			body["max_tokens"] = value
		}
	}
}
