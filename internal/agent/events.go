package agent

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
)

// LogEventSink writes runner lifecycle events to a standard logger.
type LogEventSink struct {
	logger *log.Logger
}

var _ EventSink = LogEventSink{}

// NewLogEventSink creates an EventSink backed by logger.
func NewLogEventSink(logger *log.Logger) LogEventSink {
	return LogEventSink{logger: logger}
}

// Emit writes one structured lifecycle event. A nil logger discards the event.
func (s LogEventSink) Emit(_ context.Context, event RunEvent) {
	if s.logger == nil {
		return
	}

	fields := []string{
		fmt.Sprintf("type=%s", event.Type),
		fmt.Sprintf("run_id=%s", event.RunID),
		fmt.Sprintf("agent=%s", event.AgentName),
	}
	fields = appendQuotedField(fields, "message", event.Message)
	fields = appendQuotedField(fields, "error", event.Error)

	keys := make([]string, 0, len(event.Metadata))
	for key := range event.Metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fields = appendQuotedField(fields, key, event.Metadata[key])
	}

	s.logger.Printf("agent event %s", strings.Join(fields, " "))
}

func appendQuotedField(fields []string, key, value string) []string {
	if value == "" {
		return fields
	}
	return append(fields, fmt.Sprintf("%s=%s", key, strconv.Quote(value)))
}
