package agent

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

func TestLogEventSinkEmit(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	sink := NewLogEventSink(logger)

	sink.Emit(context.Background(), RunEvent{
		Type:      EventRunFailed,
		RunID:     "run-1",
		AgentName: "kitchenos",
		Message:   "model failed",
		Error:     "provider down",
		Metadata: map[string]string{
			"transport":  "whatsapp",
			"message_id": "msg-1",
		},
	})

	got := strings.TrimSpace(buf.String())
	want := `agent event type=run_failed run_id=run-1 agent=kitchenos message="model failed" error="provider down" message_id="msg-1" transport="whatsapp"`
	if got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
}

func TestLogEventSinkNilLoggerDiscards(t *testing.T) {
	sink := NewLogEventSink(nil)

	sink.Emit(context.Background(), RunEvent{
		Type:      EventRunStarted,
		RunID:     "run-1",
		AgentName: "kitchenos",
		Message:   "started",
	})
}
