package daemon

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/storage"
)

func TestServe(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	db, e := storage.Open(ctx, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = storage.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp("", "md")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, Socket)
	if e = os.WriteFile(path, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if Serve(ctx, db, dir, nil) == nil {
		t.Fatal("unsafe path")
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	old, e := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if e != nil {
		t.Fatal(e)
	}
	old.SetUnlinkOnClose(false)
	old.Close()
	if e = os.Chmod(path, 0600); e != nil {
		t.Fatal(e)
	}
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, db, dir, func() { close(ready) }) }()
	select {
	case <-ready:
	case e := <-done:
		t.Fatal(e)
	case <-time.After(5 * time.Second):
		t.Fatal("startup")
	}
	if Serve(ctx, db, dir, nil) == nil {
		t.Fatal("duplicate")
	}
	for request, want := range map[string]string{`{"op":"status"}`: "ready", `{"op":"history","project_id":"p"}`: "[]", `{"op":"exec"}`: "invalid_request", strings.Repeat("x", 5000): "", "": ""} {
		c, e := net.Dial("unix", path)
		if e != nil {
			t.Fatal(e)
		}
		if request != "" {
			io.WriteString(c, request+"\n")
			b, _ := io.ReadAll(c)
			if !strings.Contains(string(b), want) || want == "" && len(b) > 0 {
				t.Fatal(string(b))
			}
		}
		c.Close()
	}
	cancel()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if e = db.Ping(); e != nil {
		t.Fatal(e)
	}
}
