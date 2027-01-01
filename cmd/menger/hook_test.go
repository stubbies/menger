package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestPassiveHooks(t *testing.T) {
	home := t.TempDir()
	cfg := home + "/cfg"
	write(t, cfg, "version: 1")
	db, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	p, e := projects.Register(t.Context(), db, t.TempDir(), "demo")
	if e != nil {
		t.Fatal(e)
	}
	bin, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	// A real child delivers a duplicate, a cancellation and a denied action.
	// With set -e any nonzero hook exit would replace the child's exit code.
	script := `set -e
 send() {
 printf '%s\n' "$1" | "$2" hook --config "$3" --project "$4" --run "$MENGER_RUN_ID" --source claude-code
 }
 for i in 1 2; do
 send '{"hook_event_name":"PreToolUse","tool_use_id":"SECRET","tool_input":"SECRET"}' "$@"
 done
 send '{"hook_event_name":"PostToolUseFailure","tool_use_id":"SECRET","is_interrupt":true}' "$@"
 send '{"action":"run","hook_event_name":"PreToolUse","tool_use_id":"denied"}' "$@"
 exit 7`
	cmd := exec.CommandContext(t.Context(), bin, "run", "--config", cfg, "--project", p, "--hooks", "v1", "--label", "demo", "--check-label", "check", "--pass-env", "MENGER_TEST_CLI", "--", "/bin/sh", "-c", script, "sh", bin, cfg, p)
	cmd.Env = []string{"HOME=" + home, "MENGER_TEST_CLI=1", "PATH=/bin:/usr/bin"}
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	var v struct {
		Run  string `json:"run_id"`
		Exit int    `json:"exit_code"`
	}
	if e = cmd.Run(); e == nil || json.Unmarshal(out.Bytes(), &v) != nil || v.Exit != 7 || strings.Contains(diag.String(), "SECRET") {
		t.Fatal(e, out.String(), diag.String())
	}
	events, e := ledger.Inspect(t.Context(), db, p, v.Run)
	if e != nil || len(events) != 6 {
		t.Fatal(e, events)
	}
	for i, k := range []string{"execute.started", "hook.enabled", "hook.started", "hook.cancelled", "hook.gap", "execute.failed"} {
		if events[i].Kind != k || *events[i].StepID != *events[0].StepID || events[i].TaskID != events[0].TaskID {
			t.Fatal(events)
		}
	}
	data, _ := json.Marshal(events)
	if bytes.Contains(data, []byte("SECRET")) {
		t.Fatal("leaked hook content")
	}
	invoke(t, home, 0, "", "", "hook", "--action", "SECRET")
}
