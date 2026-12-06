package store

import (
	"context"
	"crypto/rand"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	clientKeyColumns    = `id, name, prefix, allowed_models, monthly_budget_usd, rpm_limit, tpm_limit, expires_at, created_at, last_used_at, revoked`
	clientKeyHashPrefix = "sha512:"
)

type ClientKey struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Prefix           string     `json:"prefix"`
	AllowedModels    []string   `json:"allowedModels"`
	MonthlyBudgetUSD *float64   `json:"monthlyBudgetUsd"`
	RPMLimit         *int       `json:"rpmLimit"`
	TPMLimit         *int       `json:"tpmLimit"`
	ExpiresAt        *time.Time `json:"expiresAt"`
	CreatedAt        time.Time  `json:"createdAt"`
	LastUsedAt       time.Time  `json:"lastUsedAt"`
	Revoked          bool       `json:"revoked"`
}

type ClientKeyInput struct {
	Name             string
	Key              string
	AllowedModels    []string
	MonthlyBudgetUSD *float64
	RPMLimit         *int
	TPMLimit         *int
	ExpiresAt        *time.Time
}

type ClientKeyPatch struct {
	Name             *string
	AllowedModels    *[]string
	MonthlyBudgetUSD *float64
	ClearBudget      bool
	RPMLimit         *int
	ClearRPM         bool
	TPMLimit         *int
	ClearTPM         bool
	ExpiresAt        *time.Time
	ClearExpiry      bool
	Revoked          *bool
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Store) AddClientKey(ctx context.Context, input ClientKeyInput) (ClientKey, string, error) {
	plaintext := input.Key
	if plaintext == "" {
		random := make([]byte, 32)
		if _, err := rand.Read(random); err != nil {
			return ClientKey{}, "", err
		}
		plaintext = "sk-llmgate-" + hex.EncodeToString(random)
	}

	allowed, err := encodeAllowedModels(input.AllowedModels)
	if err != nil {
		return ClientKey{}, "", err
	}

	now := time.Now().UnixMilli()
	prefix := clientKeyPrefix(plaintext)
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO client_keys(name, key_hash, prefix, allowed_models, monthly_budget_usd, rpm_limit, tpm_limit, expires_at, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.Name, hashClientKey(plaintext), prefix, allowed,
		nullableFloat(input.MonthlyBudgetUSD), nullableInt(input.RPMLimit), nullableInt(input.TPMLimit),
		nullableTimeMillis(input.ExpiresAt), now)
	if err != nil {
		return ClientKey{}, "", err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return ClientKey{}, "", err
	}

	models := input.AllowedModels
	if models == nil {
		models = []string{}
	}
	return ClientKey{
		ID:               id,
		Name:             input.Name,
		Prefix:           prefix,
		AllowedModels:    models,
		MonthlyBudgetUSD: input.MonthlyBudgetUSD,
		RPMLimit:         input.RPMLimit,
		TPMLimit:         input.TPMLimit,
		ExpiresAt:        input.ExpiresAt,
		CreatedAt:        time.UnixMilli(now),
		LastUsedAt:       time.UnixMilli(0),
	}, plaintext, nil
}

func (s *Store) ClientKeys(ctx context.Context) ([]ClientKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+clientKeyColumns+` FROM client_keys ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []ClientKey
	for rows.Next() {
		key, err := scanClientKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (s *Store) ClientKeyCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_keys`).Scan(&count)
	return count, err
}

func (s *Store) HasClientKey(ctx context.Context, key string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM client_keys WHERE key_hash = ?)`, hashClientKey(key)).Scan(&exists)
	return exists, err
}

func (s *Store) AuthenticateClientKey(ctx context.Context, key string) (*ClientKey, error) {
	if key == "" {
		return nil, nil
	}
	now := time.Now().UnixMilli()
	stored, err := scanClientKey(s.db.QueryRowContext(ctx, `
		SELECT `+clientKeyColumns+` FROM client_keys
		WHERE key_hash = ? AND revoked = 0 AND (expires_at IS NULL OR expires_at > ?)`,
		hashClientKey(key), now))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = s.TouchClientKey(ctx, stored.ID)
	stored.LastUsedAt = time.UnixMilli(now)
	return &stored, nil
}

func (s *Store) UpdateClientKey(ctx context.Context, id int64, patch ClientKeyPatch) error {
	if err := s.requireClientKey(ctx, id); err != nil {
		return err
	}

	sets := make([]string, 0, 8)
	args := make([]any, 0, 8)
	if patch.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *patch.Name)
	}
	if patch.AllowedModels != nil {
		allowed, err := encodeAllowedModels(*patch.AllowedModels)
		if err != nil {
			return err
		}
		sets = append(sets, "allowed_models = ?")
		args = append(args, allowed)
	}
	if patch.MonthlyBudgetUSD != nil {
		sets = append(sets, "monthly_budget_usd = ?")
		args = append(args, *patch.MonthlyBudgetUSD)
	} else if patch.ClearBudget {
		sets = append(sets, "monthly_budget_usd = NULL")
	}
	if patch.RPMLimit != nil {
		sets = append(sets, "rpm_limit = ?")
		args = append(args, *patch.RPMLimit)
	} else if patch.ClearRPM {
		sets = append(sets, "rpm_limit = NULL")
	}
	if patch.TPMLimit != nil {
		sets = append(sets, "tpm_limit = ?")
		args = append(args, *patch.TPMLimit)
	} else if patch.ClearTPM {
		sets = append(sets, "tpm_limit = NULL")
	}
	if patch.ExpiresAt != nil {
		sets = append(sets, "expires_at = ?")
		args = append(args, patch.ExpiresAt.UnixMilli())
	} else if patch.ClearExpiry {
		sets = append(sets, "expires_at = NULL")
	}
	if patch.Revoked != nil {
		sets = append(sets, "revoked = ?")
		args = append(args, boolInt(*patch.Revoked))
	}
	if len(sets) == 0 {
		return nil
	}

	args = append(args, id)
	_, err := s.db.ExecContext(ctx, `UPDATE client_keys SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return err
}

func (s *Store) DeleteClientKey(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM client_keys WHERE id = ?`, id)
	return err
}

func (s *Store) TouchClientKey(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE client_keys SET last_used_at = ? WHERE id = ?`, time.Now().UnixMilli(), id)
	return err
}

func (s *Store) requireClientKey(ctx context.Context, id int64) error {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM client_keys WHERE id = ?`, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: client key %d not found", id)
	}
	return err
}

func scanClientKey(row rowScanner) (ClientKey, error) {
	var key ClientKey
	var allowed string
	var budget sql.NullFloat64
	var rpm, tpm, expires sql.NullInt64
	var createdAt, lastUsedAt int64
	var revoked int
	if err := row.Scan(&key.ID, &key.Name, &key.Prefix, &allowed, &budget, &rpm, &tpm, &expires, &createdAt, &lastUsedAt, &revoked); err != nil {
		return ClientKey{}, err
	}
	if err := json.Unmarshal([]byte(allowed), &key.AllowedModels); err != nil {
		return ClientKey{}, err
	}
	if budget.Valid {
		value := budget.Float64
		key.MonthlyBudgetUSD = &value
	}
	if rpm.Valid {
		value := int(rpm.Int64)
		key.RPMLimit = &value
	}
	if tpm.Valid {
		value := int(tpm.Int64)
		key.TPMLimit = &value
	}
	if expires.Valid {
		value := time.UnixMilli(expires.Int64)
		key.ExpiresAt = &value
	}
	key.CreatedAt = time.UnixMilli(createdAt)
	key.LastUsedAt = time.UnixMilli(lastUsedAt)
	key.Revoked = revoked != 0
	return key, nil
}

func encodeAllowedModels(models []string) (string, error) {
	if len(models) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(models)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func hashClientKey(key string) string {
	sum := sha512.Sum512([]byte(key))
	return clientKeyHashPrefix + hex.EncodeToString(sum[:])
}

func clientKeyPrefix(key string) string {
	runes := []rune(key)
	if len(runes) > 12 {
		return string(runes[:12]) + "…"
	}
	return key + "…"
}

func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableTimeMillis(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UnixMilli()
}
