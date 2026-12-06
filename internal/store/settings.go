package store

import "context"

const runtimeSettingPrefix = "gateway."

func (s *Store) RuntimeSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE ?`, runtimeSettingPrefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	values := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, rows.Err()
}

func (s *Store) SetRuntimeSettings(ctx context.Context, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	statement, err := tx.PrepareContext(ctx, `
		INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return err
	}
	defer statement.Close()

	for key, value := range values {
		if _, err := statement.ExecContext(ctx, key, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteRuntimeSettings(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	statement, err := tx.PrepareContext(ctx, `DELETE FROM settings WHERE key = ?`)
	if err != nil {
		return err
	}
	defer statement.Close()

	for _, key := range keys {
		if _, err := statement.ExecContext(ctx, key); err != nil {
			return err
		}
	}
	return tx.Commit()
}
