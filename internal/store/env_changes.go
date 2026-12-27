package store

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrManagedEnv  = errors.New("service variables cannot be edited")
	ErrEnvConflict = errors.New("variable name already in use")
)

// EditLiteral records the last deployed value once, and changes the pending
// value atomically. A nil value deletes the binding. A SQL NULL in the
// change log represents a key which did not exist before this edit.
func (s *Store) EditLiteral(ctx context.Context, projectID int64, previous, key string, value *string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keys := []string{previous}
	if previous != key {
		keys = append(keys, key)
	}
	for _, k := range keys {
		var source, old string
		err = tx.QueryRowContext(ctx, `SELECT source,value FROM env_bindings WHERE project_id=? AND key=?`, projectID, k).Scan(&source, &old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		exists := err == nil
		if exists && source != BindingLiteral {
			return ErrManagedEnv
		}
		if previous != key {
			if k == previous && !exists {
				return ErrNotFound
			}
			if k == key && exists {
				return ErrEnvConflict
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO env_changes (project_id,key,original) VALUES (?,?,?)`, projectID, k, sql.NullString{String: old, Valid: exists}); err != nil {
			return err
		}
		if value == nil || k != key {
			_, err = tx.ExecContext(ctx, `DELETE FROM env_bindings WHERE project_id=? AND key=?`, projectID, k)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO env_bindings (project_id,key,source,value) VALUES (?,?,'literal',?)
     ON CONFLICT(project_id,key) DO UPDATE SET value=excluded.value`, projectID, k, *value)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM env_changes WHERE project_id=? AND key=? AND original IS
    (SELECT value FROM env_bindings WHERE project_id=? AND key=?)`, projectID, k, projectID, k)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) PendingEnv(ctx context.Context, projectID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM env_changes WHERE project_id=? ORDER BY key`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		names = append(names, key)
	}
	return names, rows.Err()
}

func (s *Store) CompleteEnvChanges(ctx context.Context, projectID int64, discard bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if discard {
		if _, err = tx.ExecContext(ctx, `DELETE FROM env_bindings WHERE project_id=? AND source='literal'
    AND key IN (SELECT key FROM env_changes WHERE project_id=?)`, projectID, projectID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO env_bindings(project_id,key,source,value)
    SELECT project_id,key,'literal',original FROM env_changes WHERE project_id=? AND original IS NOT NULL`, projectID); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM env_changes WHERE project_id=?`, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// AppliedEnvBindings returns the live configuration when rolling back only code.
func (s *Store) AppliedEnvBindings(ctx context.Context, projectID int64) ([]EnvBinding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,source,value FROM env_bindings WHERE project_id=?
  AND (source='service' OR key NOT IN (SELECT key FROM env_changes WHERE project_id=?))
  UNION ALL SELECT key,'literal',original FROM env_changes WHERE project_id=? AND original IS NOT NULL
  AND key NOT IN (SELECT key FROM env_bindings WHERE project_id=? AND source='service') ORDER BY key`, projectID, projectID, projectID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EnvBinding
	for rows.Next() {
		b := EnvBinding{ProjectID: projectID}
		if err := rows.Scan(&b.Key, &b.Source, &b.Value); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
