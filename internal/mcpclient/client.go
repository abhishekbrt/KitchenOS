package mcpclient

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"kitchenos/internal/agent"
)

// Session is the subset of an MCP client session used by KitchenOS tools.
type Session interface {
	ListTools(ctx context.Context, params *mcp.ListToolsParams) (*mcp.ListToolsResult, error)
	CallTool(ctx context.Context, params *mcp.CallToolParams) (*mcp.CallToolResult, error)
	Close() error
}

// Connector connects to a configured MCP server.
type Connector func(ctx context.Context, serverName string, cfg ServerConfig) (Session, error)

// Registry owns MCP sessions and their KitchenOS tool adapters.
type Registry struct {
	sessions []Session
	tools    []agent.Tool
}

// NewRegistry connects to configured MCP servers and exposes their tools.
func NewRegistry(ctx context.Context, cfg Config, logger *log.Logger) *Registry {
	return NewRegistryWithConnector(ctx, cfg, logger, ConnectCommand)
}

// NewRegistryWithConnector creates a registry using connector. It is exported for tests.
func NewRegistryWithConnector(ctx context.Context, cfg Config, logger *log.Logger, connector Connector) *Registry {
	registry := &Registry{}
	if connector == nil {
		return registry
	}

	serverNames := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		serverNames = append(serverNames, name)
	}
	sort.Strings(serverNames)

	usedNames := make(map[string]struct{})
	for _, serverName := range serverNames {
		serverCfg := cfg.Servers[serverName]
		session, err := connector(ctx, serverName, serverCfg)
		if err != nil {
			logf(logger, "mcp server %s connect failed: %v", serverName, err)
			continue
		}

		tools, err := session.ListTools(ctx, nil)
		if err != nil {
			logf(logger, "mcp server %s list tools failed: %v", serverName, err)
			_ = session.Close()
			continue
		}

		registry.sessions = append(registry.sessions, session)
		discoveredTools := 0
		exposedTools := 0
		for _, tool := range tools.Tools {
			if tool == nil || tool.Name == "" {
				continue
			}
			discoveredTools++
			exposedName := ExposedToolName(serverName, tool.Name)
			if _, ok := usedNames[exposedName]; ok {
				logf(logger, "mcp tool %s from server %s skipped because exposed name %s is already used", tool.Name, serverName, exposedName)
				continue
			}
			usedNames[exposedName] = struct{}{}
			registry.tools = append(registry.tools, newToolAdapter(serverName, exposedName, tool, session))
			exposedTools++
		}
		logf(logger, "mcp server %s connected with %d discovered tool(s), %d exposed tool(s)", serverName, discoveredTools, exposedTools)
	}

	return registry
}

// ConnectCommand starts a local stdio MCP server and connects to it.
func ConnectCommand(ctx context.Context, _ string, cfg ServerConfig) (Session, error) {
	if cfg.Command == "" {
		return nil, fmt.Errorf("command is required")
	}

	cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	cmd.Env = os.Environ()
	envKeys := make([]string, 0, len(cfg.Env))
	for key := range cfg.Env {
		envKeys = append(envKeys, key)
	}
	sort.Strings(envKeys)
	for _, key := range envKeys {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", key, cfg.Env[key]))
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "kitchenos", Version: "v1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect mcp command %q: %w", cfg.Command, err)
	}
	return session, nil
}

// Tools returns the MCP tools adapted to agent.Tool.
func (r *Registry) Tools() []agent.Tool {
	if r == nil || len(r.tools) == 0 {
		return nil
	}
	tools := make([]agent.Tool, len(r.tools))
	copy(tools, r.tools)
	return tools
}

// Close closes all connected MCP sessions.
func (r *Registry) Close() error {
	if r == nil {
		return nil
	}
	var closeErr error
	for _, session := range r.sessions {
		if session == nil {
			continue
		}
		if err := session.Close(); err != nil && closeErr == nil {
			closeErr = err
		}
	}
	return closeErr
}

func logf(logger *log.Logger, format string, args ...any) {
	if logger == nil {
		return
	}
	logger.Printf(format, args...)
}
