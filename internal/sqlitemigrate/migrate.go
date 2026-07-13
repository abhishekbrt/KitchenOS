// Package sqlitemigrate applies small, embedded SQLite schema migrations.
package sqlitemigrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Migration describes one ordered SQL migration and optional data callback.
type Migration struct {
	Version int
	Name    string
	SQL     string
	Apply   func(ctx context.Context, tx *sql.Tx) error
}

// Apply runs unapplied migrations for namespace transactionally.
func Apply(ctx context.Context, db *sql.DB, namespace string, migrations []Migration) error {
	if db == nil {
		return errors.New("migration database is required")
	}
	namespace = strings.TrimSpace(namespace)
	if namespace == "" {
		return errors.New("migration namespace is required")
	}
	if err := validate(migrations); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			namespace TEXT NOT NULL,
			version INTEGER NOT NULL,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL,
			PRIMARY KEY(namespace, version)
		)`); err != nil {
		return fmt.Errorf("create migration metadata: %w", err)
	}
	applied, err := appliedVersions(ctx, db, namespace)
	if err != nil {
		return err
	}
	for _, migration := range migrations {
		if applied[migration.Version] {
			continue
		}
		if err := applyOne(ctx, db, namespace, migration); err != nil {
			return err
		}
	}
	return nil
}

func validate(migrations []Migration) error {
	previous := 0
	for _, migration := range migrations {
		if migration.Version <= 0 {
			return fmt.Errorf("migration version must be positive: %d", migration.Version)
		}
		if migration.Version <= previous {
			if migration.Version == previous {
				return fmt.Errorf("duplicate migration version %d", migration.Version)
			}
			return fmt.Errorf("migration versions must be ascending: %d after %d", migration.Version, previous)
		}
		previous = migration.Version
	}
	return nil
}

func appliedVersions(ctx context.Context, db *sql.DB, namespace string) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT version FROM schema_migrations WHERE namespace = ?`, namespace)
	if err != nil {
		return nil, fmt.Errorf("load applied migrations: %w", err)
	}
	defer rows.Close()
	applied := make(map[int]bool)
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan applied migration: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", err)
	}
	return applied, nil
}

func applyOne(ctx context.Context, db *sql.DB, namespace string, migration Migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s/%d: %w", namespace, migration.Version, err)
	}
	defer func() { _ = tx.Rollback() }()
	if sqlText := strings.TrimSpace(migration.SQL); sqlText != "" {
		if _, err := tx.ExecContext(ctx, sqlText); err != nil {
			return fmt.Errorf("apply migration %s/%d SQL: %w", namespace, migration.Version, err)
		}
	}
	if migration.Apply != nil {
		if err := migration.Apply(ctx, tx); err != nil {
			return fmt.Errorf("apply migration %s/%d data: %w", namespace, migration.Version, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(namespace, version, name, applied_at) VALUES(?, ?, ?, ?)`, namespace, migration.Version, migration.Name, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record migration %s/%d: %w", namespace, migration.Version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s/%d: %w", namespace, migration.Version, err)
	}
	return nil
}
