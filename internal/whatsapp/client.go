package whatsapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
)

// NewClient creates a whatsmeow client backed by a SQLite session database.
func NewClient(ctx context.Context, dbPath string) (*whatsmeow.Client, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("whatsapp database path is required")
	}
	if dir := filepath.Dir(dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create whatsapp database directory: %w", err)
		}
	}

	container, err := sqlstore.New(ctx, "sqlite3", sqliteDSN(dbPath), nil)
	if err != nil {
		return nil, fmt.Errorf("open whatsapp store: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, fmt.Errorf("get whatsapp device: %w", err)
	}

	return whatsmeow.NewClient(deviceStore, nil), nil
}

func sqliteDSN(path string) string {
	return fmt.Sprintf("file:%s?_foreign_keys=on", path)
}
