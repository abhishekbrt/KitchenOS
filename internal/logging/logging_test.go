package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewRedactsSensitiveIdentifiersByDefault(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(&buf, Config{Level: "debug", Format: FormatText})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	logger.Info("test", "user_phone", "12025550101", "message_id", "msg-1", "tool", "current_time")

	log := buf.String()
	if strings.Contains(log, "12025550101") || strings.Contains(log, "msg-1") {
		t.Fatalf("log contains raw identifier: %s", log)
	}
	if !strings.Contains(log, "user_phone=hmac-sha256:") || !strings.Contains(log, "message_id=hmac-sha256:") {
		t.Fatalf("log missing redacted identifiers: %s", log)
	}
	if !strings.Contains(log, "tool=current_time") {
		t.Fatalf("log redacted non-sensitive field: %s", log)
	}
}

func TestNewRawIdentifierMode(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(&buf, Config{Format: FormatText, Identifiers: IdentifiersRaw})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	logger.Info("test", "user_phone", "12025550101")

	if !strings.Contains(buf.String(), "12025550101") {
		t.Fatalf("log does not contain raw identifier: %s", buf.String())
	}
}

func TestNewUsesConfiguredRedactionKey(t *testing.T) {
	var first bytes.Buffer
	firstLogger, err := New(&first, Config{Format: FormatText, RedactionKey: "stable-test-key"})
	if err != nil {
		t.Fatalf("New() first error = %v", err)
	}
	firstLogger.Info("test", "user_phone", "12025550101")

	var second bytes.Buffer
	secondLogger, err := New(&second, Config{Format: FormatText, RedactionKey: "stable-test-key"})
	if err != nil {
		t.Fatalf("New() second error = %v", err)
	}
	secondLogger.Info("test", "user_phone", "12025550101")

	firstToken := redactedToken(first.String(), "user_phone=")
	secondToken := redactedToken(second.String(), "user_phone=")
	if firstToken == "" || secondToken == "" {
		t.Fatalf("missing redacted tokens: first=%q second=%q", first.String(), second.String())
	}
	if firstToken != secondToken {
		t.Fatalf("redacted tokens differ with configured key: %q != %q", firstToken, secondToken)
	}
}

func TestNewUsesProcessRedactionKeyByDefault(t *testing.T) {
	var first bytes.Buffer
	firstLogger, err := New(&first, Config{Format: FormatText})
	if err != nil {
		t.Fatalf("New() first error = %v", err)
	}
	firstLogger.Info("test", "user_phone", "12025550101")

	var second bytes.Buffer
	secondLogger, err := New(&second, Config{Format: FormatText})
	if err != nil {
		t.Fatalf("New() second error = %v", err)
	}
	secondLogger.Info("test", "user_phone", "12025550101")

	firstToken := redactedToken(first.String(), "user_phone=")
	secondToken := redactedToken(second.String(), "user_phone=")
	if firstToken == "" || secondToken == "" {
		t.Fatalf("missing redacted tokens: first=%q second=%q", first.String(), second.String())
	}
	if firstToken != secondToken {
		t.Fatalf("redacted tokens differ with process key: %q != %q", firstToken, secondToken)
	}
}

func TestNewJSONFormat(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(&buf, Config{Format: FormatJSON})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	logger.Info("test", "component", "agent")

	log := strings.TrimSpace(buf.String())
	if !strings.HasPrefix(log, "{") || !strings.Contains(log, `"component":"agent"`) {
		t.Fatalf("log is not JSON output: %s", log)
	}
}

func TestTelegramIdentifiersAreRedacted(t *testing.T) {
	for _, key := range []string{"user_id", "chat_id", "update_id", "message_id", "session_id"} {
		t.Run(key, func(t *testing.T) {
			var buf bytes.Buffer
			logger, err := New(&buf, Config{RedactionKey: "test-redaction-key"})
			if err != nil {
				t.Fatalf("New() error = %v", err)
			}
			logger.Info("telegram.test", key, "123456789")
			if strings.Contains(buf.String(), "123456789") || !strings.Contains(buf.String(), "hmac-sha256:") {
				t.Fatalf("identifier was not redacted: %q", buf.String())
			}
		})
	}
}

func redactedToken(log, key string) string {
	start := strings.Index(log, key)
	if start < 0 {
		return ""
	}
	value := log[start+len(key):]
	end := strings.IndexAny(value, " \n")
	if end < 0 {
		return value
	}
	return value[:end]
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	tests := []Config{
		{Level: "trace"},
		{Format: "console"},
		{Identifiers: "partial"},
	}

	for _, tt := range tests {
		if _, err := New(&bytes.Buffer{}, tt); err == nil {
			t.Fatalf("New(%#v) error = nil, want error", tt)
		}
	}
}
