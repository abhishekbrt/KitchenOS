// Package prompts exposes embedded application prompts.
package prompts

import (
	_ "embed"
	"strings"
)

//go:embed system.md
var systemPrompt string

//go:embed profile_context.md
var profileContextPrompt string

// SystemPrompt returns the main KitchenOS system prompt.
func SystemPrompt() string {
	return strings.TrimSpace(systemPrompt)
}

// ProfileContextPrompt returns guidance prepended to profile context.
func ProfileContextPrompt() string {
	return strings.TrimSpace(profileContextPrompt)
}
