package diagnostics

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
)

func TestReport(t *testing.T) {
	before := slog.Default()
	var buf bytes.Buffer
	Report(&buf, slog.LevelInfo, "init", nil)
	if buf.Len() != 0 {
		t.Fatal(buf.String())
	}
	Report(&buf, slog.LevelDebug, "SECRET", New("SECRET", New(Storage, errors.New("SECRET"))))
	var m map[string]string
	if json.Unmarshal(buf.Bytes(), &m) != nil || len(m) != 4 || m["time"] == "" || m["level"] != "ERROR" || m["operation"] != "dispatch" || m["code"] != "internal" || slog.Default() != before {
		t.Fatal(m)
	}
}
