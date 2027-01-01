package plugins

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/projects"
	"github.com/stubbies/menger/internal/storage"
)

func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func write(t testing.TB, path, body string) {
	t.Helper()
	must(t, os.WriteFile(path, []byte(body), 0700))
}

func TestDiscovery(t *testing.T) {
	dir := t.TempDir()
	if _, e := Discover(t.Context(), dir+"/missing"); e != ErrInvalid {
		t.Fatal(e)
	}
	write(t, dir+"/demo", "#!/bin/sh\ntouch "+dir+"/unexpected")
	write(t, dir+"/z.plugin.json", manifest)
	other := strings.Replace(strings.Replace(manifest, "2.0.0", "1.0.0", 1), "[1]", "[3]", 1)
	write(t, dir+"/a.plugin.json", other)
	for range 2 {
		list, e := Discover(t.Context(), dir)
		must(t, e)
		if len(list) != 2 || list[0].Status != "incompatible" || list[1].Status != "disabled" || list[0].Pin == list[1].Pin {
			t.Fatal(list)
		}
	}
	entries, e := os.ReadDir(dir)
	must(t, e)
	if len(entries) != 3 {
		t.Fatal("discovery changed directory")
	}
	for _, bad := range []string{manifest, "{", strings.Repeat(" ", maxFrame) + manifest, strings.Replace(other, `"entry_point":"demo"`, `"entry_point":"../demo"`, 1)} {
		write(t, dir+"/a.plugin.json", bad)
		if _, e := Discover(t.Context(), dir); e != ErrInvalid {
			t.Fatal(e)
		}
	}
	must(t, os.Remove(dir+"/a.plugin.json"))
	must(t, os.Remove(dir+"/demo"))
	must(t, os.Symlink("/bin/sh", dir+"/demo"))
	if _, e := Discover(t.Context(), dir); e != ErrInvalid {
		t.Fatal("symlink followed")
	}
	must(t, os.Remove(dir+"/demo"))
	must(t, syscall.Mkfifo(dir+"/demo", 0600))
	if _, e := Discover(t.Context(), dir); e != ErrInvalid {
		t.Fatal("accepted FIFO")
	}
}

func fixture(t testing.TB) (Host, string) {
	t.Helper()
	db, e := storage.Open(t.Context(), t.TempDir())
	must(t, e)
	t.Cleanup(func() { db.Close() })
	_, e = storage.Migrate(t.Context(), db)
	must(t, e)
	workspace := t.TempDir()
	id, e := projects.Register(t.Context(), db, workspace, "demo")
	must(t, e)
	return Host{db, id, t.TempDir()}, workspace
}

const script = `#!/bin/sh
set -eu
echo SECRET >&2
test -z "${PLUGIN_TEST_SECRET-}"
echo start >> starts
IFS= read -r line
test "$line" = '{"jsonrpc":"2.0","id":"1","method":"initialize","params":{"protocol_versions":[1]}}'
echo '` + hello + `'
IFS= read -r line || exit 0
case "$line" in
 *'"id":"2","method":"invoke"'*'"action":"echo"'*) ;;
 *) exit 2 ;;
esac
echo invoked >> calls
`

func install(t testing.TB, h Host, body string) string {
	t.Helper()
	write(t, h.Dir+"/demo.plugin.json", manifest)
	write(t, h.Dir+"/demo", body)
	list, e := h.List(t.Context())
	must(t, e)
	if len(list) != 1 {
		t.Fatal(list)
	}
	return list[0].Pin
}

func TestLifecycle(t *testing.T) {
	t.Setenv("PLUGIN_TEST_SECRET", "SECRET")
	h, root := fixture(t)
	ctx := t.Context()
	pin := install(t, h, script+"echo '"+success+"'")
	if _, e := h.Invoke(ctx, pin, "echo", ""); e != ErrDenied {
		t.Fatal(e)
	}
	if e := h.Enable(ctx, pin, []string{"unsupported"}); e != ErrDenied {
		t.Fatal(e)
	}
	if _, e := os.Stat(root + "/starts"); !os.IsNotExist(e) {
		t.Fatal("started without permission")
	}
	must(t, h.Enable(ctx, pin, []string{"echo"}))
	list, e := h.List(ctx)
	must(t, e)
	if list[0].Status != "available" {
		t.Fatal(list)
	}
	other := h
	other.Project, e = projects.Register(ctx, h.DB, t.TempDir(), "other")
	must(t, e)
	if _, e = other.Invoke(ctx, pin, "echo", ""); e != ErrDenied {
		t.Fatal(e)
	}
	for _, a := range []string{"cancel", "extra", "unsupported"} {
		if _, e = h.Invoke(ctx, pin, a, ""); e != ErrDenied {
			t.Fatal(e)
		}
	}
	starts, e := os.ReadFile(root + "/starts")
	must(t, e)
	if string(starts) != "start\n" {
		t.Fatal("unexpected launch", string(starts))
	}
	for range 2 {
		v, e := h.Invoke(ctx, pin, "echo", "input")
		must(t, e)
		if *v.Output != "ok" || v.Duration != nil || v.Tokens == nil || *v.Tokens != 0 {
			t.Fatal(v)
		}
	}
	replacement := h
	replacement.Dir = t.TempDir()
	bad := install(t, replacement, strings.Replace(script, "2.0.0", "3.0.0", 1))
	if e = h.Enable(ctx, "unknown", []string{"echo"}); e != ErrDenied {
		t.Fatal(e)
	}
	if e = replacement.Enable(ctx, bad, []string{"echo"}); e != ErrIncompatible {
		t.Fatal(e)
	}
	_, e = h.Invoke(ctx, pin, "echo", "")
	must(t, e)
	next := install(t, replacement, script+`echo '{"jsonrpc":"2.0","id":"2","result":{"output":"new"}}'`)
	must(t, replacement.Enable(ctx, next, []string{"echo"}))
	if _, e = h.Invoke(ctx, pin, "echo", ""); e != ErrDenied {
		t.Fatal(e)
	}
	v, e := replacement.Invoke(ctx, next, "echo", "")
	must(t, e)
	if *v.Output != "new" || v.Tokens != nil {
		t.Fatal(v)
	}
	write(t, replacement.Dir+"/demo", "#!/bin/sh\ntouch bad")
	if _, e = replacement.Invoke(ctx, next, "echo", ""); e != ErrDenied {
		t.Fatal(e)
	}
	if _, e = os.Stat(root + "/bad"); !os.IsNotExist(e) {
		t.Fatal("launched changed executable")
	}
	must(t, replacement.Disable(ctx, next))
	if e = replacement.Disable(ctx, next); e != ErrDenied {
		t.Fatal(e)
	}
	must(t, h.Enable(ctx, pin, []string{"echo"}))
	must(t, h.Disable(ctx, pin))
	if _, e = h.Invoke(ctx, pin, "echo", ""); e != ErrDenied {
		t.Fatal(e)
	}
	must(t, h.Enable(ctx, pin, []string{"echo"}))
	counts, e := ledger.Purge(ctx, h.DB, h.Project, h.Project)
	must(t, e)
	if counts["plugin_grants"] != 1 {
		t.Fatal(counts)
	}
	list, e = h.List(ctx)
	must(t, e)
	if list[0].Status != "disabled" {
		t.Fatal(list)
	}
}

func TestProcessFailures(t *testing.T) {
	h, _ := fixture(t)
	for _, body := range []string{"exit 7", "echo SECRET", "echo '" + success + "'; echo unexpected", "echo '" + success + "'; exit 2", "echo '" + success + "'; sleep 30", "sleep 30"} {
		pin := install(t, h, script+body)
		must(t, h.Enable(t.Context(), pin, []string{"echo"}))
		ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
		v, e := h.Invoke(ctx, pin, "echo", "")
		stop()
		if e == nil || strings.Contains(e.Error(), "SECRET") || v.Output != nil {
			t.Fatal(body, v, e)
		}
		if strings.Contains(body, "sleep") && e != context.DeadlineExceeded {
			t.Fatal(e)
		}
	}
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(path); e == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("missing signal")
}

func TestCancelAndRevoke(t *testing.T) {
	h, root := fixture(t)
	pin := install(t, h, script+`IFS= read -r line
test "$line" = '{"jsonrpc":"2.0","method":"cancel","params":{"id":"2"}}'
touch cancelled
`)
	must(t, h.Enable(t.Context(), pin, []string{"echo", "cancel"}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, e := h.Invoke(ctx, pin, "echo", ""); done <- e }()
	waitFile(t, root+"/calls")
	cancel()
	if e := <-done; e != context.Canceled {
		t.Fatal(e)
	}
	waitFile(t, root+"/cancelled")

	pin = install(t, h, strings.Replace(script, "echo '"+hello+"'", `if test -f pause; then touch ready; while ! test -f resume; do sleep 0.01; done; fi
echo '`+hello+`'`, 1))
	must(t, h.Enable(t.Context(), pin, []string{"echo"}))
	write(t, root+"/pause", "")
	go func() { _, e := h.Invoke(t.Context(), pin, "echo", ""); done <- e }()
	waitFile(t, root+"/ready")
	must(t, h.Disable(t.Context(), pin))
	write(t, root+"/resume", "")
	if e := <-done; e != ErrDenied {
		t.Fatal(e)
	}
	calls, e := os.ReadFile(root + "/calls")
	must(t, e)
	if string(calls) != "invoked\n" {
		t.Fatal("revoked action dispatched")
	}
}

func BenchmarkInvoke(b *testing.B) {
	h, _ := fixture(b)
	pin := install(b, h, script+"echo '"+success+"'")
	must(b, h.Enable(b.Context(), pin, []string{"echo"}))
	for b.Loop() {
		_, e := h.Invoke(b.Context(), pin, "echo", "sample")
		must(b, e)
	}
}

func TestProbeDriftAndRestart(t *testing.T) {
	h, root := fixture(t)
	ctx := t.Context()
	pin := install(t, h, script+`if test ! -f crashed; then touch crashed; exit 7; fi
echo '`+success+`'`)
	must(t, h.Enable(ctx, pin, []string{"echo"}))
	if _, e := h.Invoke(ctx, pin, "echo", ""); e == nil {
		t.Fatal("crash accepted")
	}
	replacement := h
	replacement.Dir = t.TempDir()
	body := strings.Replace(script, "echo start >> starts", `touch probing
while ! test -f resume; do sleep 0.01; done`, 1)
	next := install(t, replacement, body)
	done := make(chan error, 1)
	go func() { done <- replacement.Enable(ctx, next, []string{"echo"}) }()
	waitFile(t, root+"/probing")
	write(t, replacement.Dir+"/demo", body+"\n")
	write(t, root+"/resume", "")
	if e := <-done; e != ErrDenied {
		t.Fatal("changed probe accepted", e)
	}
	if _, e := h.Invoke(ctx, pin, "echo", ""); e != nil {
		t.Fatal("previous selection lost", e)
	}

	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, e := h.Invoke(cancelled, pin, "echo", ""); e != context.Canceled {
		t.Fatal(e)
	}
}

func TestStartupTimeoutAndPinRecheck(t *testing.T) {
	h, root := fixture(t)
	pin := install(t, h, "#!/bin/sh\nsleep 30")
	ctx, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer stop()
	if e := h.Enable(ctx, pin, []string{"echo"}); e != context.DeadlineExceeded {
		t.Fatal(e)
	}
	items, e := h.List(t.Context())
	must(t, e)
	if items[0].Status != "disabled" {
		t.Fatal("failed probe enabled")
	}
	write(t, h.Dir+"/demo", "#!/bin/sh\ntouch bad")
	if _, e = items[0].run(t.Context(), h.Dir, root, nil); e != ErrInvalid {
		t.Fatal(e)
	}
	if _, e = os.Stat(root + "/bad"); !os.IsNotExist(e) {
		t.Fatal("changed executable ran")
	}
}

func BenchmarkDiscover(b *testing.B) {
	h, _ := fixture(b)
	install(b, h, script+"echo '"+success+"'")
	for b.Loop() {
		_, e := Discover(b.Context(), h.Dir)
		must(b, e)
	}
}

func TestCallerGrantRecheckedAfterInitialization(t *testing.T) {
	h, root := fixture(t)
	pin := install(t, h, script+"echo '"+success+"'")
	must(t, h.Enable(t.Context(), pin, []string{"echo"}))
	checks := 0
	_, e := h.InvokeGuarded(t.Context(), pin, "echo", "", func() bool {
		checks++
		return checks == 1
	})
	if e != ErrDenied || checks != 2 {
		t.Fatal(e, checks)
	}
	if _, e = os.Stat(root + "/calls"); !os.IsNotExist(e) {
		t.Fatal("action invoked after caller grant revoked")
	}
}
