package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/plugins"
	"github.com/stubbies/menger/internal/storage"
)

func TestPluginCommands(t *testing.T) {
	home, dir, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	cfg := home + "/config"
	for path, body := range map[string]string{
		cfg:                       "version: 1",
		dir + "/demo.plugin.json": `{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"entry_point":"demo","protocol_versions":[1],"observed":[],"controlled":["build"]}`,
		dir + "/demo": `#!/bin/sh
echo SECRET >&2
read -r init || exit 1
echo '{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"1.0.0"},"observed":[],"controlled":["build"]}}'
read -r call || exit 0
case "$call" in
 *PRIVATE*) echo '{"jsonrpc":"2.0","id":"2","error":{"code":-32003,"message":"SECRET"}}' ;;
 *) echo built > artifact; echo '{"jsonrpc":"2.0","id":"2","result":{"output":"done"}}' ;;
esac
`,
		dir + "/input": "PRIVATE",
	} {
		if e := os.WriteFile(path, []byte(body), 0700); e != nil {
			t.Fatal(e)
		}
	}
	db, e := storage.Open(t.Context(), home)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = storage.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	db.Close()
	call := func(want int, args ...string) string {
		t.Helper()
		var out, diag bytes.Buffer
		n := Run(append(args, "--config", cfg), &out, &diag, "dev", nil)
		if n != want || strings.Contains(out.String()+diag.String(), "SECRET") || strings.Contains(out.String()+diag.String(), "PRIVATE") {
			t.Fatal(n, args, out.String(), diag.String())
		}
		return strings.TrimSpace(out.String())
	}
	p := call(0, "project", "register", "--root", workspace, "--name", "test")
	var list []plugins.Candidate
	if e = json.Unmarshal([]byte(call(0, "plugin", "list", "--dir", dir, "--project", p)), &list); e != nil || len(list) != 1 || list[0].Status != "disabled" {
		t.Fatal(e, list)
	}
	pin := list[0].Pin
	call(2, "plugin", "enable", "--dir", dir, "--pin", pin, "--project", p)
	call(0, "plugin", "enable", "--dir", dir, "--pin", pin, "--project", p, "--grant", "build")
	run := []string{"plugin", "run", "--dir", dir, "--pin", pin, "--project", p, "--action", "build", "--label", "demo", "--check-label", "check"}
	var ref ledger.Ref
	failed := call(1, append(run, "--input", dir+"/input")...)
	if json.Unmarshal([]byte(failed), &ref) != nil || ref.Run == "" || !strings.Contains(call(0, "inspect", "--project", p, "--run", ref.Run), "failed") {
		t.Fatal(failed)
	}
	first := ref.Run
	completed := call(0, append(run, "--artifact", "artifact")...)
	if json.Unmarshal([]byte(completed), &ref) != nil || ref.Run == first || !strings.Contains(completed, `"output":"done"`) {
		t.Fatal(completed)
	}
	if s := call(0, "inspect", "--project", p, "--run", ref.Run); !strings.Contains(s, "completed") || strings.Contains(s, "done") {
		t.Fatal(s)
	}
	call(0, "plugin", "disable", "--project", p, "--pin", pin)
	call(1, run...)
}
