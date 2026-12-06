package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	keyaffinity "llmgate/internal/affinity"
)

const (
	maxBackoffLevel = 15
	maxCooldown     = 5 * time.Minute
	backoffBase     = 2 * time.Second
	minCooldown     = time.Second
	defaultCooldown = 30 * time.Second
)

func (s *Store) Acquire(ctx context.Context, providerID string) (*Account, error) {
	return s.AcquireFor(ctx, providerID, "", nil)
}

func (s *Store) AcquireFor(ctx context.Context, providerID, affinity string, exclude map[string]bool) (*Account, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_keys WHERE provider_id = ?`, providerID).Scan(&total); err != nil {
		return nil, err
	}
	if total == 0 {
		return nil, fmt.Errorf("no credentials configured for provider %q", providerID)
	}

	now := time.Now()
	rows, err := tx.QueryContext(ctx, `
		SELECT id, key, last_used FROM provider_keys
		WHERE provider_id = ? AND cooldown_until <= ?
		ORDER BY id ASC`, providerID, now.UnixMilli())
	if err != nil {
		return nil, err
	}

	var account Account
	var lastUsed int64
	var bestScore uint64
	found := false
	for rows.Next() {
		var id, candidateLastUsed int64
		var key string
		if err := rows.Scan(&id, &key, &candidateLastUsed); err != nil {
			rows.Close()
			return nil, err
		}
		if exclude[strconv.FormatInt(id, 10)] {
			continue
		}
		if affinity != "" {
			score := keyaffinity.Score(affinity, strconv.FormatInt(id, 10))
			if !found || score > bestScore || (score == bestScore && id < account.ID) {
				account = Account{ID: id, Key: key}
				bestScore = score
				found = true
			}
			continue
		}
		if !found || candidateLastUsed < lastUsed || (candidateLastUsed == lastUsed && id < account.ID) {
			account = Account{ID: id, Key: key}
			lastUsed = candidateLastUsed
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if !found {
		if len(exclude) > 0 {
			return nil, fmt.Errorf("no available keys for provider %q (cooling down or excluded)", providerID)
		}
		return nil, fmt.Errorf("all keys for provider %q are cooling down", providerID)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE provider_keys SET last_used = ? WHERE id = ?`, now.UnixNano(), account.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &account, nil
}

func (s *Store) Cool(ctx context.Context, providerID string, accountID int64, cooldown time.Duration, backoff bool) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var level int
	err = tx.QueryRowContext(ctx, `SELECT backoff_level FROM provider_keys WHERE provider_id = ? AND id = ?`, providerID, accountID).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("provider key %d not found for provider %q", accountID, providerID)
	}
	if err != nil {
		return 0, err
	}

	newLevel := level
	if backoff {
		newLevel++
		if newLevel > maxBackoffLevel {
			newLevel = maxBackoffLevel
		}
		cooldown = backoffCooldown(newLevel)
	} else {
		switch {
		case cooldown <= 0:
			cooldown = defaultCooldown
		case cooldown < minCooldown:
			cooldown = minCooldown
		}
	}

	until := time.Now().Add(cooldown).UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE provider_keys SET cooldown_until = ?, backoff_level = ? WHERE provider_id = ? AND id = ?`, until, newLevel, providerID, accountID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return newLevel, nil
}

func (s *Store) Succeed(ctx context.Context, providerID string, accountID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE provider_keys SET cooldown_until = 0, backoff_level = 0 WHERE provider_id = ? AND id = ?`, providerID, accountID)
	return err
}

func backoffCooldown(level int) time.Duration {
	if level < 1 {
		level = 1
	}
	cooldown := backoffBase << (level - 1)
	if cooldown > maxCooldown {
		cooldown = maxCooldown
	}
	return cooldown
}
