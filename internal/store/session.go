package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

func (s *Store) SessionSecret(ctx context.Context) (string, error) {
	var secret string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'session_secret'`).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (s *Store) EnsureSessionSecret(ctx context.Context) (string, error) {
	secret, err := s.SessionSecret(ctx)
	if err != nil || secret != "" {
		return secret, err
	}

	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	generated := hex.EncodeToString(random)
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES('session_secret', ?) ON CONFLICT(key) DO NOTHING`, generated); err != nil {
		return "", err
	}
	return s.SessionSecret(ctx)
}
