package execution

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHelper(t *testing.T) {
	if os.Getenv("MENGER_HELPER") != "yes" {
		return
	}
	wd, _ := os.Getwd()
	fmt.Fprintln(os.Stdout, wd, os.Args[len(os.Args)-1], os.Getenv("SECRET"))
	fmt.Fprint(os.Stderr, strings.Repeat("x", 200000))
	os.Exit(7)
}

func TestRun(t *testing.T) {
	bin, _ := os.Executable()
	t.Setenv("MENGER_HELPER", "yes")
	t.Setenv("SECRET", "SECRET_MARKER")
	var out, diag bytes.Buffer
	r := Request{Dir: t.TempDir(), Args: []string{bin, "-test.run=^TestHelper$", "--", "$(echo hi)"}, Pass: []string{"MENGER_HELPER"}, Out: &out, Err: &diag}
	o := Run(t.Context(), r)
	if o.Status != "failed" || *o.Exit != 7 || !strings.Contains(out.String(), "$(echo hi)") || !strings.Contains(out.String(), filepath.Base(filepath.Dir(r.Dir))) || strings.Contains(out.String(), "SECRET_MARKER") || diag.Len() != 200000 {
		t.Fatal(o, out.String(), diag.Len())
	}
	for _, args := range [][]string{nil, {"./local"}, {"missing-program-xyz"}} {
		r.Args = args
		if Run(t.Context(), r).Status != "start_failed" {
			t.Fatal(args)
		}
	}
}

func TestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := Request{Dir: t.TempDir(), Args: []string{"/bin/sh", "-c", "trap '' TERM; sleep 40 & wait"}, Timeout: 150 * time.Millisecond}
	if Run(ctx, r).Status != "cancelled" {
		t.Fatal("cancel")
	}
	start := time.Now()
	if o := Run(t.Context(), r); o.Status != "timed_out" || time.Since(start) > 5*time.Second {
		t.Fatal(o)
	}
	r.Args = []string{"/bin/sleep", "30"}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	time.AfterFunc(50*time.Millisecond, cancel)
	if Run(ctx, r).Status != "cancelled" {
		t.Fatal("cooperative")
	}
}
