package config

import (
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	// TransportWhatsApp selects the WhatsApp adapter.
	TransportWhatsApp = "whatsapp"
	// TransportTelegram selects the Telegram adapter.
	TransportTelegram = "telegram"
	// DefaultTransport preserves the existing WhatsApp runtime behavior.
	DefaultTransport = TransportWhatsApp
	// DefaultModel is the Gemini model used when KITCHENOS_MODEL is unset.
	DefaultModel = "gemini-3.5-flash"
	// DefaultWhatsAppDB is the SQLite path used for whatsmeow session state.
	DefaultWhatsAppDB = "data/whatsapp.db"
	// DefaultAppDB is the SQLite path used for KitchenOS profile and chat memory.
	DefaultAppDB = "data/kitchenos.db"
	// DefaultMCPConfig is the optional MCP server config path.
	DefaultMCPConfig = "mcp.json"
	// DefaultAllowedPhonesFile is the local allowlist of private WhatsApp users.
	DefaultAllowedPhonesFile = "data/allowed_phones.txt"
	// DefaultAllowedTelegramUsersFile is the local allowlist of Telegram user IDs.
	DefaultAllowedTelegramUsersFile = "data/allowed_telegram_users.txt"
	// DefaultLogLevel is the minimum level emitted by the app logger.
	DefaultLogLevel = "info"
	// DefaultLogFormat is the human-readable stdout log format.
	DefaultLogFormat = "text"
	// DefaultLogIdentifiers redacts sensitive transport identifiers in logs.
	DefaultLogIdentifiers = "redacted"
)

// Config contains runtime settings for the KitchenOS bot.
type Config struct {
	Transport                string
	GeminiAPIKey             string
	Model                    string
	WhatsAppDB               string
	AppDB                    string
	MCPConfig                string
	AllowedPhonesFile        string
	TelegramBotToken         string
	AllowedTelegramUsersFile string
	TelegramAdminUserID      int64
	LogLevel                 string
	LogFormat                string
	LogIdentifiers           string
	LogRedactionKey          string
	MemoryEncryptionKey      string
}

// Load reads configuration from .env and environment variables.
func Load() Config {
	return LoadFiles(".env")
}

// LoadFiles reads configuration from dotenv files and environment variables.
func LoadFiles(paths ...string) Config {
	_ = godotenv.Load(paths...)
	return loadFromEnv()
}

func loadFromEnv() Config {
	cfg := Config{
		Transport:                os.Getenv("KITCHENOS_TRANSPORT"),
		GeminiAPIKey:             os.Getenv("GEMINI_API_KEY"),
		Model:                    os.Getenv("KITCHENOS_MODEL"),
		WhatsAppDB:               os.Getenv("KITCHENOS_WA_DB"),
		AppDB:                    os.Getenv("KITCHENOS_APP_DB"),
		MCPConfig:                os.Getenv("KITCHENOS_MCP_CONFIG"),
		AllowedPhonesFile:        os.Getenv("KITCHENOS_ALLOWED_PHONES_FILE"),
		TelegramBotToken:         os.Getenv("TELEGRAM_BOT_TOKEN"),
		AllowedTelegramUsersFile: os.Getenv("KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE"),
		TelegramAdminUserID:      parsePositiveInt64(os.Getenv("KITCHENOS_TELEGRAM_ADMIN_USER_ID")),
		LogLevel:                 os.Getenv("KITCHENOS_LOG_LEVEL"),
		LogFormat:                os.Getenv("KITCHENOS_LOG_FORMAT"),
		LogIdentifiers:           os.Getenv("KITCHENOS_LOG_IDENTIFIERS"),
		LogRedactionKey:          os.Getenv("KITCHENOS_LOG_REDACTION_KEY"),
		MemoryEncryptionKey:      os.Getenv("KITCHENOS_MEMORY_ENCRYPTION_KEY"),
	}
	if cfg.Transport == "" {
		cfg.Transport = DefaultTransport
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.WhatsAppDB == "" {
		cfg.WhatsAppDB = DefaultWhatsAppDB
	}
	if cfg.AppDB == "" {
		cfg.AppDB = DefaultAppDB
	}
	if cfg.MCPConfig == "" {
		cfg.MCPConfig = DefaultMCPConfig
	}
	if cfg.AllowedPhonesFile == "" {
		cfg.AllowedPhonesFile = DefaultAllowedPhonesFile
	}
	if cfg.AllowedTelegramUsersFile == "" {
		cfg.AllowedTelegramUsersFile = DefaultAllowedTelegramUsersFile
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = DefaultLogLevel
	}
	if cfg.LogFormat == "" {
		cfg.LogFormat = DefaultLogFormat
	}
	if cfg.LogIdentifiers == "" {
		cfg.LogIdentifiers = DefaultLogIdentifiers
	}
	return cfg
}

// Validate returns an error when required configuration is missing.
func (c Config) Validate() error {
	transport := strings.ToLower(strings.TrimSpace(c.Transport))
	if transport == "" {
		transport = DefaultTransport
	}
	if transport != TransportWhatsApp && transport != TransportTelegram {
		return errors.New("KITCHENOS_TRANSPORT must be whatsapp or telegram")
	}
	if c.GeminiAPIKey == "" {
		return errors.New("GEMINI_API_KEY is required")
	}
	if c.Model == "" {
		return errors.New("KITCHENOS_MODEL must not be empty")
	}
	if c.AppDB == "" {
		return errors.New("KITCHENOS_APP_DB must not be empty")
	}
	if c.MemoryEncryptionKey == "" {
		return errors.New("KITCHENOS_MEMORY_ENCRYPTION_KEY is required")
	}
	if c.MCPConfig == "" {
		return errors.New("KITCHENOS_MCP_CONFIG must not be empty")
	}
	if transport == TransportWhatsApp {
		if c.WhatsAppDB == "" {
			return errors.New("KITCHENOS_WA_DB must not be empty")
		}
		if c.AllowedPhonesFile == "" {
			return errors.New("KITCHENOS_ALLOWED_PHONES_FILE must not be empty")
		}
	}
	if transport == TransportTelegram {
		if strings.TrimSpace(c.TelegramBotToken) == "" {
			return errors.New("TELEGRAM_BOT_TOKEN is required for telegram transport")
		}
		if strings.TrimSpace(c.AllowedTelegramUsersFile) == "" {
			return errors.New("KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE must not be empty")
		}
		if c.TelegramAdminUserID <= 0 {
			return errors.New("KITCHENOS_TELEGRAM_ADMIN_USER_ID must be a positive Telegram user ID")
		}
	}
	if !validLogLevel(c.LogLevel) {
		return errors.New("KITCHENOS_LOG_LEVEL must be one of debug, info, warn, error")
	}
	if !validLogFormat(c.LogFormat) {
		return errors.New("KITCHENOS_LOG_FORMAT must be text or json")
	}
	if !validLogIdentifiers(c.LogIdentifiers) {
		return errors.New("KITCHENOS_LOG_IDENTIFIERS must be redacted or raw")
	}
	return nil
}

func parsePositiveInt64(value string) int64 {
	id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func validLogLevel(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}

func validLogFormat(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "text", "json":
		return true
	default:
		return false
	}
}

func validLogIdentifiers(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "redacted", "raw":
		return true
	default:
		return false
	}
}
