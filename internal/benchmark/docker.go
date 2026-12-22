package benchmark

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DockerProfile is supplied by the controller, never by a dataset or candidate.
// Image is a trusted, credential-free Linux Python image identified by full ID.
type DockerProfile struct {
	CLI, Socket, Image  string
	Programs, Verifiers map[Pin][]byte
}

type Process struct {
	Status string
	Output []byte
	Exit   int
}

var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (p DockerProfile) approved(s Study) bool {
	if p.Image != "sha256:"+s.Environment.SHA256 {
		return false
	}
	for _, pin := range []Pin{s.Reference, s.Candidate} {
		code := p.Programs[pin]
		if len(code) == 0 || len(code) > maxRecord || digest(code) != pin.SHA256 {
			return false
		}
	}
	return true
}

func (p DockerProfile) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.CLI, append([]string{"--host", "unix://" + p.Socket}, args...)...)
	cmd.Env = []string{"HOME=/nonexistent", "PATH=/usr/bin:/bin"}
	cmd.WaitDelay = time.Second
	return cmd
}

func (p DockerProfile) available(ctx context.Context) bool {
	if !filepath.IsAbs(p.CLI) || !filepath.IsAbs(p.Socket) || !imageID.MatchString(p.Image) {
		return false
	}
	info, e := os.Stat(p.Socket)
	if e != nil || info.Mode()&os.ModeSocket == 0 {
		return false
	}
	raw, e := p.command(ctx, "info", "--format", "{{json .}}").Output()
	var caps struct {
		OSType, CgroupVersion                          string
		MemoryLimit, SwapLimit, CpuCfsQuota, PidsLimit bool
	}
	if e != nil || json.Unmarshal(raw, &caps) != nil || caps.OSType != "linux" || caps.CgroupVersion != "2" || !caps.MemoryLimit || !caps.SwapLimit || !caps.CpuCfsQuota || !caps.PidsLimit {
		return false
	}
	raw, e = p.command(ctx, "image", "inspect", "--format", "{{json .}}", p.Image).Output()
	var img struct {
		ID     string
		Config struct{ Volumes map[string]any }
	}
	return e == nil && json.Unmarshal(raw, &img) == nil && img.ID == p.Image && len(img.Config.Volumes) == 0
}

// Check the effective limits before reading any program. Code is length-framed
// on stdin, followed by the only input visible to that program.
const bootstrapPython = `
import os,sys
def limit(key):
    with open('/sys/fs/cgroup/'+key) as f:
        return f.read().strip()
if (limit('memory.max'),limit('memory.swap.max'),limit('pids.max'),limit('cpu.max')) != ('67108864','0','1','50000 100000'):
    sys.exit(125)
os.environ.clear()
code=sys.stdin.buffer.read(int(sys.argv[1]))
if len(code)!=int(sys.argv[1]): sys.exit(125)
sys.argv=['component']
sys.stdout.buffer.write(b'R')
sys.stdout.buffer.flush()
exec(compile(code,'component','exec'),{'__name__':'__main__'})
`

// A shared budget caps both streams even when stderr is discarded.
type budget struct {
	sync.Mutex
	remaining int64
	overflow  bool
	stop      context.CancelFunc
}
type stream struct {
	b   *budget
	dst io.Writer
}

func (s stream) Write(data []byte) (int, error) {
	s.b.Lock()
	defer s.b.Unlock()
	if int64(len(data)) > s.b.remaining {
		s.b.overflow = true
		s.b.stop()
		return 0, ErrInvalid
	}
	s.b.remaining -= int64(len(data))
	return s.dst.Write(data)
}

func (p DockerProfile) run(parent context.Context, pin Pin, input []byte, limits Limits, verify bool) (out Process) {
	out.Status = "start_failed"
	programs := p.Programs
	if verify {
		programs = p.Verifiers
	}
	code := bytes.Clone(programs[pin])
	if !studyID.MatchString(pin.ID) || pin.Version == "" || len(code) == 0 || len(code) > maxRecord || digest(code) != pin.SHA256 || len(input) > 16<<20 || limits.TimeoutMS < 1 || limits.TimeoutMS > 86400000 || limits.OutputBytes < 1 || limits.OutputBytes > 16<<20 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(limits.TimeoutMS)*time.Millisecond)
	defer cancel()
	defer func() {
		if out.Status == "cleanup_failed" {
			return
		}
		if parent.Err() != nil {
			out = Process{Status: "cancelled"}
		} else if ctx.Err() == context.DeadlineExceeded {
			out = Process{Status: "timed_out"}
		}
	}()
	if !p.available(ctx) {
		return
	}
	name := "menger-" + strings.ToLower(rand.Text())
	raw, e := p.command(ctx, "create", "--name", name, "--pull=never", "-i", "--network=none", "--read-only", "--no-healthcheck", "--log-driver=none",
		"--tmpfs=/work:rw,noexec,nosuid,nodev,size=1m,mode=1777", "--workdir=/work", "--user=65534:65534", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--pids-limit=1", "--cpus=0.5", "--memory=64m", "--memory-swap=64m", "--shm-size=1m", "--ulimit", "core=0", "--ulimit", "nofile=64:64",
		"--entrypoint=python3", p.Image, "-I", "-S", "-B", "-c", bootstrapPython, strconv.Itoa(len(code))).Output()
	id := strings.TrimSpace(string(raw))
	if e != nil || !containerID.MatchString(id) {
		// Creation may have reached the daemon before the client was cancelled.
		if ctx.Err() != nil {
			cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			_ = p.command(cleanup, "rm", "-f", "-v", name).Run()
		}
		return
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if p.command(cleanup, "rm", "-f", "-v", id).Run() != nil {
			out = Process{Status: "cleanup_failed"}
		}
	}()
	cmd := p.command(ctx, "start", "-a", "-i", id)
	cmd.Stdin = io.MultiReader(bytes.NewReader(code), bytes.NewReader(input))
	var stdout bytes.Buffer
	b := &budget{remaining: limits.OutputBytes + 1, stop: cancel}
	cmd.Stdout = stream{b, &stdout}
	cmd.Stderr = stream{b, io.Discard}
	e = cmd.Run()
	if b.overflow {
		return Process{Status: "output_limit"}
	}
	if cmd.ProcessState == nil || stdout.Len() == 0 || stdout.Next(1)[0] != 'R' {
		return
	}
	exit := cmd.ProcessState.ExitCode()
	state, err := p.command(ctx, "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}}", id).Output()
	if err != nil || strings.TrimSpace(string(state)) != "exited "+strconv.Itoa(exit) {
		return Process{Status: "failed"}
	}
	if e != nil && exit != 1 {
		return Process{Status: "failed", Exit: exit}
	}
	return Process{Status: "completed", Output: stdout.Bytes(), Exit: exit}
}

func (p DockerProfile) Execute(ctx context.Context, pin Pin, input []byte, l Limits) Process {
	r := p.run(ctx, pin, input, l, false)
	if r.Exit != 0 {
		r.Status = "failed"
		r.Output = nil
	}
	return r
}

func (p DockerProfile) Verify(ctx context.Context, pin Pin, a Artifact, result []byte, l Limits) Verdict {
	if a.ID == "" || int64(len(result)) != a.Size || digest(result) != a.SHA256 {
		return Verdict{"error", "result_changed"}
	}
	r := p.run(ctx, pin, bytes.Clone(result), l, true)
	switch r.Status {
	case "start_failed":
		return Verdict{"unavailable", "unavailable"}
	case "completed":
		if len(r.Output) != 0 {
			return Verdict{"error", "malformed"}
		}
		return match(r.Exit == 0)
	case "failed":
		return Verdict{"error", "invalid_exit"}
	default:
		return Verdict{"error", r.Status}
	}
}
