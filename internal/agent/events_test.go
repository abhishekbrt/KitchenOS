package agent

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLogEventSinkEmit(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: removeTime}))
	sink := NewLogEventSink(logger)

	sink.Emit(context.Background(), RunEvent{
		Type:      EventRunFailed,
		RunID:     "run-1",
		AgentName: "kitchenos",
		Message:   "model failed",
		Error:     "provider down",
		Duration:  1500 * time.Millisecond,
		Metadata: map[string]string{
			"transport":  "whatsapp",
			"message_id": "msg-1",
		},
		Attrs: map[string]any{
			"finish_reason": FinishReasonError,
			"turn":          1,
		},
	})

	got := strings.TrimSpace(buf.String())
	for _, want := range []string{
		`level=ERROR`,
		`msg=agent.run.failed`,
		`event=run_failed`,
		`run_id=run-1`,
		`agent=kitchenos`,
		`detail="model failed"`,
		`error="provider down"`,
		`duration_ms=1500`,
		`message_id=msg-1`,
		`transport=whatsapp`,
		`finish_reason=error`,
		`turn=1`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("log = %q, want substring %q", got, want)
		}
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

func removeTime(_ []string, attr slog.Attr) slog.Attr {
	if attr.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return attr
}
