package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/adapters/claude"
	"github.com/stubbies/menger/internal/adapters/codex"
	"github.com/stubbies/menger/internal/adapters/gemini"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
)

func feed(r request, s string) error {
	r.out.(*bytes.Buffer).Reset()
	return capture(r, io.NopCloser(strings.NewReader(s)))
}

func TestAgentStreams(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no client binaries
	for _, tc := range []struct {
		source                    string
		adapter                   adapters.Adapter
		start, good, missing, bad string
	}{
		{"claude-code", claude.Adapter{}, `{"type":"system","subtype":"init","session_id":"SECRET"}
{"type":"assistant","usage":{"input_tokens":999},"text":"SECRET"}
`, `{"type":"result","subtype":"success","is_error":false,"usage":{"input_tokens":5,"cache_creation_input_tokens":2,"cache_read_input_tokens":3,"output_tokens":0}}`, `{"type":"result","subtype":"success","is_error":false,"usage":{"input_tokens":1}}`, `{"type":"result","subtype":"success","is_error":true}`},
		{"gemini", gemini.Adapter{}, `{"type":"init","session_id":"SECRET"}
{"type":"tool_result","status":"error","output":"SECRET"}
{"type":"error","severity":"warning","message":"SECRET"}
`, `{"type":"result","status":"success","stats":{"input_tokens":10,"cached":3,"output_tokens":0}}`, `{"type":"result","status":"success"}`, `{"type":"result","status":"error"}`},
		{"codex", codex.Adapter{}, `{"type":"turn.started"}
`, `{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":3,"output_tokens":0}}`, `{"type":"turn.completed"}`, `{"type":"turn.failed"}`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			d := tc.adapter.Describe()
			if d.Controlled != 0 || !d.Observed.Supports(adapters.Tokens) {
				t.Fatal(d)
			}
			r := setup(t)
			r.flags["source"] = tc.source
			r.flags["artifact"] = "result"
			root, e := projects.Workspace(r.ctx, r.db, r.flags["project"])
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(root+"/result", []byte("ok"), 0600); e != nil {
				t.Fatal(e)
			}
			if e = feed(r, tc.start+tc.good+"\n"); e != nil {
				t.Fatal(e)
			}
			var ref ledger.Ref
			if e = json.Unmarshal(r.out.(*bytes.Buffer).Bytes(), &ref); e != nil {
				t.Fatal(e)
			}
			var input, cached, output int
			if e = r.db.QueryRow("SELECT input,cached,output FROM measurements WHERE source=?", tc.source).Scan(&input, &cached, &output); e != nil || input != 10 || cached != 3 || output != 0 {
				t.Fatal(e, input, cached, output)
			}
			r.flags["run"] = ref.Run
			r.flags["verifier"] = "check"
			r.argv = []string{"/bin/sh", "-c", "test -s result"}
			if e = verify(r); e != nil {
				t.Fatal(e)
			}
			r.flags = map[string]string{"source": tc.source, "task": ref.Task, "project": ref.Project}
			for _, v := range []struct{ end, status string }{
				{tc.missing, "completed"}, {tc.bad, "failed"}, {`{"type":"unknown","data":"SECRET"}`, "incomplete"},
			} {
				e = feed(r, tc.start+v.end+"\n")
				if (e == nil) != (v.status == "completed") || !strings.Contains(r.out.(*bytes.Buffer).String(), v.status) || strings.Contains(r.out.(*bytes.Buffer).String(), "SECRET") {
					t.Fatal(e, r.out)
				}
			}
			h, e := ledger.History(r.ctx, r.db, ref.Project, 0, 10)
			if e != nil || len(h) != 4 || h[0].Verdict != "verified" || h[3].Attempt != 4 || h[3].Task != ref.Task {
				t.Fatal(e, h)
			}
			var unknown bool
			if e = r.db.QueryRow("SELECT input IS NULL AND output IS NULL FROM measurements WHERE run=?", h[1].Run).Scan(&unknown); e != nil || !unknown {
				t.Fatal(e)
			}
			r.flags["source"] = "missing"
			if feed(r, "") == nil {
				t.Fatal("unavailable source")
			}
		})
	}
}

// Simulate the client receiving one independently checked tool response.
func checkedStream(t *testing.T, r request) (ledger.Ref, string) {
	t.Helper()
	ref, e := ledger.StartTool(r.ctx, r.db, r.flags["project"], "demo.1", "mcp-exact-v1")
	if e != nil {
		t.Fatal(e)
	}
	done := ledger.Outcome{Status: "completed", Digest: "test"}
	if e = ledger.Finish(r.ctx, r.db, ref, done); e != nil {
		t.Fatal(e)
	}
	check, _, e := ledger.BeginCheck(r.ctx, r.db, ref.Project, ref.Run, "mcp-exact-v1")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = ledger.EndCheck(r.ctx, r.db, check, done, true); e != nil {
		t.Fatal(e)
	}
	return ref, fmt.Sprintf(`{"type":"turn.started"}
{"type":"item.completed","item":{"type":"mcp_tool_call","server":"menger","tool":"demo","arguments":{"input":"SECRET"},"result":{"structured_content":{"schema_version":1,"steps":[{"index":1,"status":"verified","task_id":"%s","run_id":"%s","step_id":"%s","check_id":"%s"}]}}}}
`, ref.Task, ref.Run, ref.Step, check.Step)
}

func TestCooperativeOverlap(t *testing.T) {
	for _, passiveFirst := range []bool{false, true} {
		r := setup(t)
		ref, prefix := checkedStream(t, r)
		data := prefix + `{"type":"turn.completed","usage":{"input_tokens":10}}` + "\n"
		r.flags["source"] = "codex"
		linked := r
		linked.flags = map[string]string{"project": ref.Project, "link": "mcp", "source": "codex"}
		if passiveFirst && feed(r, data) != nil {
			t.Fatal("passive")
		}
		for range 2 {
			if e := feed(linked, data); e != nil {
				t.Fatal(e)
			}
			var got ledger.Ref
			if json.Unmarshal(r.out.(*bytes.Buffer).Bytes(), &got) != nil || got != ref || strings.Contains(r.out.(*bytes.Buffer).String(), "SECRET") {
				t.Fatal(r.out)
			}
		}
		if !passiveFirst && feed(r, data) != nil {
			t.Fatal("passive")
		}
		for _, change := range []string{
			`"input_tokens":11`, `"input_tokens":null`, `"input_tokens":10,"output_tokens":0`,
			`"input_tokens":10,"cached_input_tokens":1`, `"input_tokens":10,"reasoning_output_tokens":0`,
		} {
			if feed(linked, strings.Replace(data, `"input_tokens":10`, change, 1)) != usage {
				t.Fatal("accepted conflicting usage", change)
			}
		}
		var n, sum int
		if e := r.db.QueryRow("SELECT count(*),sum(input) FROM measurements").Scan(&n, &sum); e != nil || n != 1 || sum != 10 {
			t.Fatal(e, n, sum)
		}
		for _, bad := range []string{turn, strings.Replace(data, ref.Step, "foreign", 1), strings.Replace(data, "demo", "wrong", 1), data + turn, strings.Replace(data, "menger", "other", 1), prefix + "{\"type\":\"turn.failed\"}\n"} {
			if feed(linked, bad) != usage {
				t.Fatal("invalid link accepted", r.out)
			}
		}
		h, e := ledger.History(r.ctx, r.db, ref.Project, 0, 10)
		if e != nil || len(h) != 2 || h[0].Verdict != "verified" {
			t.Fatal(e, h)
		}
		ev, e := ledger.Inspect(r.ctx, r.db, ref.Project, ref.Run)
		if e != nil || len(ev) != 7 || ev[5].Kind != "client.completed" {
			t.Fatal(e, ev)
		}
	}
}

func TestConflictingOverlap(t *testing.T) {
	for _, passiveFirst := range []bool{false, true} {
		r := setup(t)
		ref, prefix := checkedStream(t, r)
		r.flags["source"] = "codex"
		linked := r
		linked.flags = map[string]string{"project": ref.Project, "link": "mcp", "source": "codex"}
		first, second := linked, r
		if passiveFirst {
			first, second = r, linked
		}
		unknown := prefix + `{"type":"turn.completed"}` + "\n"
		zero := prefix + `{"type":"turn.completed","usage":{"input_tokens":0}}` + "\n"
		if e := feed(first, unknown); e != nil {
			t.Fatal(e)
		}
		if e := feed(second, zero); e != usage {
			t.Fatal("missing count replaced with zero", e)
		}
		events, e := ledger.Inspect(r.ctx, r.db, ref.Project, ref.Run)
		if e != nil || events[len(events)-1].Kind == "client.overlap" {
			t.Fatal(e, events)
		}
		if passiveFirst && len(events) != 5 {
			t.Fatal("conflict changed tool history", events)
		}
		if e = feed(linked, unknown); e != nil {
			t.Fatal("matching replay after conflict", e)
		}
		h, e := ledger.History(r.ctx, r.db, ref.Project, 0, 10)
		if e != nil || len(h) != 2 || h[0].Verdict != "verified" {
			t.Fatal(e, h)
		}
		if !passiveFirst {
			events, e = ledger.Inspect(r.ctx, r.db, ref.Project, h[1].Run)
			if e != nil || h[1].Status != "incomplete" || events[len(events)-1].Kind != "client.conflict" {
				t.Fatal(e, h, events)
			}
		}
		var count, known int
		if e = r.db.QueryRow("SELECT count(*),count(input) FROM measurements").Scan(&count, &known); e != nil || count != 1 || known != 0 {
			t.Fatal(e, count, known)
		}
	}
}

type cancellingInput struct {
	*strings.Reader
	cancel context.CancelFunc
}

func (r cancellingInput) Read(p []byte) (int, error) {
	n, e := r.Reader.Read(p)
	if e == io.EOF {
		r.cancel()
	}
	return n, e
}
func (r cancellingInput) Close() error { return nil }

func TestClientCoverage(t *testing.T) {
	for _, linked := range []bool{false, true} {
		for _, status := range []string{"cancelled", "incomplete", "completed"} {
			r := setup(t)
			prefix := "{\"type\":\"turn.started\"}\n"
			if linked {
				_, prefix = checkedStream(t, r)
				r.flags = map[string]string{"project": r.flags["project"], "link": "mcp"}
			}
			r.flags["source"] = "codex"
			ctx, cancel := context.WithCancel(r.ctx)
			r.ctx = ctx
			if status == "incomplete" {
				prefix += "{\"type\":\"unknown\"}\n"
			}
			var in io.ReadCloser = io.NopCloser(strings.NewReader(prefix + "{\"type\":\"turn.completed\"}\n"))
			if status == "cancelled" {
				in = cancellingInput{strings.NewReader(prefix), cancel}
			}
			e := capture(r, in)
			cancel()
			if (e == nil) != (status == "completed") || !strings.Contains(r.out.(*bytes.Buffer).String(), status) {
				t.Fatal(linked, status, e, r.out)
			}
			var missing bool
			if e = r.db.QueryRow("SELECT input IS NULL AND output IS NULL FROM measurements").Scan(&missing); e != nil || !missing {
				t.Fatal(e)
			}
		}
	}
}
