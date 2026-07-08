package mcpclient

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNewRegistryWithConnectorContinuesAfterServerFailure(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: removeTime}))
	goodSession := &fakeSession{
		tools: []*mcp.Tool{{
			Name:        "read_file",
			Description: "Read a file.",
			InputSchema: map[string]any{
				"type": "object",
			},
		}},
	}

	registry := NewRegistryWithConnector(context.Background(), Config{
		Servers: map[string]ServerConfig{
			"bad":  {Command: "bad"},
			"good": {Command: "good"},
		},
	}, logger, func(_ context.Context, serverName string, _ ServerConfig) (Session, error) {
		if serverName == "bad" {
			return nil, errors.New("boom")
		}
		return goodSession, nil
	})

	tools := registry.Tools()
	if len(tools) != 1 {
		t.Fatalf("tools = %d, want 1", len(tools))
	}
	spec := tools[0].Spec()
	if spec.Name != "good__read_file" {
		t.Fatalf("tool name = %q, want good__read_file", spec.Name)
	}
	if !strings.Contains(buf.String(), "msg=mcp.server.connect_failed") || !strings.Contains(buf.String(), "server=bad") {
		t.Fatalf("log = %q, want bad server failure", buf.String())
	}
	if !strings.Contains(buf.String(), "msg=mcp.server.connected") ||
		!strings.Contains(buf.String(), "server=good") ||
		!strings.Contains(buf.String(), "discovered_tools=1") ||
		!strings.Contains(buf.String(), "exposed_tools=1") {
		t.Fatalf("log = %q, want good server startup", buf.String())
	}
}

func TestRegistryCloseClosesSessions(t *testing.T) {
	session := &fakeSession{}
	registry := NewRegistryWithConnector(context.Background(), Config{
		Servers: map[string]ServerConfig{
			"server": {Command: "cmd"},
		},
	}, nil, func(context.Context, string, ServerConfig) (Session, error) {
		return session, nil
	})

	if err := registry.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if !session.closed {
		t.Fatal("session was not closed")
	}
}

type fakeSession struct {
	tools      []*mcp.Tool
	callParams *mcp.CallToolParams
	callResult *mcp.CallToolResult
	callErr    error
	closeErr   error
	closed     bool
}

func (f *fakeSession) ListTools(context.Context, *mcp.ListToolsParams) (*mcp.ListToolsResult, error) {
	return &mcp.ListToolsResult{Tools: f.tools}, nil
}

func (f *fakeSession) CallTool(_ context.Context, params *mcp.CallToolParams) (*mcp.CallToolResult, error) {
	f.callParams = params
	return f.callResult, f.callErr
}

func (f *fakeSession) Close() error {
	f.closed = true
	return f.closeErr
}

func removeTime(_ []string, attr slog.Attr) slog.Attr {
	if attr.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return attr
}
