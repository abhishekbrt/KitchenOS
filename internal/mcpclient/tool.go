package mcpclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"kitchenos/internal/agent"
)

type toolAdapter struct {
	serverName  string
	exposedName string
	remoteName  string
	description string
	parameters  map[string]any
	session     Session
}

var _ agent.Tool = (*toolAdapter)(nil)

func newToolAdapter(serverName, exposedName string, tool *mcp.Tool, session Session) *toolAdapter {
	return &toolAdapter{
		serverName:  serverName,
		exposedName: exposedName,
		remoteName:  tool.Name,
		description: tool.Description,
		parameters:  schemaMap(tool.InputSchema),
		session:     session,
	}
}

// ExposedToolName returns the KitchenOS-visible name for an MCP server tool.
func ExposedToolName(serverName, toolName string) string {
	return sanitizeToolName(serverName) + "__" + sanitizeToolName(toolName)
}

func (t *toolAdapter) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        t.exposedName,
		Description: t.description,
		Parameters:  t.parameters,
	}
}

func (t *toolAdapter) Execute(ctx context.Context, req agent.ToolRequest) (agent.ToolResult, error) {
	if t.session == nil {
		return agent.ToolResult{}, fmt.Errorf("mcp session for %s is not connected", t.serverName)
	}
	result, err := t.session.CallTool(ctx, &mcp.CallToolParams{
		Name:      t.remoteName,
		Arguments: req.Call.Arguments,
	})
	if err != nil {
		return agent.ToolResult{}, fmt.Errorf("call mcp tool %s/%s: %w", t.serverName, t.remoteName, err)
	}

	content, err := toolResultContent(result)
	if err != nil {
		return agent.ToolResult{}, err
	}
	if result != nil && result.IsError {
		return agent.ToolResult{
			CallID: req.Call.ID,
			Error:  content,
		}, nil
	}
	return agent.ToolResult{
		CallID:  req.Call.ID,
		Content: content,
	}, nil
}

func schemaMap(schema any) map[string]any {
	if schema == nil {
		return emptyObjectSchema()
	}
	if value, ok := schema.(map[string]any); ok {
		return value
	}

	data, err := json.Marshal(schema)
	if err != nil {
		return emptyObjectSchema()
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil || value == nil {
		return emptyObjectSchema()
	}
	return value
}

func emptyObjectSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": true,
	}
}

func toolResultContent(result *mcp.CallToolResult) (string, error) {
	if result == nil {
		return "", nil
	}

	parts := make([]string, 0, len(result.Content)+1)
	for _, content := range result.Content {
		switch value := content.(type) {
		case *mcp.TextContent:
			parts = append(parts, value.Text)
		default:
			data, err := json.Marshal(value)
			if err != nil {
				return "", fmt.Errorf("marshal mcp content: %w", err)
			}
			parts = append(parts, string(data))
		}
	}

	if len(parts) == 0 && result.StructuredContent != nil {
		data, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return "", fmt.Errorf("marshal mcp structured content: %w", err)
		}
		parts = append(parts, string(data))
	}

	return strings.TrimSpace(strings.Join(parts, "\n")), nil
}

func sanitizeToolName(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '_':
			b.WriteRune(r)
		case r == '-', r == '.', r == ':':
			b.WriteRune('_')
		default:
			b.WriteRune('_')
		}
	}

	name := strings.Trim(b.String(), "_")
	if name == "" {
		return "mcp"
	}
	first, _ := utf8FirstRune(name)
	if !unicode.IsLetter(first) && first != '_' {
		name = "mcp_" + name
	}
	return name
}

func utf8FirstRune(value string) (rune, bool) {
	for _, r := range value {
		return r, true
	}
	return 0, false
}
