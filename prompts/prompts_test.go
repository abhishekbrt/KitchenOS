package prompts

import (
	"strings"
	"testing"
)

func TestSystemPrompt(t *testing.T) {
	prompt := SystemPrompt()
	if prompt == "" {
		t.Fatal("SystemPrompt() is empty")
	}
	for _, want := range []string{"Indian household kitchen assistant", "update_food_profile", "Basic staples", "cooked or ate a meal", "current local time"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("SystemPrompt() missing %q: %s", want, prompt)
		}
	}
}

func TestProfileContextPrompt(t *testing.T) {
	prompt := ProfileContextPrompt()
	if prompt == "" {
		t.Fatal("ProfileContextPrompt() is empty")
	}
	for _, want := range []string{"Saved food profile", "Pantry accounting", "Tracked ingredients"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("ProfileContextPrompt() missing %q: %s", want, prompt)
		}
	}
}
