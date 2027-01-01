package hooks

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestNativeHooks(t *testing.T) {
	for _, tc := range []struct{ source, fields, want string }{
		{"codex", `"hook_event_name":"PreToolUse"`, "started"},
		{"codex", `"hook_event_name":"PostToolUse"`, "completed"},
		{"claude-code", `"hook_event_name":"PostToolUseFailure"`, "failed"},
		{"claude-code", `"hook_event_name":"PostToolUseFailure","is_interrupt":true`, "cancelled"},
		{"codex", `"hook_event_name":"PostToolUseFailure"`, ""},
		{"codex", `"hook_event_name":"PreToolUse","action":"run"`, ""},
		{"claude-code", `"hook_event_name":"PreToolUse","tool_use_id":"other"`, ""},
		{"claude-code", `"hook_event_name":"PreToolUse","junk":"` + strings.Repeat("x", MaxBytes) + `"`, ""},
		{"gemini", `"hook_event_name":"PreToolUse"`, ""},
		{"codex", "broken", ""},
	} {
		in := strings.NewReader(`{"tool_use_id":"call_1","tool_input":{"text":"SECRET"},` + tc.fields + `}`)
		v, e := Read(t.Context(), in, tc.source)
		if (e == nil) != (tc.want != "") || v.Kind != tc.want || (e == nil && v.Call != "call_1") {
			t.Fatal(v, e)
		}
	}
}
func TestHookDeadline(t *testing.T) {
	in, out := io.Pipe()
	defer out.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, e := Read(ctx, in, "codex"); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
}
func BenchmarkDecode(b *testing.B) {
	data := []byte(`{"tool_use_id":"call_1","hook_event_name":"PostToolUse","tool_response":"SECRET"}`)
	for b.Loop() {
		if _, e := Decode("codex", data); e != nil {
			b.Fatal(e)
		}
	}
}
