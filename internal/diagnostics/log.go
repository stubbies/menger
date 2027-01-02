package diagnostics

import (
	"context"
	"io"
	"log/slog"
)

// Report exposes only fixed operation and error codes, never the cause.
func Report(w io.Writer, min slog.Level, op string, err error) int {
	switch op {
	case "provider", "infer", "skill", "mcp", "plugin", "benchmark", "init", "validate", "dispatch", "project", "discover", "run", "verify", "history", "inspect", "reconcile", "observe", "usage", "retries", "operations", "proposals", "export", "purge", "daemon":
	default:
		op = "dispatch"
	}
	code, status := Classify(err)
	level := slog.LevelError
	if err == nil {
		level = slog.LevelDebug
		code = "ok"
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: min, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.MessageKey {
			return slog.Attr{}
		}
		return a
	}})
	slog.New(h).Log(context.Background(), level, "", "operation", op, "code", string(code))
	return status
}
