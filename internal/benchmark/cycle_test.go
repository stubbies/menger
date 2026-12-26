package benchmark

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stubbies/menger/internal/accounting"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/report"
)

// Only the trusted toolchain formatter runs here. Input is data, never a
// filename, a command, or code to execute. This test profile is not a
// general sandbox for third-party components.
type formatter struct {
	path, dir                 string
	control, combined, binary Pin
	calls                     int
}

func (f *formatter) approved(s Study) bool {
	return s.Reference == f.control && (s.Candidate == f.control || s.Candidate == f.combined) && s.Environment == f.binary
}
func (f *formatter) ready(ctx context.Context, s Study, p Policy) bool {
	b, err := os.ReadFile(f.path)
	return ctx.Err() == nil && err == nil && digest(b) == f.binary.SHA256 && f.approved(s) && p.Assertion == Bytes
}
func (*formatter) Verify(context.Context, Pin, Artifact, []byte, Limits) Verdict {
	return Verdict{"error", "unavailable"}
}
func (f *formatter) Execute(ctx context.Context, p Pin, in []byte, l Limits) Process {
	flags := [][]string{{"-l"}, {"-d"}}
	if p == f.combined {
		flags = [][]string{{"-l", "-d"}}
	} else if p != f.control {
		return Process{Status: "start_failed"}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(l.TimeoutMS)*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	b := &budget{remaining: l.OutputBytes, stop: cancel}
	for _, args := range flags {
		if f.calls >= 128 || ctx.Err() != nil {
			return Process{Status: "cancelled"}
		}
		f.calls++
		cmd := exec.CommandContext(ctx, f.path, args...)
		cmd.Dir = f.dir
		cmd.Env = []string{"GOMAXPROCS=1"}
		cmd.Stdin = bytes.NewReader(in)
		cmd.Stdout = stream{b, &out}
		cmd.Stderr = stream{b, io.Discard}
		if err := cmd.Run(); err != nil || b.overflow {
			return Process{Status: "failed"}
		}
	}
	return Process{Status: "completed", Output: out.Bytes()}
}

func cycleCharge(t *testing.T, db *sql.DB, ref ledger.Ref) {
	t.Helper()
	var zero int64
	requireOK(t, ledger.Charge(t.Context(), db, ref.Project, ref.Step, accounting.Price{Version: 1, Source: "local", Category: "actual", Currency: "USD", Unit: "step", From: "2000-01-01T00:00:00Z", Until: "2100-01-01T00:00:00Z", Micros: &zero}))
}

// A clean tracked file must produce no list entry and an empty diff.
func cycleTask(t *testing.T, x experiment, p Pin, work string, execute func() Process) (string, time.Duration) {
	t.Helper()
	ctx := t.Context()
	ref, err := ledger.StartMeasured(ctx, x.db, x.d.Project, "", "format", "clean", "observe", p.SHA256, work)
	requireOK(t, err)
	start := time.Now()
	result := execute()
	elapsed := time.Since(start)
	if result.Status != "completed" {
		t.Fatal("format execution failed")
	}
	ms := elapsed.Milliseconds()
	hash := digest(result.Output)
	requireOK(t, ledger.Finish(ctx, x.db, ref, ledger.Outcome{Status: "completed", Digest: hash, Duration: &ms}))
	cycleCharge(t, x.db, ref)
	check, bound, err := ledger.BeginCheck(ctx, x.db, x.d.Project, ref.Run, "empty")
	requireOK(t, err)
	pass := len(result.Output) == 0 && bound == hash
	status := "failed"
	if pass {
		status = "completed"
	}
	verdict, err := ledger.EndCheck(ctx, x.db, check, ledger.Outcome{Status: status}, pass)
	requireOK(t, err)
	if verdict != "verified" {
		t.Fatal("format verification failed")
	}
	cycleCharge(t, x.db, check)
	return ref.Step, elapsed
}

func TestCycleOverhead(t *testing.T) {
	x := setupStudy(t)
	for range 3 {
		start := time.Now()
		_, elapsed := cycleTask(t, x, x.d.Reference, digest([]byte("pilot")), func() Process { return Process{Status: "completed"} })
		t.Logf("synthetic journal and check overhead_us=%d", (time.Since(start) - elapsed).Microseconds())
	}
}

func formatStudy(t *testing.T, x *experiment) *formatter {
	t.Helper()
	path := filepath.Join(runtime.GOROOT(), "bin", "gofmt")
	binary, err := os.ReadFile(path)
	requireOK(t, err)
	pin := func(id, description string) Pin { return Pin{id, "1.0.0", digest([]byte(description))} }
	f := &formatter{path: path, dir: t.TempDir(), binary: Pin{"gofmt", "1.0.0", digest(binary)}}
	f.control = pin("separate", f.binary.SHA256+" gofmt -l ; gofmt -d")
	f.combined = pin("combined", f.binary.SHA256+" gofmt -l -d")
	x.d.ID = "format"
	x.d.Reference, x.d.Candidate = f.control, f.control
	x.d.RequiredMetrics = []string{"correctness", "latency"}
	x.d.Margins = Margins{}
	x.d.Schedule = Schedule{Split: "development", Seed: 71, Repetitions: 2}
	x.d.Limits = Limits{MaxTrials: 24, TimeoutMS: 2000, OutputBytes: 65536}
	x.d.Evaluators = []Pin{pin("clean", "exact empty bytes")}
	x.p = Policy{Environment: f.binary, Configuration: pin("local", "stdin cold single thread"), Pricing: pin("local", "zero provider charges"), Cache: "cold", Assertion: Bytes, ExecutionPrice: &Charge{"actual", "USD", 0}, CheckPrice: &Charge{"actual", "USD", 0}}
	m := datasetManifest{SchemaVersion: 1, ID: "format", Version: "1.0.0"}
	inputs, answers := t.TempDir(), t.TempDir()
	root, e := os.OpenRoot(".")
	requireOK(t, e)
	defer root.Close()
	remaining := maxDataset
	for i, name := range []string{"compare.go", "dataset.go", "estimate.go", "evidence.go", "report.go", "schedule.go"} {
		id := fmt.Sprintf("case%d", i)
		info, e := root.Lstat(name)
		if e != nil || !info.Mode().IsRegular() || info.Size() > maxRecord {
			t.Fatal("invalid source")
		}
		data, e := root.ReadFile(name)
		requireOK(t, e)
		remaining -= len(data)
		if remaining < 0 {
			t.Fatal("source limit")
		}
		m.Cases = append(m.Cases, caseRecord{id, "go", "development", digest(data), digest(nil)})
		requireOK(t, os.WriteFile(filepath.Join(inputs, id+".data"), data, 0600))
		requireOK(t, os.WriteFile(filepath.Join(answers, id+".data"), nil, 0600))
	}
	raw := encoded(m)
	x.d.Dataset = Pin{m.ID, m.Version, digest(raw)}
	x.w.Data, x.w.Answers, err = x.d.Resolve(bytes.NewReader(raw), inputs, answers)
	requireOK(t, err)
	x.w.Runner = f
	x.w.Now = time.Now
	return f
}

func TestSupervisedCycle(t *testing.T) {
	if os.Getenv("MENGER_CYCLE") != "authorized-local-format" {
		t.Skip("requires operator authorization")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 290*time.Second)
	defer cancel()
	x := setupStudy(t)
	f := formatStudy(t, &x)
	p := x.d.Project
	policy := SelectionPolicy{Enabled: true, Control: f.control, Authority: digest([]byte("local-interactive-operator")), Workload: x.d.Dataset.SHA256, Tasks: 12, MaxLossMicros: 0}
	observe := func(pin Pin) (time.Duration, string) {
		var lines strings.Builder
		var total time.Duration
		for range 2 {
			for _, id := range x.w.Data.IDs() {
				input, e := x.w.Data.Input(id)
				requireOK(t, e)
				step, d := cycleTask(t, x, pin, policy.Workload, func() Process { return f.Execute(ctx, pin, input, x.d.Limits) })
				total += d
				fmt.Fprintf(&lines, "%s\t%s\t-\n", step, digest(append([]byte(pin.SHA256), input...)))
			}
		}
		return total, lines.String()
	}
	before, lines := observe(f.control)
	ops, e := report.Operations(ctx, x.db, p, "", "", 1, strings.NewReader(lines))
	requireOK(t, e)
	if len(ops.Repeats) != 6 {
		t.Fatal("repeat coverage")
	}
	snapshot, e := report.Proposals(ctx, x.db, p, "", "", nil)
	requireOK(t, e)
	if snapshot.Usage.Verified != 12 {
		t.Fatal("baseline coverage")
	}
	base := x.new(t, "control")
	requireOK(t, x.w.Run(ctx, base))
	requireOK(t, base.Seal(ctx))
	requireOK(t, PinBaseline(ctx, base, "frozen", ""))
	// The claim is restricted to this clean-file corpus. The fixed oracle
	// requires both observable outputs to be empty, with no writes.
	evidence := digest(encoded([]any{snapshot.Baseline, ops, f.control, f.combined, policy.Workload, "clean bytes only"}))
	plan := encoded(contracts.ProposalPlan{Version: 1, Baseline: snapshot.Baseline, Basis: "USD/actual", Alternatives: []contracts.Alternative{{Hypothesis: "replace_repeated_operation", Variant: f.combined.SHA256, RepeatEvidence: evidence}}})
	g := ExperimentGrant{Project: p, Study: "paired", Baseline: "frozen", Kind: "deterministic", PlanSHA256: digest(plan), Candidate: f.combined, Allocation: Allocation{Budget{24, 60000, 0, "USD/actual"}, 60000, 0}}
	x.d.Candidate = f.combined
	x.new(t, g.Study)
	start := time.Now()
	requireOK(t, RunExperiment(ctx, x.db, x.w, g, plan))
	s, e := OpenSession(ctx, x.db, p, g.Study)
	requireOK(t, e)
	requireOK(t, s.Seal(ctx))
	spent := time.Since(start)
	result, e := EvaluateExperiment(ctx, x.db, p, g.Study)
	requireOK(t, e)
	ci := result.Intervals["latency"]
	if result.Decision != "improved" || result.Measured.JointlyVerified != 12 || ci.High == nil || *ci.High >= 0 {
		t.Fatal("no verified improvement", result.Decision)
	}
	r, e := ProposeSelection(ctx, x.db, p, g.Study, plan, policy)
	requireOK(t, e)
	fmt.Printf("verified_pairs=12 repeat_groups=6 baseline_us=%d experiment_us=%d delta_ns=%.0f low_ns=%.0f high_ns=%.0f calls=%d\n", before.Microseconds(), spent.Microseconds(), *ci.Estimate, *ci.Low, *ci.High, f.calls)
	fmt.Printf("Review %s\nType approve followed by a space and the review digest, or deny.\n", r.ID())
	answer := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(os.Stdin).ReadString('\n'); answer <- strings.TrimSpace(line) }()
	var decision string
	select {
	case decision = <-answer:
	case <-ctx.Done():
		t.Fatal("review expired")
	}
	if decision == "deny" {
		requireOK(t, DecideSelection(ctx, x.db, p, r.ID(), policy.Authority, false, time.Time{}))
		t.Fatal("activation denied")
	}
	if decision != "approve "+r.ID() {
		t.Fatal("no exact approval")
	}
	requireOK(t, DecideSelection(ctx, x.db, p, r.ID(), policy.Authority, true, time.Now().Add(time.Minute)))
	requireOK(t, ActivateSelection(ctx, x.db, p, r.ID(), policy))
	defer func() {
		requireOK(t, RollbackSelection(context.WithoutCancel(ctx), x.db, p, r.ID()))
		selected, active, err := Selected(context.WithoutCancel(ctx), x.db, p, f.control, policy)
		requireOK(t, err)
		if active || selected != f.control {
			t.Fatal("rollback failed")
		}
		fmt.Println("rollback=verified")
	}()
	selected, active, e := Selected(ctx, x.db, p, f.control, policy)
	requireOK(t, e)
	if !active || selected != f.combined {
		t.Fatal("wrong selection")
	}
	after, _ := observe(selected)
	v, e := MonitorSelection(ctx, x.db, p, r.ID())
	requireOK(t, e)
	if v.Observed.Eligible != 12 || v.NetMicros == nil || *v.NetMicros != 0 || v.Decision != "no_gain" {
		t.Fatal("follow-up incomplete")
	}
	fmt.Printf("verified_followup=12 followup_us=%d gross_time_saved_us=%d after_trial_us=%d net_provider_micros=0 calls=%d\n", after.Microseconds(), (before - after).Microseconds(), (before - after - spent).Microseconds(), f.calls)
	if after >= before {
		t.Fatal("follow-up latency regression")
	}
}
