package mcpclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Config describes local MCP servers KitchenOS should connect to.
type Config struct {
	Servers map[string]ServerConfig `json:"servers"`
}

// ServerConfig describes one local stdio MCP server.
type ServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// LoadConfig reads an MCP config file. A missing file disables MCP without error.
func LoadConfig(path string) (Config, bool, error) {
	if path == "" {
		return Config{}, false, errors.New("mcp config path is empty")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, false, nil
		}
		return Config{}, false, fmt.Errorf("read mcp config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("parse mcp config: %w", err)
	}
	if cfg.Servers == nil {
		cfg.Servers = map[string]ServerConfig{}
	}
	return cfg, true, nil
}
