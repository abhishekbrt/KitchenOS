package agent

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
)

// LogEventSink writes runner lifecycle events to a standard logger.
type LogEventSink struct {
	logger *slog.Logger
}

var _ EventSink = LogEventSink{}

// NewLogEventSink creates an EventSink backed by logger.
func NewLogEventSink(logger *slog.Logger) LogEventSink {
	return LogEventSink{logger: logger}
}

// Emit writes one structured lifecycle event. A nil logger discards the event.
func (s LogEventSink) Emit(ctx context.Context, event RunEvent) {
	if s.logger == nil {
		return
	}

	attrs := []slog.Attr{
		slog.String("event", string(event.Type)),
		slog.String("run_id", event.RunID),
		slog.String("agent", event.AgentName),
	}
	if event.Message != "" {
		attrs = append(attrs, slog.String("detail", event.Message))
	}
	if event.Error != "" {
		attrs = append(attrs, slog.String("error", event.Error))
	}
	if event.Duration > 0 {
		attrs = append(attrs, slog.Int64("duration_ms", event.Duration.Milliseconds()))
	}

	keys := make([]string, 0, len(event.Metadata))
	for key := range event.Metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if event.Metadata[key] == "" {
			continue
		}
		attrs = append(attrs, slog.String(key, event.Metadata[key]))
	}

	attrKeys := make([]string, 0, len(event.Attrs))
	for key := range event.Attrs {
		attrKeys = append(attrKeys, key)
	}
	sort.Strings(attrKeys)
	for _, key := range attrKeys {
		if key == "" {
			continue
		}
		attrs = append(attrs, anyAttr(key, event.Attrs[key]))
	}

	s.logger.LogAttrs(ctx, eventLogLevel(event), eventLogName(event.Type), attrs...)
}

func eventLogName(eventType EventType) string {
	switch eventType {
	case EventRunStarted:
		return "agent.run.started"
	case EventModelStarted:
		return "agent.model.started"
	case EventModelFinished:
		return "agent.model.finished"
	case EventToolStarted:
		return "agent.tool.started"
	case EventToolFinished:
		return "agent.tool.finished"
	case EventRunFinished:
		return "agent.run.finished"
	case EventRunFailed:
		return "agent.run.failed"
	default:
		return "agent.event"
	}
}

func eventLogLevel(event RunEvent) slog.Level {
	if event.Type == EventRunFailed || event.Error != "" {
		return slog.LevelError
	}
	return slog.LevelInfo
}

func anyAttr(key string, value any) slog.Attr {
	switch typed := value.(type) {
	case bool:
		return slog.Bool(key, typed)
	case int:
		return slog.Int(key, typed)
	case int64:
		return slog.Int64(key, typed)
	case string:
		return slog.String(key, typed)
	case fmt.Stringer:
		return slog.String(key, typed.String())
	default:
		return slog.Any(key, typed)
	}
}
