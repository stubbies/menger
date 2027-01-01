package command

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
)

func TestDescriptor(t *testing.T) {
	var a adapters.Adapter = Adapter{}
	d := a.Describe()
	want := contracts.Component{SchemaVersion: 1, ID: "generic-cli", Version: "1.0.0"}
	if d.Component != want || d.Observed != adapters.Set(adapters.Duration) || d.Controlled != adapters.Set(adapters.Cancel) {
		t.Fatal(d)
	}
}

func TestRun(t *testing.T) {
	dir := t.TempDir()
	// Resolve ordinary Unix programs before removing access to PATH tools.
	find := func(name string) string {
		t.Helper()
		path, e := exec.LookPath(name)
		if e != nil {
			t.Fatal(e)
		}
		return path
	}
	printf, sleep, fail := find("printf"), find("sleep"), find("false")
	t.Setenv("PATH", dir)
	var out bytes.Buffer
	a := Adapter{Dir: dir, Out: &out}
	args := []string{"<%s>", "a b", "", "$HOME", "$(echo no)", "*", "--"}
	o := a.Run(t.Context(), printf, args)
	if o.Status != "completed" || o.Duration == nil || o.Exit == nil || *o.Exit != 0 || out.String() != "<a b><><$HOME><$(echo no)><*><-->" {
		t.Fatal(o, out.String())
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx     context.Context
		program string
		args    []string
		timeout time.Duration
		want    string
	}{
		{t.Context(), filepath.Join(dir, "missing"), nil, 0, "start_failed"},
		{t.Context(), fail, nil, 0, "failed"},
		{t.Context(), sleep, []string{"20"}, 50 * time.Millisecond, "timed_out"},
		{cancelled, sleep, []string{"20"}, 0, "cancelled"},
	} {
		a.Timeout = tc.timeout
		o := a.Run(tc.ctx, tc.program, tc.args)
		if o.Status != tc.want || o.Duration == nil {
			t.Fatal(tc.want, o)
		}
		if tc.want == "failed" {
			if o.Exit == nil || *o.Exit == 0 {
				t.Fatal(o)
			}
		} else if o.Exit != nil {
			t.Fatal("unexpected exit code", o)
		}
	}
}
