package gateway

import (
	"context"
	"log"
	"time"
)

func startUsageRetention(g *Gateway) {
	if g == nil || g.store == nil {
		return
	}
	prune := func() {
		days := g.currentSettings().UsageRetentionDays
		retention := time.Duration(days) * 24 * time.Hour
		now := time.Now().UTC()
		cutoff := now.Add(-retention)
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		if cutoff.After(monthStart) {
			cutoff = monthStart
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := g.store.PruneUsage(ctx, cutoff.UnixMilli()); err != nil {
			log.Printf("prune usage: %v", err)
		}
	}
	prune()
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			prune()
		}
	}()
}
