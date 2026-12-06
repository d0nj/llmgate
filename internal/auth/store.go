package auth

import (
	"fmt"
	"sync"
	"time"

	keyaffinity "llmgate/internal/affinity"
)

const (
	backoffBase     = 2 * time.Second
	backoffMax      = 5 * time.Minute
	backoffMaxLevel = 15
)

type Account struct {
	ID  string
	Key string
}

type accountState struct {
	Account
	until time.Time
	level int
}

type Store struct {
	mu       sync.Mutex
	accounts map[string][]*accountState
	next     map[string]int
}

func NewStore(cfg map[string][]string) *Store {
	s := &Store{
		accounts: make(map[string][]*accountState, len(cfg)),
		next:     make(map[string]int, len(cfg)),
	}
	for providerID, keys := range cfg {
		states := make([]*accountState, 0, len(keys))
		for i, key := range keys {
			states = append(states, &accountState{Account: Account{ID: fmt.Sprint(i), Key: key}})
		}
		s.accounts[providerID] = states
	}
	return s
}

func (s *Store) Acquire(providerID string) (*Account, error) {
	return s.AcquireFor(providerID, "", nil)
}

func (s *Store) AcquireFor(providerID, affinity string, exclude map[string]bool) (*Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	states := s.accounts[providerID]
	if len(states) == 0 {
		return nil, fmt.Errorf("no credentials configured for provider %q", providerID)
	}

	now := time.Now()
	available := func(index int) bool {
		state := states[index]
		return !state.until.After(now) && !exclude[state.ID]
	}

	if affinity != "" {
		index := -1
		bestScore := uint64(0)
		for candidate := range states {
			if !available(candidate) {
				continue
			}
			score := keyaffinity.Score(affinity, states[candidate].ID)
			if index < 0 || score > bestScore {
				index = candidate
				bestScore = score
			}
		}
		if index < 0 {
			return nil, unavailableError(providerID, exclude)
		}
		account := states[index].Account
		return &account, nil
	}

	start := s.next[providerID] % len(states)
	for i := 0; i < len(states); i++ {
		index := (start + i) % len(states)
		if !available(index) {
			continue
		}
		s.next[providerID] = index + 1
		account := states[index].Account
		return &account, nil
	}

	return nil, unavailableError(providerID, exclude)
}

func unavailableError(providerID string, exclude map[string]bool) error {
	if len(exclude) > 0 {
		return fmt.Errorf("no available credentials for provider %q (cooling down or excluded)", providerID)
	}
	return fmt.Errorf("all credentials for provider %q are cooling down", providerID)
}

func (s *Store) Cool(providerID, accountID string, d time.Duration, backoff bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.find(providerID, accountID)
	if state == nil {
		return 0
	}

	if backoff {
		state.level++
		if state.level > backoffMaxLevel {
			state.level = backoffMaxLevel
		}
		d = backoffDuration(state.level)
	}

	state.until = time.Now().Add(d)
	return state.level
}

func (s *Store) Succeed(providerID, accountID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := s.find(providerID, accountID)
	if state == nil {
		return
	}
	state.until = time.Time{}
	state.level = 0
}

func (s *Store) find(providerID, accountID string) *accountState {
	for _, state := range s.accounts[providerID] {
		if state.ID == accountID {
			return state
		}
	}
	return nil
}

func backoffDuration(level int) time.Duration {
	d := backoffBase
	for i := 1; i < level; i++ {
		d *= 2
		if d >= backoffMax {
			return backoffMax
		}
	}
	if d > backoffMax {
		return backoffMax
	}
	return d
}
