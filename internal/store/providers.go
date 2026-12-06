package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func (s *Store) SaveProvider(ctx context.Context, definition provider.Provider) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := saveProviderTx(ctx, tx, definition); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ConnectProvider(ctx context.Context, definition provider.Provider, key string) (ProviderKey, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProviderKey{}, err
	}
	defer tx.Rollback()

	if err := saveProviderTx(ctx, tx, definition); err != nil {
		return ProviderKey{}, err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return ProviderKey{}, errors.New("store: provider key is required")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO provider_keys(provider_id, key) VALUES(?, ?) ON CONFLICT(provider_id, key) DO NOTHING`, definition.ID, key); err != nil {
		return ProviderKey{}, err
	}

	var stored ProviderKey
	var cooldownUntil int64
	err = tx.QueryRowContext(ctx, `SELECT id, cooldown_until, backoff_level FROM provider_keys WHERE provider_id = ? AND key = ?`, definition.ID, key).Scan(&stored.ID, &cooldownUntil, &stored.BackoffLevel)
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

func saveProviderTx(ctx context.Context, tx *sql.Tx, definition provider.Provider) error {
	if definition.ID == "" {
		return errors.New("store: provider id is required")
	}
	if definition.Format == "" {
		definition.Format = types.FormatOpenAI
	}
	config, err := json.Marshal(definition)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO providers(id) VALUES(?)
		ON CONFLICT(id) DO NOTHING`,
		definition.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO provider_configs(provider_id, config) VALUES(?, ?)
		ON CONFLICT(provider_id) DO UPDATE SET config = excluded.config`,
		definition.ID, string(config)); err != nil {
		return err
	}
	return nil
}

func (s *Store) DeleteProvider(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_configs WHERE provider_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM providers WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ProviderDefinition(ctx context.Context, providerID string) (*provider.Provider, error) {
	var config string
	err := s.db.QueryRowContext(ctx, `SELECT config FROM provider_configs WHERE provider_id = ?`, providerID).Scan(&config)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var definition provider.Provider
	if err := json.Unmarshal([]byte(config), &definition); err != nil {
		return nil, err
	}
	return &definition, nil
}

func (s *Store) ProviderDefinitions(ctx context.Context) ([]provider.Provider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT config FROM provider_configs ORDER BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var definitions []provider.Provider
	for rows.Next() {
		var config string
		if err := rows.Scan(&config); err != nil {
			return nil, err
		}
		var definition provider.Provider
		if err := json.Unmarshal([]byte(config), &definition); err != nil {
			return nil, err
		}
		definitions = append(definitions, definition)
	}
	return definitions, rows.Err()
}

func (s *Store) Registry(ctx context.Context) (*provider.Registry, error) {
	definitions, err := s.ProviderDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	return provider.NewRegistry(definitions), nil
}
