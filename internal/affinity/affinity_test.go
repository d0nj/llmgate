package affinity

import (
	"fmt"
	"testing"
)

func TestScoreDeterministic(t *testing.T) {
	first := Score("session:key:1:conversation", "42")
	for i := 0; i < 100; i++ {
		if got := Score("session:key:1:conversation", "42"); got != first {
			t.Fatalf("Score changed on call %d: %d, want %d", i, got, first)
		}
	}
}

func TestScoreDiffersForScopeAndKey(t *testing.T) {
	base := Score("session:key:1:a", "1")
	if other := Score("session:key:1:b", "1"); other == base {
		t.Errorf("different scopes scored the same: %d", base)
	}
	if other := Score("session:key:1:a", "2"); other == base {
		t.Errorf("different keys scored the same: %d", base)
	}
	if other := Score("cache:key:1:a", "1"); other == base {
		t.Errorf("cache and session prefixes collided: %d", base)
	}
}

func TestScoreDistributesAcrossKeys(t *testing.T) {
	keyIDs := []string{"1", "2", "3", "4"}
	counts := make(map[string]int, len(keyIDs))
	for i := 0; i < 1000; i++ {
		scope := fmt.Sprintf("session:key:1:%d", i)
		best := keyIDs[0]
		bestScore := Score(scope, best)
		for _, keyID := range keyIDs[1:] {
			if score := Score(scope, keyID); score > bestScore {
				best = keyID
				bestScore = score
			}
		}
		counts[best]++
	}
	for _, keyID := range keyIDs {
		if counts[keyID] < 150 || counts[keyID] > 350 {
			t.Errorf("key %s selected %d times, want roughly 250: %v", keyID, counts[keyID], counts)
		}
	}
}
