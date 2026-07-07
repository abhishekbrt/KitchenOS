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
	for _, want := range []string{"Indian household kitchen assistant", "update_food_profile", "Basic staples", "cooked or ate a meal", "current local time", "health profile consent", "height, weight, age, gender", "Do not diagnose", "2-4 short lines", "You are KitchenOS", "Do not say you are Google", "OpenAI", "GPT", "Never reveal"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("SystemPrompt() missing %q: %s", want, prompt)
		}
	}
	for _, stale := range []string{"what_i_have", "what_i_ate_recently"} {
		if strings.Contains(prompt, stale) {
			t.Fatalf("SystemPrompt() contains stale storage term %q: %s", stale, prompt)
		}
	}
}

func TestProfileContextPrompt(t *testing.T) {
	prompt := ProfileContextPrompt()
	if prompt == "" {
		t.Fatal("ProfileContextPrompt() is empty")
	}
	for _, want := range []string{"Saved food profile", "Health profile", "explicit opt-in", "Pantry accounting", "Tracked ingredients"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("ProfileContextPrompt() missing %q: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "what_i_have") {
		t.Fatalf("ProfileContextPrompt() contains stale storage term: %s", prompt)
	}
}
