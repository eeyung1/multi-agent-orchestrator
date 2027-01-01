package agentlog

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestHandlerRedactsAndAllowlists(t *testing.T) {
	var buf bytes.Buffer
	logger := New(&buf, slog.LevelDebug).With("operation", "send", "hidden_attr", "must not appear")
	logger.Info("sent with token=supersecret and Bearer abc123",
		"task_id", "task-1",
		"session_id", "claim-0123456789abcdef0123456789abcdef",
		"prompt", "private prompt text",
		"api_key", "nvapi-secret",
		"exit_code", 1,
		"duration_ms", 42,
	)
	out := buf.String()
	for _, secret := range []string{"supersecret", "abc123", "claim-0123456789abcdef0123456789abcdef", "private prompt text", "nvapi-secret", "must not appear"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log leaked %q: %s", secret, out)
		}
	}
	for _, want := range []string{`"operation":"send"`, `"task_id":"task-1"`, `"exit_code":1`, `"duration_ms":42`, "[REDACTED]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %q: %s", want, out)
		}
	}
}

func TestHandlerKeepsLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	logger := New(&buf, slog.LevelWarn)
	logger.Info("dropped", "operation", "x")
	if buf.Len() != 0 {
		t.Fatalf("info passed a warn handler: %s", buf.String())
	}
	logger.Warn("kept", "operation", "x")
	if !strings.Contains(buf.String(), `"msg":"kept"`) {
		t.Fatalf("warn dropped: %s", buf.String())
	}
}
