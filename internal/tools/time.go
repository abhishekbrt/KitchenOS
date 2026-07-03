package tools

import (
	"context"
	"encoding/json"
	"time"

	"kitchenos/internal/agent"
)

// CurrentTimeTool returns the server-local current time.
type CurrentTimeTool struct {
	now func() time.Time
}

var _ agent.Tool = (*CurrentTimeTool)(nil)

// NewCurrentTimeTool creates a tool backed by the process clock.
func NewCurrentTimeTool() *CurrentTimeTool {
	return newCurrentTimeTool(time.Now)
}

func newCurrentTimeTool(now func() time.Time) *CurrentTimeTool {
	return &CurrentTimeTool{now: now}
}

// Spec describes the current time function for the model.
func (t *CurrentTimeTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        "current_time",
		Description: "Returns the current server-local date and time.",
		Parameters: map[string]any{
			"type":                 "object",
			"properties":           map[string]any{},
			"additionalProperties": false,
		},
	}
}

// Execute returns the current time as JSON.
func (t *CurrentTimeTool) Execute(_ context.Context, req agent.ToolRequest) (agent.ToolResult, error) {
	now := time.Now
	if t.now != nil {
		now = t.now
	}
	current := now()
	result := currentTimeResult{
		Time:     current.Format(time.RFC3339),
		Timezone: current.Location().String(),
		Unix:     current.Unix(),
	}
	content, err := json.Marshal(result)
	if err != nil {
		return agent.ToolResult{}, err
	}
	return agent.ToolResult{
		CallID:  req.Call.ID,
		Content: string(content),
	}, nil
}

type currentTimeResult struct {
	Time     string `json:"time"`
	Timezone string `json:"timezone"`
	Unix     int64  `json:"unix"`
}
