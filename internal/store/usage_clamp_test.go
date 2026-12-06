package store

import (
	"context"
	"testing"
	"time"
)

func TestUsageTotalsIgnoreInvalidCosts(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	events := []UsageEvent{
		{ID: "negative", CreatedAt: now, CostUSD: -5},
		{ID: "huge", CreatedAt: now + 1, CostUSD: 1e308},
		{ID: "valid", CreatedAt: now + 2, CostUSD: 3},
	}
	for _, event := range events {
		if err := s.RecordUsage(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	totals, err := s.UsageTotalsSince(ctx, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if totals.CostUSD != 3 {
		t.Errorf("CostUSD = %v, want 3", totals.CostUSD)
	}
	if totals.Requests != 3 {
		t.Errorf("Requests = %d, want 3", totals.Requests)
	}
}
