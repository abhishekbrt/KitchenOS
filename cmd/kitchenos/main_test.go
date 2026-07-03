package main

import (
	"strings"
	"testing"
)

func TestAppInstructionsUseEmbeddedPrompt(t *testing.T) {
	instructions := appInstructions()
	if instructions == "" {
		t.Fatal("appInstructions() is empty")
	}
	if !strings.Contains(instructions, "Indian household kitchen assistant") {
		t.Fatalf("appInstructions() = %q, want embedded system prompt", instructions)
	}
}
