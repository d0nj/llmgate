package gateway

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
	"llmgate/internal/usage"
)

type requestInfo struct {
	id               string
	start            time.Time
	source           types.Format
	model            string
	stream           bool
	identity         *clientIdentity
	route            *provider.Route
	strategy         string
	fallback         bool
	fallbackFrom     string
	sessionID        string
	promptEstimate   int
	completionBudget int
	settings         gatewaySettings
	attemptCount     atomic.Int64
	lastClass        errorClass
	lastRetryAfter   time.Duration
	attempts         []store.AttemptEvent
	streamBroken     bool
	streamError      error
	streamUsage      tokens.Usage
	quotaKey         *store.ClientKey
	quotaID          uint64
}

func (g *Gateway) recordUsage(info *requestInfo, status int, used tokens.Usage, message string) {
	if g.store == nil || info == nil {
		return
	}
	var keyID *int64
	if info.identity != nil && info.identity.key != nil {
		id := info.identity.key.ID
		keyID = &id
	}

	event := store.UsageEvent{
		ID:               info.id,
		CreatedAt:        info.start.UnixMilli(),
		ClientKeyID:      keyID,
		Status:           status,
		RequestedModel:   info.model,
		Strategy:         info.strategy,
		PromptTokens:     used.Prompt,
		CompletionTokens: used.Completion,
		CachedTokens:     used.Cached,
		LatencyMS:        time.Since(info.start).Milliseconds(),
		Stream:           info.stream,
		Estimated:        used.Estimated,
		Fallback:         info.fallback,
		SessionID:        optionalString(info.sessionID),
	}
	if info.route != nil {
		event.ProviderID = info.route.Provider.ID
		event.Model = info.route.UpstreamID
		event.CostUSD = usage.Cost(used, *info.route.Model)
	}
	if status >= 400 && message != "" {
		event.Error = &message
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 2*time.Second)
	defer cancel()
	if err := g.store.RecordUsage(ctx, event); err != nil {
		log.Printf("record usage: %v", err)
	} else {
		g.settleClientQuota(info.quotaKey, info.quotaID)
	}
	if err := g.store.RecordAttempts(ctx, info.attempts); err != nil {
		log.Printf("record attempts: %v", err)
	}
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
