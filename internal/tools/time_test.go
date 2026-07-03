package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"kitchenos/internal/agent"
)

func TestCurrentTimeToolExecute(t *testing.T) {
	loc := time.FixedZone("IST", 5*60*60+30*60)
	now := time.Date(2026, 7, 3, 10, 15, 30, 0, loc)
	tool := newCurrentTimeTool(func() time.Time { return now })

	result, err := tool.Execute(context.Background(), agent.ToolRequest{
		Call: agent.ToolCall{ID: "call-1", Name: "current_time"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if result.CallID != "call-1" {
		t.Fatalf("CallID = %q, want %q", result.CallID, "call-1")
	}

	var got currentTimeResult
	if err := json.Unmarshal([]byte(result.Content), &got); err != nil {
		t.Fatalf("result content is not JSON: %v", err)
	}
	if got.Time != "2026-07-03T10:15:30+05:30" {
		t.Fatalf("time = %q, want RFC3339 local time", got.Time)
	}
	if got.Timezone != "IST" {
		t.Fatalf("timezone = %q, want IST", got.Timezone)
	}
	if got.Unix != now.Unix() {
		t.Fatalf("unix = %d, want %d", got.Unix, now.Unix())
	}
}

func TestCurrentTimeToolSpec(t *testing.T) {
	tool := NewCurrentTimeTool()
	spec := tool.Spec()
	if spec.Name != "current_time" {
		t.Fatalf("name = %q, want current_time", spec.Name)
	}
	if spec.Description == "" {
		t.Fatal("description is empty")
	}
	if spec.Parameters == nil {
		t.Fatal("parameters are nil")
	}
}

func TestCurrentTimeContextProvider(t *testing.T) {
	loc := time.FixedZone("IST", 5*60*60+30*60)
	now := time.Date(2026, 7, 3, 19, 30, 0, 0, loc)
	provider := newCurrentTimeContextProvider(func() time.Time { return now })

	messages, err := provider.ContextMessages(context.Background(), agent.RunRequest{})
	if err != nil {
		t.Fatalf("ContextMessages() error = %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if messages[0].Role != agent.RoleSystem {
		t.Fatalf("role = %q, want system", messages[0].Role)
	}
	if !strings.Contains(messages[0].Content, "Fri, 03 Jul 2026 19:30:00 +0530") {
		t.Fatalf("content = %q, want current time", messages[0].Content)
	}
	if !strings.Contains(messages[0].Content, "breakfast, lunch, evening snack, or dinner") {
		t.Fatalf("content = %q, want meal timing guidance", messages[0].Content)
	}
}
