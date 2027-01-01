package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/plugins"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

const plugin = `#!/bin/sh
echo started >> launches
echo SECRET >&2
read -r init || exit 1
echo '{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"observed":[],"controlled":["one","two","wait","denied"]}}'
read -r call || exit 0
case "$call" in
 *'"action":"wait"'*) touch waiting; sleep 40 ;;
 *'"action":"two"'*) case "$call" in
  *'"input":"SECRET reply"'*) echo '{"jsonrpc":"2.0","id":"2","result":{"output":"success"}}' ;;
  *) exit 3 ;;
 esac ;;
 *) echo '{"jsonrpc":"2.0","id":"2","result":{"output":"SECRET reply"}}' ;;
esac
`

type fixture struct {
	host                      plugins.Host
	pin, root, policy, access string
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := t.Context()
	db, e := storage.Open(ctx, t.TempDir())
	check(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(ctx, db)
	check(t, e)
	root, dir := t.TempDir(), t.TempDir()
	project, e := projects.Register(ctx, db, root, "demo")
	check(t, e)
	h := plugins.Host{DB: db, Project: project, Dir: dir}
	check(t, os.WriteFile(dir+"/demo", []byte(plugin), 0700))
	check(t, os.WriteFile(dir+"/demo.plugin.json", []byte(`{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"entry_point":"demo","protocol_versions":[1],"observed":[],"controlled":["one","two","wait","denied"]}`), 0600))
	list, e := h.List(ctx)
	check(t, e)
	pin := list[0].Pin
	check(t, h.Enable(ctx, pin, []string{"one", "two", "wait"}))
	policy := fmt.Sprintf(`{"schema_version":1,"project_id":"%s","operations":[
 {"name":"demo","timeout_ms":8000,"steps":[{"pin":"%[2]s","action":"one","expected_output":"SECRET reply"}]},
 {"name":"both","timeout_ms":8000,"steps":[{"pin":"%[2]s","action":"one","expected_output":"SECRET reply"},{"pin":"%[2]s","action":"two","expected_output":"success"}]},
 {"name":"partial","timeout_ms":8000,"steps":[{"pin":"%[2]s","action":"one","expected_output":"SECRET reply"},{"pin":"%[2]s","action":"two","expected_output":"wrong"},{"pin":"%[2]s","action":"one","expected_output":"skipped"}]},
 {"name":"forbidden","timeout_ms":8000,"steps":[{"pin":"%[2]s","action":"one","expected_output":"SECRET reply"},{"pin":"%[2]s","action":"denied","expected_output":"SECRET"}]},
 {"name":"slow","timeout_ms":8000,"steps":[{"pin":"%[2]s","action":"wait","expected_output":"SECRET"}]},
 {"name":"short","timeout_ms":600,"steps":[{"pin":"%[2]s","action":"wait","expected_output":"SECRET"}]}
 ]}`, project, pin)
	f := fixture{h, pin, root, dir + "/policy.json", dir + "/access.json"}
	check(t, os.WriteFile(f.policy, []byte(policy), 0600))
	f.lease(t, time.Now().Add(time.Hour))
	return f
}

func (f fixture) lease(t *testing.T, expires time.Time) {
	t.Helper()
	raw, e := os.ReadFile(f.policy)
	check(t, e)
	access := fmt.Sprintf(`{"schema_version":1,"project_id":"%s","operations_sha256":"%x","expires_at":"%s"}`, f.host.Project, sha256.Sum256(raw), expires.UTC().Format(time.RFC3339Nano))
	check(t, os.WriteFile(f.access, []byte(access), 0600))
}

func (f fixture) client(t *testing.T, remote bool) *client {
	t.Helper()
	path := ""
	if remote {
		path = f.access
	}
	s, e := New(f.host, f.policy, path)
	check(t, e)
	c := connect(t, s)
	c.handshake()
	return c
}

func call(name string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":"work","method":"tools/call","params":{"name":"%s","arguments":{"schema_version":1,"input":"SECRET input"}}}`, name)
}

func schema(t *testing.T, raw json.RawMessage) *js.Schema {
	t.Helper()
	c := js.NewCompiler()
	v, e := js.UnmarshalJSON(bytes.NewReader(raw))
	check(t, e)
	check(t, c.AddResource("urn:menger:schema", v))
	s, e := c.Compile("urn:menger:schema")
	check(t, e)
	return s
}

func TestToolsAndWorkflow(t *testing.T) {
	f := setup(t)
	c := f.client(t, false)
	line := c.rpc(listMsg, `"name":"demo"`)
	if strings.Contains(line, "forbidden") || strings.Contains(line, f.pin) || strings.Contains(line, f.host.Project) {
		t.Fatal(line)
	}
	var list struct {
		Result struct {
			Tools []struct{ InputSchema, OutputSchema json.RawMessage }
		}
	}
	check(t, json.Unmarshal([]byte(line), &list))
	if len(list.Result.Tools) != 5 {
		t.Fatal(line)
	}
	tool := list.Result.Tools[0]
	check(t, schema(t, tool.InputSchema).Validate(map[string]any{"schema_version": 1, "input": "example"}))
	output := schema(t, tool.OutputSchema)
	for _, tc := range []struct {
		name string
		want string
	}{{"demo", "verified"}, {"both", "verified verified"}, {"partial", "verified mismatch skipped"}, {"short", "timed_out"}} {
		line = c.rpc(call(tc.name), `"structuredContent"`)
		var resp struct {
			Result struct {
				StructuredContent json.RawMessage
				IsError           bool
				Content           []struct{ Text string }
			}
		}
		check(t, json.Unmarshal([]byte(line), &resp))
		v, e := js.UnmarshalJSON(bytes.NewReader(resp.Result.StructuredContent))
		check(t, e)
		check(t, output.Validate(v))
		var result struct{ Steps []outcome }
		check(t, json.Unmarshal([]byte(resp.Result.Content[0].Text), &result))
		statuses := []string{}
		for i, s := range result.Steps {
			statuses = append(statuses, s.Status)
			if s.Index != i+1 {
				t.Fatal(line)
			}
			if s.Status == "skipped" {
				continue
			}
			events, e := ledger.Inspect(t.Context(), f.host.DB, f.host.Project, s.Run)
			check(t, e)
			if events[0].TaskID != s.Task || *events[0].StepID != s.Step {
				t.Fatal(line)
			}
			last := events[len(events)-1]
			if s.Status == "verified" && (last.Verdict != "verified" || *last.StepID != s.Check) || s.Status == "mismatch" && last.Verdict != "failed" {
				t.Fatal(last)
			}
		}
		if strings.Join(statuses, " ") != tc.want || resp.Result.IsError != (tc.name == "short" || tc.name == "partial") {
			t.Fatal(tc, line)
		}
	}
}

func TestRejectedCallsNeverStart(t *testing.T) {
	f := setup(t)
	c := f.client(t, false)
	for _, arg := range []string{`"project_id":"other","input":"a"`, `"input":null`, `"input":"a","pin":"SECRET"`, `"input":"` + strings.Repeat("x", maxInput+1) + `"`, `"input":1`} {
		c.rpc(strings.Replace(call("demo"), `"input":"SECRET input"`, arg, 1), "-32602")
	}
	c.rpc(call("missing"), "-32602")
	c.rpc(call("forbidden"), "-32001")
	check(t, f.host.Disable(t.Context(), f.pin))
	c.rpc(listMsg, `"tools":[]`)
	c.rpc(call("demo"), "-32001")
	b, e := os.ReadFile(f.root + "/launches")
	check(t, e)
	history, e := ledger.History(t.Context(), f.host.DB, f.host.Project, 0, 50)
	check(t, e)
	if string(b) != "started\n" || len(history) != 0 {
		t.Fatal("unexpected work", string(b), history)
	}
}

func TestChatGPTAccess(t *testing.T) {
	f := setup(t)
	c := f.client(t, true)
	c.rpc(listMsg, `"name":"both"`)
	c.rpc(call("both"), `"isError":false`)
	c.rpc(call("missing"), "-32602")
	c.rpc(strings.Replace(call("demo"), `"name"`, `"project_id":"other","name"`, 1), "-32602")
	check(t, os.Remove(f.access))
	c.rpc(listMsg, "-32001")
	c.rpc(call("both"), "-32001")
	for _, d := range []time.Duration{-time.Minute, 48 * time.Hour} {
		f.lease(t, time.Now().Add(d))
		if _, e := New(f.host, f.policy, f.access); e != ErrAccess {
			t.Fatal(e)
		}
	}
	f.lease(t, time.Now().Add(time.Hour))
	check(t, os.Chmod(f.access, 0644))
	if _, e := New(f.host, f.policy, f.access); e != ErrAccess {
		t.Fatal(e)
	}
	check(t, os.Chmod(f.access, 0600))
	raw, e := os.ReadFile(f.policy)
	check(t, e)
	check(t, os.WriteFile(f.policy, append(raw, ' '), 0600))
	if _, e := New(f.host, f.policy, f.access); e != ErrAccess {
		t.Fatal(e)
	}
}

func TestCancelDisconnectAndRevoke(t *testing.T) {
	for _, mode := range []string{"cancel", "disconnect", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			c := f.client(t, mode == "revoke")
			c.write(call("slow"))
			limit := time.Now().Add(4 * time.Second)
			for {
				if _, e := os.Stat(f.root + "/waiting"); e == nil {
					break
				}
				if time.Now().After(limit) {
					t.Fatal("no execution")
				}
				time.Sleep(5 * time.Millisecond)
			}
			c.rpc(strings.Replace(call("demo"), "work", "another", 1), "-32000")
			switch mode {
			case "cancel":
				c.write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"work","reason":"SECRET"}}`)
			case "disconnect":
				check(t, c.send.Close())
			case "revoke":
				check(t, os.Remove(f.access))
				c.read("-32001")
			}
			for {
				h, e := ledger.History(t.Context(), f.host.DB, f.host.Project, 0, 10)
				check(t, e)
				if len(h) == 1 && h[0].Status == "cancelled" {
					break
				}
				if time.Now().After(limit) {
					t.Fatal("unfinished execution", h)
				}
				time.Sleep(10 * time.Millisecond)
			}
			if mode == "cancel" {
				c.rpc(`{"jsonrpc":"2.0","id":"ok","method":"ping"}`, `"id":"ok"`)
			}
		})
	}
}

func TestPolicyValidation(t *testing.T) {
	f := setup(t)
	raw, e := os.ReadFile(f.policy)
	check(t, e)
	for _, pair := range [][2]string{{f.host.Project, "foreign"}, {"8000", "300001"}, {"8000", "0"}, {f.pin, "unpinned"}, {"both", "demo"}, {"expected_output", "unknown"}, {"one", "cancel"}, {`"expected_output":"SECRET reply"`, `"expected_output":null`}} {
		check(t, os.WriteFile(f.policy, []byte(strings.Replace(string(raw), pair[0], pair[1], 1)), 0600))
		if _, e := New(f.host, f.policy, ""); e != ErrPolicy {
			t.Fatal(pair, e)
		}
	}
}
