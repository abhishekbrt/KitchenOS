package config

import (
	"errors"
	"os"

	"github.com/joho/godotenv"
)

const (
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
)

// Config contains runtime settings for the KitchenOS bot.
type Config struct {
	GeminiAPIKey      string
	Model             string
	WhatsAppDB        string
	AppDB             string
	MCPConfig         string
	AllowedPhonesFile string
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
		GeminiAPIKey:      os.Getenv("GEMINI_API_KEY"),
		Model:             os.Getenv("KITCHENOS_MODEL"),
		WhatsAppDB:        os.Getenv("KITCHENOS_WA_DB"),
		AppDB:             os.Getenv("KITCHENOS_APP_DB"),
		MCPConfig:         os.Getenv("KITCHENOS_MCP_CONFIG"),
		AllowedPhonesFile: os.Getenv("KITCHENOS_ALLOWED_PHONES_FILE"),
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
	return cfg
}

// Validate returns an error when required configuration is missing.
func (c Config) Validate() error {
	if c.GeminiAPIKey == "" {
		return errors.New("GEMINI_API_KEY is required")
	}
	if c.Model == "" {
		return errors.New("KITCHENOS_MODEL must not be empty")
	}
	if c.WhatsAppDB == "" {
		return errors.New("KITCHENOS_WA_DB must not be empty")
	}
	if c.AppDB == "" {
		return errors.New("KITCHENOS_APP_DB must not be empty")
	}
	if c.MCPConfig == "" {
		return errors.New("KITCHENOS_MCP_CONFIG must not be empty")
	}
	if c.AllowedPhonesFile == "" {
		return errors.New("KITCHENOS_ALLOWED_PHONES_FILE must not be empty")
	}
	return nil
}
