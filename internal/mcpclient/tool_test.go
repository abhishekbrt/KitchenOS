package mcpclient

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"kitchenos/internal/agent"
)

func TestExposedToolName(t *testing.T) {
	tests := []struct {
		server string
		tool   string
		want   string
	}{
		{server: "filesystem", tool: "read_file", want: "filesystem__read_file"},
		{server: "my-server", tool: "read.file", want: "my_server__read_file"},
		{server: "123", tool: "call", want: "mcp_123__call"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := ExposedToolName(tt.server, tt.tool)
			if got != tt.want {
				t.Fatalf("ExposedToolName() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestToolAdapterExecute(t *testing.T) {
	session := &fakeSession{
		callResult: &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "file content"}},
		},
	}
	tool := newToolAdapter("filesystem", "filesystem__read_file", &mcp.Tool{
		Name:        "read_file",
		Description: "Read a file.",
		InputSchema: map[string]any{
			"type": "object",
		},
	}, session)

	result, err := tool.Execute(context.Background(), agent.ToolRequest{
		Call: agent.ToolCall{
			ID:   "call-1",
			Name: "filesystem__read_file",
			Arguments: map[string]any{
				"path": "/tmp/test.txt",
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.CallID != "call-1" {
		t.Fatalf("CallID = %q, want call-1", result.CallID)
	}
	if result.Content != "file content" {
		t.Fatalf("Content = %q, want file content", result.Content)
	}
	if session.callParams.Name != "read_file" {
		t.Fatalf("remote tool = %q, want read_file", session.callParams.Name)
	}
	args := session.callParams.Arguments.(map[string]any)
	if args["path"] != "/tmp/test.txt" {
		t.Fatalf("arguments = %#v", args)
	}
}

func TestToolAdapterExecuteMCPErrorResult(t *testing.T) {
	session := &fakeSession{
		callResult: &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "permission denied"}},
		},
	}
	tool := newToolAdapter("filesystem", "filesystem__read_file", &mcp.Tool{Name: "read_file"}, session)

	result, err := tool.Execute(context.Background(), agent.ToolRequest{Call: agent.ToolCall{ID: "call-1"}})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.Error != "permission denied" {
		t.Fatalf("Error = %q, want permission denied", result.Error)
	}
}

func TestToolAdapterExecuteProtocolError(t *testing.T) {
	session := &fakeSession{callErr: errors.New("closed")}
	tool := newToolAdapter("filesystem", "filesystem__read_file", &mcp.Tool{Name: "read_file"}, session)

	_, err := tool.Execute(context.Background(), agent.ToolRequest{})
	if err == nil {
		t.Fatal("Execute() error = nil, want error")
	}
}

func TestToolResultContentStructuredFallback(t *testing.T) {
	content, err := toolResultContent(&mcp.CallToolResult{
		StructuredContent: map[string]any{"ok": true},
	})
	if err != nil {
		t.Fatalf("toolResultContent() error = %v", err)
	}
	if content != `{"ok":true}` {
		t.Fatalf("content = %q, want structured JSON", content)
	}
}
