package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db   *sql.DB
	path string
}

type Account struct {
	ID  int64  `json:"id"`
	Key string `json:"key"`
}

type ProviderKey struct {
	ID            int64     `json:"id"`
	Key           string    `json:"key"`
	CooldownUntil time.Time `json:"cooldownUntil"`
	BackoffLevel  int       `json:"backoffLevel"`
}

func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("store: empty database path")
	}
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create directory %q: %w", dir, err)
			}
		}
	}

	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: ping %q: %w", path, err)
	}
	if err := requireSchema(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: %w", err)
	}

	return &Store{db: db, path: path}, nil
}

func requireSchema(db *sql.DB) error {
	var name string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'settings'`).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("database schema is missing; start the app once or run migrations")
	}
	return err
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Path() string {
	return s.path
}
