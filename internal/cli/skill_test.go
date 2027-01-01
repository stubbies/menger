package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/plugins"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func TestSkillCommands(t *testing.T) {
	home, dir, dest := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	ctx := t.Context()
	db, e := storage.Open(ctx, home)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	work := t.TempDir()
	p, e := projects.Register(ctx, db, work, "demo")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	write := func(name, body string) {
		t.Helper()
		if e := os.WriteFile(dir+"/"+name, []byte(body), 0700); e != nil {
			t.Fatal(e)
		}
	}
	write("config", "version: 1")
	write("demo.plugin.json", `{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"entry_point":"demo","protocol_versions":[1],"observed":[],"controlled":["check"]}`)
	write("demo", `#!/bin/sh
echo launch >> launches
read -r init || exit 1
echo '{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"observed":[],"controlled":["check"]}}'
read -r work || exit 0
exit 1
`)
	run := func(code int, want string, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		n := Run(append(args, "--config", dir+"/config", "--project", p), &out, &diag, "dev", nil)
		if n != code || !strings.Contains(diag.String(), want) || strings.Contains(diag.String(), "SECRET") || code != 0 && want != "skill_dependency_missing" && out.Len() != 0 {
			t.Fatal(args, n, out.String(), diag.String())
		}
		return strings.TrimSpace(out.String())
	}
	candidates, e := plugins.Discover(ctx, dir)
	if e != nil || len(candidates) != 1 {
		t.Fatal(e)
	}
	pin := candidates[0].Pin
	write("ops", fmt.Sprintf(`{"schema_version":1,"project_id":"%s","operations":[{"name":"review","timeout_ms":1000,"steps":[{"pin":"%s","action":"check","expected_output":"ok"}]}]}`, p, pin))
	const doc = `{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"description":"Demo","instructions":"SECRET","dependencies":[],"required_capabilities":["mcp:review"]}`
	write("record", strings.Replace(doc, `"dependencies":[]`, `"dependencies":[{"schema_version":1,"id":"base","version":"2.1.0"}]`, 1))
	if got := run(1, "skill_dependency_missing", "skill", "register", "--file", dir+"/record"); got != `{"missing_dependency":{"schema_version":1,"id":"base","version":"2.1.0"}}` {
		t.Fatal(got)
	}
	write("record", doc)
	run(0, "", "skill", "register", "--file", dir+"/record")
	if s := run(0, "", "skill", "list"); !strings.Contains(s, "1.0.0") || strings.Contains(s, "SECRET") {
		t.Fatal(s)
	}
	if s := run(0, "", "skill", "resolve", "--id", "demo", "--version", "1.0.0"); !strings.Contains(s, "SECRET") {
		t.Fatal(s)
	}
	write("record", strings.Replace(doc, "SECRET", "changed", 1))
	run(1, "skill_version_conflict", "skill", "register", "--file", dir+"/record")
	run(2, "usage", "skill", "resolve", "--id", "demo", "--version", "latest")
	args := []string{"skill", "generate", "--id", "demo", "--version", "1.0.0", "--target", "codex", "--dir", dir, "--operations", dir + "/ops"}
	run(1, "skill_tool_unavailable", args...)
	run(0, "", "plugin", "enable", "--dir", dir, "--pin", pin, "--grant", "check")
	var preview map[string]string
	if e = json.Unmarshal([]byte(run(0, "", args...)), &preview); e != nil || len(preview) != 2 || !strings.Contains(preview["demo/SKILL.md"], "SECRET") {
		t.Fatal(preview, e)
	}
	if entries, e := os.ReadDir(dest); e != nil || len(entries) != 0 {
		t.Fatal(e, entries)
	}
	run(0, "", append(args, "--dest", dest)...)
	for name, body := range preview {
		if data, e := os.ReadFile(dest + "/" + name); e != nil || string(data) != body {
			t.Fatal(name, e)
		}
	}
	run(0, "", "plugin", "disable", "--pin", pin)
	run(1, "skill_tool_unavailable", args...)
	if data, e := os.ReadFile(work + "/launches"); e != nil || string(data) != "launch\n" {
		t.Fatal(e, string(data))
	}
	run(0, "", "skill", "remove", "--id", "demo", "--version", "1.0.0")
	if s := run(0, "", "skill", "list"); s != "[]" {
		t.Fatal(s)
	}
	run(1, "skill_not_found", "skill", "resolve", "--id", "demo", "--version", "1.0.0")
}
