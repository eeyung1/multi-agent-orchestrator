// Package agentlog writes structured decision logs through an attribute
// allowlist and the same textual redaction as operator views. It is not a
// universal DLP system: callers must still avoid logging private content.
package agentlog

import (
	"context"
	"io"
	"log/slog"
	"strings"

	"github.com/eeyung1/multi-agent-orchestrator/internal/operations"
)

// allowed is the complete set of attribute keys, lower-case. Anything else is
// dropped at every level, including debug.
var allowed = map[string]bool{
	"operation": true, "outcome": true, "reason_code": true,
	"objective_id": true, "task_id": true, "session_id": true,
	"agent_id": true, "generation": true, "state": true, "phase": true,
	"role": true, "provider": true, "duration_ms": true, "exit_code": true,
	"count": true, "workers": true, "tasks": true,
}

// New returns a JSON logger that redacts messages and allowlisted attributes.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(NewHandler(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})))
}

// NewHandler wraps next with allowlist and redaction.
func NewHandler(next slog.Handler) slog.Handler { return &handler{next: next} }

type handler struct{ next slog.Handler }

func (h *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, operations.RedactText(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if attr, ok := sanitize(a); ok {
			clean.AddAttrs(attr)
		}
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	kept := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if attr, ok := sanitize(a); ok {
			kept = append(kept, attr)
		}
	}
	return &handler{next: h.next.WithAttrs(kept)}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{next: h.next.WithGroup(name)}
}

func sanitize(a slog.Attr) (slog.Attr, bool) {
	key := strings.ToLower(a.Key)
	if !allowed[key] {
		return slog.Attr{}, false
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(key, operations.RedactText(v.String())), true
	case slog.KindInt64, slog.KindUint64, slog.KindDuration, slog.KindBool, slog.KindFloat64:
		return slog.Attr{Key: key, Value: v}, true
	default:
		return slog.String(key, operations.RedactText(v.String())), true
	}
}
