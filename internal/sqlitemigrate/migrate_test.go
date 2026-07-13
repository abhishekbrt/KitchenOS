package sqlitemigrate

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestApply(t *testing.T) {
	tests := []struct {
		name       string
		namespace  string
		migrations []Migration
		wantErr    bool
	}{
		{
			name:      "applies sql and callback",
			namespace: "memory",
			migrations: []Migration{{
				Version: 1,
				Name:    "initial",
				SQL:     `CREATE TABLE values_table(value TEXT);`,
				Apply: func(ctx context.Context, tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, `INSERT INTO values_table(value) VALUES('ok')`)
					return err
				},
			}},
		},
		{name: "rejects duplicate versions", namespace: "memory", migrations: []Migration{{Version: 1}, {Version: 1}}, wantErr: true},
		{name: "rejects out of order versions", namespace: "memory", migrations: []Migration{{Version: 2}, {Version: 1}}, wantErr: true},
		{
			name:      "rolls back callback",
			namespace: "memory",
			migrations: []Migration{{
				Version: 1,
				SQL:     `CREATE TABLE rollback_table(value TEXT);`,
				Apply: func(context.Context, *sql.Tx) error {
					return errors.New("stop")
				},
			}},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testDB(t)
			err := Apply(context.Background(), db, tt.namespace, tt.migrations)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Apply() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if err := Apply(context.Background(), db, tt.namespace, tt.migrations); err != nil {
				t.Fatalf("second Apply() error = %v", err)
			}
			var count int
			if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE namespace = ?`, tt.namespace).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count != 1 {
				t.Fatalf("migration count = %d, want 1", count)
			}
		})
	}
}

func TestApplyNamespacesAreIndependent(t *testing.T) {
	db := testDB(t)
	migrations := []Migration{{Version: 1, Name: "initial", SQL: `CREATE TABLE IF NOT EXISTS namespace_table(value TEXT);`}}
	for _, namespace := range []string{"profile", "memory"} {
		if err := Apply(context.Background(), db, namespace, migrations); err != nil {
			t.Fatalf("Apply(%s) error = %v", namespace, err)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("migration count = %d, want 2", count)
	}
}

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	return db
}
