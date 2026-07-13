package logging

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
)

const (
	// FormatText writes human-readable key/value log lines.
	FormatText = "text"
	// FormatJSON writes machine-parseable JSON log lines.
	FormatJSON = "json"
	// IdentifiersRedacted hashes sensitive transport identifiers.
	IdentifiersRedacted = "redacted"
	// IdentifiersRaw leaves sensitive transport identifiers unchanged.
	IdentifiersRaw = "raw"
)

var (
	processRedactionKey     []byte
	processRedactionKeyErr  error
	processRedactionKeyOnce sync.Once
)

// Config controls KitchenOS logger construction.
type Config struct {
	Level        string
	Format       string
	Identifiers  string
	RedactionKey string
}

// New creates a stdout-friendly slog logger.
func New(out io.Writer, cfg Config) (*slog.Logger, error) {
	if out == nil {
		out = io.Discard
	}

	level, err := parseLevel(cfg.Level)
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(cfg.Format))
	if format == "" {
		format = FormatText
	}
	identifiers := strings.ToLower(strings.TrimSpace(cfg.Identifiers))
	if identifiers == "" {
		identifiers = IdentifiersRedacted
	}

	options := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	switch format {
	case FormatText:
		handler = slog.NewTextHandler(out, options)
	case FormatJSON:
		handler = slog.NewJSONHandler(out, options)
	default:
		return nil, fmt.Errorf("unknown log format %q", cfg.Format)
	}

	switch identifiers {
	case IdentifiersRedacted:
		key, err := redactionKey(cfg.RedactionKey)
		if err != nil {
			return nil, err
		}
		handler = redactingHandler{next: handler, key: key}
	case IdentifiersRaw:
	default:
		return nil, fmt.Errorf("unknown log identifier mode %q", cfg.Identifiers)
	}

	return slog.New(handler), nil
}

func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("unknown log level %q", value)
	}
}

type redactingHandler struct {
	next slog.Handler
	key  []byte
}

func (h redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	redacted := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		redacted.AddAttrs(h.redactAttr(attr))
		return true
	})
	return h.next.Handle(ctx, redacted)
}

func (h redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		redacted = append(redacted, h.redactAttr(attr))
	}
	return redactingHandler{next: h.next.WithAttrs(redacted), key: h.key}
}

func (h redactingHandler) WithGroup(name string) slog.Handler {
	return redactingHandler{next: h.next.WithGroup(name), key: h.key}
}

func (h redactingHandler) redactAttr(attr slog.Attr) slog.Attr {
	if attr.Value.Kind() == slog.KindGroup {
		group := attr.Value.Group()
		redacted := make([]slog.Attr, 0, len(group))
		for _, child := range group {
			redacted = append(redacted, h.redactAttr(child))
		}
		return slog.Attr{Key: attr.Key, Value: slog.GroupValue(redacted...)}
	}
	if isSensitiveKey(attr.Key) {
		value := attr.Value.String()
		if value == "" {
			return attr
		}
		return slog.String(attr.Key, redactIdentifier(value, h.key))
	}
	return attr
}

func redactionKey(configured string) ([]byte, error) {
	if configured = strings.TrimSpace(configured); configured != "" {
		return []byte(configured), nil
	}
	processRedactionKeyOnce.Do(func() {
		processRedactionKey = make([]byte, 32)
		if _, err := rand.Read(processRedactionKey); err != nil {
			processRedactionKeyErr = fmt.Errorf("generate log redaction key: %w", err)
		}
	})
	return processRedactionKey, processRedactionKeyErr
}

func redactIdentifier(value string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return "hmac-sha256:" + hex.EncodeToString(mac.Sum(nil))[:12]
}

func isSensitiveKey(key string) bool {
	switch strings.ToLower(key) {
	case "chat_id", "chat_jid", "message_id", "message_src", "phone", "session_id", "update_id", "user_id", "user_phone":
		return true
	default:
		return false
	}
}
