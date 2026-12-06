package store

import "context"

type AttemptEvent struct {
	RequestID    string  `json:"requestId"`
	Attempt      int     `json:"attempt"`
	ProviderID   string  `json:"providerId"`
	Model        string  `json:"model"`
	KeyID        *int64  `json:"keyId"`
	Status       int     `json:"status"`
	Outcome      string  `json:"outcome"`
	ErrorClass   string  `json:"errorClass"`
	LatencyMS    int64   `json:"latencyMs"`
	TTFBMS       int64   `json:"ttfbMs"`
	RetryAfterMS int64   `json:"retryAfterMs"`
	Error        *string `json:"error"`
	CreatedAt    int64   `json:"createdAt"`
}

func (s *Store) RecordAttempts(ctx context.Context, events []AttemptEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	statement, err := tx.PrepareContext(ctx, `
		INSERT INTO request_attempts(
			request_id, attempt, provider_id, model, key_id, status, outcome,
			error_class, latency_ms, ttfb_ms, retry_after_ms, error, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer statement.Close()

	for _, event := range events {
		if _, err := statement.ExecContext(ctx,
			event.RequestID, event.Attempt, event.ProviderID, clip(event.Model, 256), nullableInt64(event.KeyID),
			event.Status, clip(event.Outcome, 32), clip(event.ErrorClass, 32), event.LatencyMS, event.TTFBMS,
			event.RetryAfterMS, nullableString(clipValue(event.Error, 1024)), event.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
