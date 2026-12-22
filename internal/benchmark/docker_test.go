package benchmark

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func program(m map[Pin][]byte, source string) Pin {
	p := Pin{"demo", "1.0.0", digest([]byte(source))}
	m[p] = []byte(source)
	return p
}

func TestRefuseUnapproved(t *testing.T) {
	p := DockerProfile{Programs: map[Pin][]byte{}}
	pin := program(p.Programs, "pass")
	l := Limits{TimeoutMS: 1000, OutputBytes: 1024}
	if r := p.Execute(t.Context(), pin, nil, l); r.Status != "start_failed" {
		t.Fatal(r)
	}
	p.Programs[pin] = []byte("changed")
	if r := p.Execute(t.Context(), pin, nil, l); r.Status != "start_failed" {
		t.Fatal(r)
	}
	if v := p.Verify(t.Context(), pin, snapshot("a"), []byte("b"), l); v.Reason != "result_changed" {
		t.Fatal(v)
	}
}

func TestDockerProfile(t *testing.T) {
	image := os.Getenv("MENGER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires explicit disposable local Docker profile")
	}
	cli, e := exec.LookPath("docker")
	if e != nil {
		t.Fatal(e)
	}
	p := DockerProfile{CLI: cli, Socket: os.Getenv("MENGER_TEST_SOCKET"), Image: image, Programs: map[Pin][]byte{}, Verifiers: map[Pin][]byte{}}
	if !p.available(t.Context()) {
		t.Fatal("missing controls")
	}
	l := Limits{TimeoutMS: 10000, OutputBytes: 128}
	pin := program(p.Programs, `import os,sys,socket,errno
assert not os.environ
assert not os.path.exists("prior")
open("prior","x").close()
for fn,code in [(lambda: open("/tmp/write","w"),errno.EROFS),(lambda: socket.socket(socket.AF_INET,socket.SOCK_DGRAM).connect(("192.0.2.1",9)),errno.ENETUNREACH),(os.fork,errno.EAGAIN)]:
    try: fn()
    except OSError as e: assert e.errno==code
    else: sys.exit(2)
sys.stdout.buffer.write(sys.stdin.buffer.read())`)
	for range 2 {
		r := p.Execute(t.Context(), pin, []byte("demo"), l)
		if r.Status != "completed" || string(r.Output) != "demo" {
			t.Fatal(r.Status, r.Exit)
		}
	}
	for _, source := range []string{"print('x'*5000)", "import sys; sys.stderr.write('x'*5000)"} {
		if r := p.Execute(t.Context(), program(p.Programs, source), nil, l); r.Status != "output_limit" || len(r.Output) != 0 {
			t.Fatal(r.Status)
		}
	}
	wait := "import time; time.sleep(20)"
	short := l
	short.TimeoutMS = 2000
	if r := p.Execute(t.Context(), program(p.Programs, wait), nil, short); r.Status != "timed_out" {
		t.Fatal(r.Status)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	timer := time.AfterFunc(2*time.Second, cancel)
	defer timer.Stop()
	if r := p.Execute(ctx, program(p.Programs, wait), nil, l); r.Status != "cancelled" {
		t.Fatal(r.Status)
	}
	data := []byte("demo")
	a := snapshot("demo")
	if v := p.Verify(t.Context(), pin, a, data, l); v.Status != "unavailable" {
		t.Fatal(v)
	}
	for _, test := range []struct{ source, reason string }{
		{"import sys; assert sys.stdin.buffer.read()==b'demo'; sys.stderr.write('SECRET')", "matched"},
		{"import sys; sys.exit(1)", "mismatch"},
		{"print('SECRET')", "malformed"},
		{"import sys; sys.exit(3)", "invalid_exit"},
		{`import os,sys,errno
try: os.write(0,b'changed')
except OSError as e: assert e.errno==errno.EBADF
else: sys.exit(3)
assert sys.stdin.buffer.read()==b'demo'`, "matched"},
		{wait, "timed_out"},
	} {
		limits := l
		if test.source == wait {
			limits = short
		}
		v := p.Verify(t.Context(), program(p.Verifiers, test.source), a, data, limits)
		if v.Reason != test.reason || strings.Contains(v.Reason, "SECRET") || string(data) != "demo" {
			t.Fatal(test.reason, v)
		}
	}
}

func TestDockerStudy(t *testing.T) {
	image := os.Getenv("MENGER_TEST_IMAGE")
	if image == "" {
		t.Skip("requires explicit disposable local Docker profile")
	}
	cli, e := exec.LookPath("docker")
	requireOK(t, e)
	p := DockerProfile{CLI: cli, Socket: os.Getenv("MENGER_TEST_SOCKET"), Image: image, Programs: map[Pin][]byte{}, Verifiers: map[Pin][]byte{}}
	x := setupStudy(t)
	x.d.Reference = program(p.Programs, "import sys; sys.stdout.buffer.write(sys.stdin.buffer.read().upper())")
	x.d.Candidate = program(p.Programs, "import sys; sys.stdout.buffer.write(sys.stdin.buffer.read())")
	x.d.Evaluators = []Pin{program(p.Verifiers, "import sys; sys.exit(0 if sys.stdin.buffer.read().isupper() else 1)")}
	x.d.Schedule = Schedule{Split: "holdout", Repetitions: 1}
	x.d.Limits.TimeoutMS = 10000
	x.p.Assertion = "command"
	x.p.Verification = Limits{TimeoutMS: 8000, OutputBytes: 128}
	x.p.Environment.SHA256 = strings.TrimPrefix(image, "sha256:")
	x.w.Data, _, e = x.d.Resolve(bytes.NewReader(fixture(t, "dataset")), "testdata/inputs", "testdata/answers")
	requireOK(t, e)
	x.w.Runner = p
	s := x.new(t, "live")
	requireOK(t, x.w.Run(t.Context(), s))
	requireOK(t, s.Seal(t.Context()))
	requireOK(t, PinBaseline(t.Context(), s, "live-base", ""))
	c, e := Summarize(s)
	requireOK(t, e)
	if c.Measured.Reference.Verified != 1 || c.Measured.Candidate.Failures != 1 || c.Measured.Candidate.Completed != 1 || c.Measured.Candidate.Unevaluable != 0 {
		t.Fatal(c)
	}
}
