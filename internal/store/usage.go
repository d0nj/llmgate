package store

import (
	"context"
	"database/sql"
	"unicode/utf8"
)

type UsageEvent struct {
	ID               string  `json:"id"`
	CreatedAt        int64   `json:"createdAt"`
	ClientKeyID      *int64  `json:"clientKeyId"`
	ProviderID       string  `json:"providerId"`
	Model            string  `json:"model"`
	RequestedModel   string  `json:"requestedModel"`
	Strategy         string  `json:"strategy"`
	Status           int     `json:"status"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CachedTokens     int     `json:"cachedTokens"`
	CostUSD          float64 `json:"costUsd"`
	LatencyMS        int64   `json:"latencyMs"`
	Stream           bool    `json:"stream"`
	Estimated        bool    `json:"estimated"`
	Fallback         bool    `json:"fallback"`
	Error            *string `json:"error"`
	SessionID        *string `json:"sessionId"`
}

type UsageTotals struct {
	Requests         int     `json:"requests"`
	PromptTokens     int     `json:"promptTokens"`
	CompletionTokens int     `json:"completionTokens"`
	CachedTokens     int     `json:"cachedTokens"`
	CostUSD          float64 `json:"costUsd"`
}

func (s *Store) RecordUsage(ctx context.Context, event UsageEvent) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO usage_events(
			id, created_at, client_key_id, provider_id, model, requested_model, strategy, status,
			prompt_tokens, completion_tokens, cached_tokens, cost_usd, latency_ms,
			stream, estimated, fallback, error, session_id)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID, event.CreatedAt, nullableInt64(event.ClientKeyID), clip(event.ProviderID, 64),
		clip(event.Model, 256), clip(event.RequestedModel, 256), clip(event.Strategy, 32), event.Status,
		event.PromptTokens, event.CompletionTokens, event.CachedTokens, event.CostUSD,
		event.LatencyMS, boolInt(event.Stream), boolInt(event.Estimated), boolInt(event.Fallback),
		nullableString(clipValue(event.Error, 1024)), nullableString(clipValue(event.SessionID, 128)))
	return err
}

func (s *Store) PruneUsage(ctx context.Context, before int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `DELETE FROM usage_events WHERE created_at < ?`, before)
	if err != nil {
		return 0, err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM request_attempts WHERE created_at < ?`, before); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

func (s *Store) UsageTotalsSince(ctx context.Context, since int64, clientKeyID *int64) (UsageTotals, error) {
	query := `
		SELECT COUNT(*), COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0),
			COALESCE(SUM(cached_tokens), 0),
			COALESCE(SUM(CASE WHEN cost_usd > 0 AND cost_usd < 1e12 THEN cost_usd ELSE 0 END), 0)
		FROM usage_events WHERE created_at >= ?`
	args := []any{since}
	if clientKeyID != nil {
		query += ` AND client_key_id = ?`
		args = append(args, *clientKeyID)
	}

	var totals UsageTotals
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&totals.Requests, &totals.PromptTokens, &totals.CompletionTokens, &totals.CachedTokens, &totals.CostUSD)
	return totals, err
}

func (s *Store) RecentUsage(ctx context.Context, since int64, clientKeyID *int64, limit int) ([]UsageEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	query := `
		SELECT id, created_at, client_key_id, provider_id, model, requested_model, strategy, status,
			prompt_tokens, completion_tokens, cached_tokens, cost_usd, latency_ms,
			stream, estimated, fallback, error, session_id
		FROM usage_events WHERE created_at >= ?`
	args := []any{since}
	if clientKeyID != nil {
		query += ` AND client_key_id = ?`
		args = append(args, *clientKeyID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []UsageEvent
	for rows.Next() {
		var event UsageEvent
		var clientKeyIDValue sql.NullInt64
		var stream, estimated, fallback int
		var errorText, sessionID sql.NullString
		if err := rows.Scan(&event.ID, &event.CreatedAt, &clientKeyIDValue, &event.ProviderID, &event.Model,
			&event.RequestedModel, &event.Strategy, &event.Status, &event.PromptTokens, &event.CompletionTokens,
			&event.CachedTokens, &event.CostUSD, &event.LatencyMS, &stream, &estimated, &fallback,
			&errorText, &sessionID); err != nil {
			return nil, err
		}
		if clientKeyIDValue.Valid {
			value := clientKeyIDValue.Int64
			event.ClientKeyID = &value
		}
		event.Stream = stream != 0
		event.Estimated = estimated != 0
		event.Fallback = fallback != 0
		if errorText.Valid {
			value := errorText.String
			event.Error = &value
		}
		if sessionID.Valid {
			value := sessionID.String
			event.SessionID = &value
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) KeyUsageWindow(ctx context.Context, clientKeyID int64, since int64) (requests int, tokens int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(prompt_tokens + completion_tokens), 0)
		FROM usage_events WHERE client_key_id = ? AND created_at >= ? AND status != 429`, clientKeyID, since).Scan(&requests, &tokens)
	return requests, tokens, err
}

func clip(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.RuneStart(value[limit]) {
		limit--
	}
	return value[:limit]
}

func clipValue(value *string, limit int) *string {
	if value == nil {
		return nil
	}
	clipped := clip(*value, limit)
	return &clipped
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
