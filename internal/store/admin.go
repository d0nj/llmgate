package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"llmgate/internal/combo"
)

func (s *Store) Aliases(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT alias, target FROM aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	aliases := make(map[string]string)
	for rows.Next() {
		var alias, target string
		if err := rows.Scan(&alias, &target); err != nil {
			return nil, err
		}
		aliases[alias] = target
	}
	return aliases, rows.Err()
}

func (s *Store) SetAlias(ctx context.Context, alias, target string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO aliases(alias, target) VALUES(?, ?) ON CONFLICT(alias) DO UPDATE SET target = excluded.target`, alias, target)
	return err
}

func (s *Store) DeleteAlias(ctx context.Context, alias string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM aliases WHERE alias = ?`, alias)
	return err
}

func (s *Store) Combos(ctx context.Context) (map[string]combo.Combo, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.name, c.strategy, c.config, m.model
		FROM combos c
		JOIN combo_models m ON m.combo_name = c.name
		ORDER BY c.name, m.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	combos := make(map[string]combo.Combo)
	for rows.Next() {
		var name, strategy, config, model string
		if err := rows.Scan(&name, &strategy, &config, &model); err != nil {
			return nil, err
		}
		c, exists := combos[name]
		if !exists {
			if err := json.Unmarshal([]byte(config), &c.Config); err != nil {
				return nil, err
			}
			c.Strategy = strategy
		}
		c.Models = append(c.Models, model)
		combos[name] = c
	}
	return combos, rows.Err()
}

func (s *Store) SetCombo(ctx context.Context, name, strategy string, models []string, config combo.Config) error {
	strategy = strings.ToLower(strings.TrimSpace(strategy))
	if strategy == "" {
		strategy = "fallback"
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO combos(name, strategy, config) VALUES(?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET strategy = excluded.strategy, config = excluded.config`,
		name, strategy, string(encoded)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM combo_models WHERE combo_name = ?`, name); err != nil {
		return err
	}
	position := 0
	for _, model := range models {
		if model == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO combo_models(combo_name, position, model) VALUES(?, ?, ?)`, name, position, model); err != nil {
			return err
		}
		position++
	}
	return tx.Commit()
}

func (s *Store) DeleteCombo(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM combos WHERE name = ?`, name)
	return err
}

func (s *Store) AddProviderKey(ctx context.Context, providerID, key string) (ProviderKey, error) {
	key = strings.TrimSpace(key)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProviderKey{}, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO providers(id) VALUES(?)`, providerID); err != nil {
		return ProviderKey{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_keys(provider_id, key) VALUES(?, ?) ON CONFLICT(provider_id, key) DO NOTHING`, providerID, key); err != nil {
		return ProviderKey{}, err
	}

	var stored ProviderKey
	var cooldownUntil int64
	err = tx.QueryRowContext(ctx, `SELECT id, cooldown_until, backoff_level FROM provider_keys WHERE provider_id = ? AND key = ?`, providerID, key).Scan(&stored.ID, &cooldownUntil, &stored.BackoffLevel)
	if err != nil {
		return ProviderKey{}, err
	}
	stored.Key = key
	stored.CooldownUntil = time.UnixMilli(cooldownUntil)

	if err := tx.Commit(); err != nil {
		return ProviderKey{}, err
	}
	return stored, nil
}

func (s *Store) DeleteProviderKey(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM provider_keys WHERE id = ?`, id)
	return err
}

func (s *Store) FirstProviderKey(ctx context.Context, providerID string) (string, error) {
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT key FROM provider_keys WHERE provider_id = ? ORDER BY id LIMIT 1`, providerID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("provider %q has no API key", providerID)
	}
	return key, err
}

func (s *Store) ProviderKeyCount(ctx context.Context, providerID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM provider_keys WHERE provider_id = ?`, providerID).Scan(&count)
	return count, err
}
