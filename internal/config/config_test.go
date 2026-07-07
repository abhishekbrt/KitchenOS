package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	t.Setenv("KITCHENOS_MODEL", "")
	t.Setenv("KITCHENOS_WA_DB", "")
	t.Setenv("KITCHENOS_APP_DB", "")
	t.Setenv("KITCHENOS_MCP_CONFIG", "")
	t.Setenv("KITCHENOS_ALLOWED_PHONES_FILE", "")

	cfg := loadFromEnv()

	if cfg.GeminiAPIKey != "test-key" {
		t.Fatalf("GeminiAPIKey = %q, want %q", cfg.GeminiAPIKey, "test-key")
	}
	if cfg.Model != DefaultModel {
		t.Fatalf("Model = %q, want %q", cfg.Model, DefaultModel)
	}
	if cfg.WhatsAppDB != DefaultWhatsAppDB {
		t.Fatalf("WhatsAppDB = %q, want %q", cfg.WhatsAppDB, DefaultWhatsAppDB)
	}
	if cfg.AppDB != DefaultAppDB {
		t.Fatalf("AppDB = %q, want %q", cfg.AppDB, DefaultAppDB)
	}
	if cfg.MCPConfig != DefaultMCPConfig {
		t.Fatalf("MCPConfig = %q, want %q", cfg.MCPConfig, DefaultMCPConfig)
	}
	if cfg.AllowedPhonesFile != DefaultAllowedPhonesFile {
		t.Fatalf("AllowedPhonesFile = %q, want %q", cfg.AllowedPhonesFile, DefaultAllowedPhonesFile)
	}
}

func TestLoadFiles(t *testing.T) {
	unsetEnv(t, "GEMINI_API_KEY")
	unsetEnv(t, "KITCHENOS_MODEL")
	unsetEnv(t, "KITCHENOS_WA_DB")
	unsetEnv(t, "KITCHENOS_APP_DB")
	unsetEnv(t, "KITCHENOS_MCP_CONFIG")
	unsetEnv(t, "KITCHENOS_ALLOWED_PHONES_FILE")

	envPath := filepath.Join(t.TempDir(), ".env")
	content := []byte("GEMINI_API_KEY=file-key\nKITCHENOS_MODEL=file-model\nKITCHENOS_WA_DB=file.db\nKITCHENOS_APP_DB=file-app.db\nKITCHENOS_MCP_CONFIG=file-mcp.json\nKITCHENOS_ALLOWED_PHONES_FILE=file-phones.txt\n")
	if err := os.WriteFile(envPath, content, 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	cfg := LoadFiles(envPath)

	if cfg.GeminiAPIKey != "file-key" {
		t.Fatalf("GeminiAPIKey = %q, want %q", cfg.GeminiAPIKey, "file-key")
	}
	if cfg.Model != "file-model" {
		t.Fatalf("Model = %q, want %q", cfg.Model, "file-model")
	}
	if cfg.WhatsAppDB != "file.db" {
		t.Fatalf("WhatsAppDB = %q, want %q", cfg.WhatsAppDB, "file.db")
	}
	if cfg.AppDB != "file-app.db" {
		t.Fatalf("AppDB = %q, want %q", cfg.AppDB, "file-app.db")
	}
	if cfg.MCPConfig != "file-mcp.json" {
		t.Fatalf("MCPConfig = %q, want %q", cfg.MCPConfig, "file-mcp.json")
	}
	if cfg.AllowedPhonesFile != "file-phones.txt" {
		t.Fatalf("AllowedPhonesFile = %q, want %q", cfg.AllowedPhonesFile, "file-phones.txt")
	}
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()

	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{
			name: "valid",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
		},
		{
			name: "missing key",
			cfg: Config{
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
			wantErr: true,
		},
		{
			name: "missing model",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
			wantErr: true,
		},
		{
			name: "missing db",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
			wantErr: true,
		},
		{
			name: "missing app db",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
			wantErr: true,
		},
		{
			name: "missing mcp config",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
			},
			wantErr: true,
		},
		{
			name: "missing allowed phones file",
			cfg: Config{
				GeminiAPIKey: "test-key",
				Model:        DefaultModel,
				WhatsAppDB:   DefaultWhatsAppDB,
				AppDB:        DefaultAppDB,
				MCPConfig:    DefaultMCPConfig,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
