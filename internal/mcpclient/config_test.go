package mcpclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigMissingFileDisablesMCP(t *testing.T) {
	cfg, ok, err := LoadConfig(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if ok {
		t.Fatal("LoadConfig() ok = true, want false")
	}
	if len(cfg.Servers) != 0 {
		t.Fatalf("servers = %#v, want empty", cfg.Servers)
	}
}

func TestLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	data := []byte(`{
		"servers": {
			"filesystem": {
				"command": "npx",
				"args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"],
				"env": {"TOKEN": "secret"}
			}
		}
	}`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, ok, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if !ok {
		t.Fatal("LoadConfig() ok = false, want true")
	}
	server := cfg.Servers["filesystem"]
	if server.Command != "npx" {
		t.Fatalf("command = %q, want npx", server.Command)
	}
	if len(server.Args) != 3 || server.Args[2] != "/tmp" {
		t.Fatalf("args = %#v", server.Args)
	}
	if server.Env["TOKEN"] != "secret" {
		t.Fatalf("env = %#v", server.Env)
	}
}

func TestLoadConfigInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(path, []byte(`{"servers":`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, _, err := LoadConfig(path)
	if err == nil {
		t.Fatal("LoadConfig() error = nil, want error")
	}
}
