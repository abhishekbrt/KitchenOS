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
	// DefaultMCPConfig is the optional MCP server config path.
	DefaultMCPConfig = "mcp.json"
	// DefaultProfileDir is the directory used for file-backed user food profiles.
	DefaultProfileDir = "data/users"
	// DefaultAllowedPhonesFile is the local allowlist of private WhatsApp users.
	DefaultAllowedPhonesFile = "data/allowed_phones.txt"
)

// Config contains runtime settings for the KitchenOS bot.
type Config struct {
	GeminiAPIKey      string
	Model             string
	WhatsAppDB        string
	MCPConfig         string
	ProfileDir        string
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
		MCPConfig:         os.Getenv("KITCHENOS_MCP_CONFIG"),
		ProfileDir:        os.Getenv("KITCHENOS_PROFILE_DIR"),
		AllowedPhonesFile: os.Getenv("KITCHENOS_ALLOWED_PHONES_FILE"),
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if cfg.WhatsAppDB == "" {
		cfg.WhatsAppDB = DefaultWhatsAppDB
	}
	if cfg.MCPConfig == "" {
		cfg.MCPConfig = DefaultMCPConfig
	}
	if cfg.ProfileDir == "" {
		cfg.ProfileDir = DefaultProfileDir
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
	if c.MCPConfig == "" {
		return errors.New("KITCHENOS_MCP_CONFIG must not be empty")
	}
	if c.ProfileDir == "" {
		return errors.New("KITCHENOS_PROFILE_DIR must not be empty")
	}
	if c.AllowedPhonesFile == "" {
		return errors.New("KITCHENOS_ALLOWED_PHONES_FILE must not be empty")
	}
	return nil
}
