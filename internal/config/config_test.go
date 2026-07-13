package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("KITCHENOS_TRANSPORT", "")
	t.Setenv("GEMINI_API_KEY", "test-key")
	t.Setenv("KITCHENOS_MODEL", "")
	t.Setenv("KITCHENOS_WA_DB", "")
	t.Setenv("KITCHENOS_APP_DB", "")
	t.Setenv("KITCHENOS_MCP_CONFIG", "")
	t.Setenv("KITCHENOS_ALLOWED_PHONES_FILE", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	t.Setenv("KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE", "")
	t.Setenv("KITCHENOS_TELEGRAM_ADMIN_USER_ID", "")
	t.Setenv("KITCHENOS_LOG_LEVEL", "")
	t.Setenv("KITCHENOS_LOG_FORMAT", "")
	t.Setenv("KITCHENOS_LOG_IDENTIFIERS", "")
	t.Setenv("KITCHENOS_LOG_REDACTION_KEY", "")
	t.Setenv("KITCHENOS_MEMORY_ENCRYPTION_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")

	cfg := loadFromEnv()
	if cfg.Transport != DefaultTransport {
		t.Fatalf("Transport = %q, want %q", cfg.Transport, DefaultTransport)
	}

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
	if cfg.AllowedTelegramUsersFile != DefaultAllowedTelegramUsersFile {
		t.Fatalf("AllowedTelegramUsersFile = %q, want %q", cfg.AllowedTelegramUsersFile, DefaultAllowedTelegramUsersFile)
	}
	if cfg.LogLevel != DefaultLogLevel {
		t.Fatalf("LogLevel = %q, want %q", cfg.LogLevel, DefaultLogLevel)
	}
	if cfg.LogFormat != DefaultLogFormat {
		t.Fatalf("LogFormat = %q, want %q", cfg.LogFormat, DefaultLogFormat)
	}
	if cfg.LogIdentifiers != DefaultLogIdentifiers {
		t.Fatalf("LogIdentifiers = %q, want %q", cfg.LogIdentifiers, DefaultLogIdentifiers)
	}
	if cfg.LogRedactionKey != "" {
		t.Fatalf("LogRedactionKey = %q, want empty", cfg.LogRedactionKey)
	}
	if cfg.MemoryEncryptionKey == "" {
		t.Fatal("MemoryEncryptionKey is empty")
	}
}

func TestLoadFiles(t *testing.T) {
	unsetEnv(t, "KITCHENOS_TRANSPORT")
	unsetEnv(t, "GEMINI_API_KEY")
	unsetEnv(t, "KITCHENOS_MODEL")
	unsetEnv(t, "KITCHENOS_WA_DB")
	unsetEnv(t, "KITCHENOS_APP_DB")
	unsetEnv(t, "KITCHENOS_MCP_CONFIG")
	unsetEnv(t, "KITCHENOS_ALLOWED_PHONES_FILE")
	unsetEnv(t, "TELEGRAM_BOT_TOKEN")
	unsetEnv(t, "KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE")
	unsetEnv(t, "KITCHENOS_TELEGRAM_ADMIN_USER_ID")
	unsetEnv(t, "KITCHENOS_LOG_LEVEL")
	unsetEnv(t, "KITCHENOS_LOG_FORMAT")
	unsetEnv(t, "KITCHENOS_LOG_IDENTIFIERS")
	unsetEnv(t, "KITCHENOS_LOG_REDACTION_KEY")
	unsetEnv(t, "KITCHENOS_MEMORY_ENCRYPTION_KEY")

	envPath := filepath.Join(t.TempDir(), ".env")
	content := []byte("KITCHENOS_TRANSPORT=telegram\nGEMINI_API_KEY=file-key\nKITCHENOS_MODEL=file-model\nKITCHENOS_WA_DB=file.db\nKITCHENOS_APP_DB=file-app.db\nKITCHENOS_MCP_CONFIG=file-mcp.json\nKITCHENOS_ALLOWED_PHONES_FILE=file-phones.txt\nTELEGRAM_BOT_TOKEN=file-token\nKITCHENOS_ALLOWED_TELEGRAM_USERS_FILE=file-telegram-users.txt\nKITCHENOS_TELEGRAM_ADMIN_USER_ID=12345\nKITCHENOS_LOG_LEVEL=debug\nKITCHENOS_LOG_FORMAT=json\nKITCHENOS_LOG_IDENTIFIERS=raw\nKITCHENOS_LOG_REDACTION_KEY=file-redaction-key\nKITCHENOS_MEMORY_ENCRYPTION_KEY=MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\n")
	if err := os.WriteFile(envPath, content, 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	cfg := LoadFiles(envPath)
	if cfg.Transport != TransportTelegram {
		t.Fatalf("Transport = %q, want telegram", cfg.Transport)
	}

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
	if cfg.TelegramBotToken != "file-token" || cfg.AllowedTelegramUsersFile != "file-telegram-users.txt" {
		t.Fatalf("telegram config = %q/%q", cfg.TelegramBotToken, cfg.AllowedTelegramUsersFile)
	}
	if cfg.TelegramAdminUserID != 12345 {
		t.Fatalf("TelegramAdminUserID = %d", cfg.TelegramAdminUserID)
	}
	if cfg.LogLevel != "debug" {
		t.Fatalf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if cfg.LogFormat != "json" {
		t.Fatalf("LogFormat = %q, want json", cfg.LogFormat)
	}
	if cfg.LogIdentifiers != "raw" {
		t.Fatalf("LogIdentifiers = %q, want raw", cfg.LogIdentifiers)
	}
	if cfg.LogRedactionKey != "file-redaction-key" {
		t.Fatalf("LogRedactionKey = %q, want file-redaction-key", cfg.LogRedactionKey)
	}
	if cfg.MemoryEncryptionKey == "" {
		t.Fatal("MemoryEncryptionKey is empty")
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
				GeminiAPIKey:        "test-key",
				Model:               DefaultModel,
				WhatsAppDB:          DefaultWhatsAppDB,
				AppDB:               DefaultAppDB,
				MCPConfig:           DefaultMCPConfig,
				AllowedPhonesFile:   DefaultAllowedPhonesFile,
				MemoryEncryptionKey: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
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
		{
			name: "invalid log level",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
				LogLevel:          "trace",
			},
			wantErr: true,
		},
		{
			name: "invalid log format",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
				LogFormat:         "console",
			},
			wantErr: true,
		},
		{
			name: "invalid log identifiers",
			cfg: Config{
				GeminiAPIKey:      "test-key",
				Model:             DefaultModel,
				WhatsAppDB:        DefaultWhatsAppDB,
				AppDB:             DefaultAppDB,
				MCPConfig:         DefaultMCPConfig,
				AllowedPhonesFile: DefaultAllowedPhonesFile,
				LogIdentifiers:    "partial",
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

func TestValidateTransportSpecificSettings(t *testing.T) {
	shared := Config{
		GeminiAPIKey:        "test-key",
		Model:               DefaultModel,
		AppDB:               DefaultAppDB,
		MCPConfig:           DefaultMCPConfig,
		MemoryEncryptionKey: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
	}

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{name: "telegram without whatsapp settings", mutate: func(cfg *Config) {
			cfg.Transport = TransportTelegram
			cfg.TelegramBotToken = "token"
			cfg.AllowedTelegramUsersFile = DefaultAllowedTelegramUsersFile
			cfg.TelegramAdminUserID = 1
		}},
		{name: "telegram missing token", mutate: func(cfg *Config) {
			cfg.Transport = TransportTelegram
			cfg.AllowedTelegramUsersFile = DefaultAllowedTelegramUsersFile
			cfg.TelegramAdminUserID = 1
		}, wantErr: true},
		{name: "telegram missing allowlist", mutate: func(cfg *Config) {
			cfg.Transport = TransportTelegram
			cfg.TelegramBotToken = "token"
			cfg.TelegramAdminUserID = 1
		}, wantErr: true},
		{name: "telegram missing administrator", mutate: func(cfg *Config) {
			cfg.Transport = TransportTelegram
			cfg.TelegramBotToken = "token"
			cfg.AllowedTelegramUsersFile = DefaultAllowedTelegramUsersFile
		}, wantErr: true},
		{name: "whatsapp ignores telegram settings", mutate: func(cfg *Config) {
			cfg.Transport = TransportWhatsApp
			cfg.WhatsAppDB = DefaultWhatsAppDB
			cfg.AllowedPhonesFile = DefaultAllowedPhonesFile
		}},
		{name: "invalid transport", mutate: func(cfg *Config) {
			cfg.Transport = "signal"
		}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := shared
			tt.mutate(&cfg)
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
