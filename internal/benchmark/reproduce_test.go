package benchmark

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Build an entirely synthetic manifest, including two public strata and a
// separate practice split. No private workspace or provider fixture is read.
func corpus(t *testing.T, x *experiment, split string) {
	in, out := t.TempDir(), t.TempDir()
	manifest := datasetManifest{SchemaVersion: 1, ID: "synthetic", Version: "1.0.0"}
	for i, input := range []string{"apple", "MiXeD", "hello world", "", "école", "x\ny\n", "control-7", " control-8 "} {
		id := string(rune('a' + i))
		stratum := "ordinary"
		if i >= 3 {
			stratum = "edge"
		}
		group := "development"
		if i >= 6 {
			group = "holdout"
		}
		data, answer := []byte(input), []byte(strings.ToUpper(input))
		manifest.Cases = append(manifest.Cases, caseRecord{id, stratum, group, digest(data), digest(answer)})
		requireOK(t, os.WriteFile(filepath.Join(in, id+".data"), data, 0600))
		requireOK(t, os.WriteFile(filepath.Join(out, id+".data"), answer, 0600))
	}
	raw := encoded(manifest)
	x.d.Dataset = Pin{manifest.ID, manifest.Version, digest(raw)}
	x.d.Schedule = Schedule{Split: split, Seed: 101, Repetitions: 2}
	x.d.Limits = Limits{MaxTrials: 24, TimeoutMS: 10000, OutputBytes: 1024}
	x.d.Evaluators = []Pin{{"bytes", "1.0.0", digest([]byte("exact bytes v1"))}}
	x.p.ExecutionPrice = &Charge{"hypothetical", "USD", 2}
	x.p.CheckPrice = &Charge{"hypothetical", "USD", 1}
	var e error
	x.w.Data, x.w.Answers, e = x.d.Resolve(bytes.NewReader(raw), in, out)
	requireOK(t, e)
}

func freezePrograms(x *experiment, cli, image string, fault bool) {
	p := DockerProfile{CLI: cli, Socket: os.Getenv("MENGER_TEST_SOCKET"), Image: image, Programs: map[Pin][]byte{}}
	x.d.Reference = program(p.Programs, "import sys; sys.stdout.buffer.write(sys.stdin.buffer.read().decode().upper().encode())")
	source := "import sys; text=sys.stdin.buffer.read().decode(); sys.stdout.buffer.write(''.join(map(str.upper,text)).encode())"
	if fault {
		source = "import sys; sys.stdout.buffer.write(sys.stdin.buffer.read().upper())"
	}
	x.d.Candidate = program(p.Programs, source)
	x.p.Environment.SHA256 = strings.TrimPrefix(image, "sha256:")
	x.w.Runner = p
	x.w.Now = time.Now
}

func reproduce(t *testing.T, live, fault, missing bool, split string) (Report, []byte, Manifest) {
	t.Helper()
	x := setupStudy(t)
	corpus(t, &x, split)
	if missing {
		x.p.CheckPrice = nil
	}
	image := os.Getenv("MENGER_TEST_IMAGE")
	if live {
		if image == "" {
			t.Fatal("missing isolation profile")
		}
		cli, e := exec.LookPath("docker")
		requireOK(t, e)
		freezePrograms(&x, cli, image, fault)
	} else if fault {
		x.f.run = func(p Pin) Process {
			data := []byte(x.f.inputs[len(x.f.inputs)-1])
			if p != x.d.Candidate || !bytes.Contains(data, []byte("é")) {
				data = bytes.ToUpper(data)
			}
			return Process{Status: "completed", Output: data}
		}
	}
	ctx := t.Context()
	s := x.new(t, "synthetic")
	requireOK(t, x.w.Run(ctx, s))
	requireOK(t, s.Seal(ctx))
	result, e := Replay(ctx, x.db, "example", "synthetic", ReplayRequest{})
	requireOK(t, e)
	if split == "holdout" {
		return result.Report, nil, Manifest{}
	}
	var b bytes.Buffer
	m, e := s.Export(ctx, PublicGrant{"example", "synthetic", x.d.Dataset, true, x.w.Answers}, &b)
	requireOK(t, e)
	return result.Report, b.Bytes(), m
}

func TestPublicComparison(t *testing.T) {
	for _, scenario := range []string{"correct", "fault", "missing"} {
		t.Run(scenario, func(t *testing.T) {
			r, data, m := reproduce(t, false, scenario == "fault", scenario == "missing", "development")
			want := map[string]string{"correct": "inconclusive", "fault": "regressed", "missing": "incomplete"}[scenario]
			if r.Decision != want {
				t.Fatal(r.Decision)
			}
			requireOK(t, CheckExport(bytes.NewReader(data), m))
			if root := os.Getenv("MENGER_SYNTHETIC_OUTPUT"); root != "" {
				savePublic(t, root, scenario, data, m)
			}
		})
	}
}

func savePublic(t *testing.T, root, scenario string, data []byte, m Manifest) {
	t.Helper()
	for suffix, blob := range map[string][]byte{".json": data, ".manifest": encoded(m)} {
		f, e := os.OpenFile(filepath.Join(root, scenario+suffix), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		requireOK(t, e)
		requireOK(t, writeAll(t.Context(), f, blob))
		requireOK(t, f.Close())
	}
}

// Only synthetic public evidence crosses this boundary. Use opaque labels so a
// reviewer can derive the outcome without being told which candidate was run.
func TestPublicReviewPacket(t *testing.T) {
	root := os.Getenv("MENGER_REVIEW_OUTPUT")
	if root == "" {
		t.Skip("requires explicit local review directory")
	}
	for i, label := range []string{"A", "B", "C"} {
		_, data, m := reproduce(t, true, i == 0, i == 2, "development")
		requireOK(t, CheckExport(bytes.NewReader(data), m))
		savePublic(t, root, label, data, m)
	}
}

// CI invokes the same check a second time with the deliberate defect enabled.
func TestRequiredComparison(t *testing.T) {
	r, _, _ := reproduce(t, false, os.Getenv("MENGER_SEED_DEFECT") == "1", false, "development")
	if r.Decision == "regressed" {
		t.Fatal("synthetic regression detected")
	}
	if r.Measured.JointlyVerified != 12 || r.Decision != "inconclusive" {
		t.Fatal("incomplete synthetic evidence")
	}
}

func TestDockerReproduction(t *testing.T) {
	if os.Getenv("MENGER_TEST_IMAGE") == "" {
		t.Skip("requires approved Docker image")
	}
	for _, fault := range []bool{false, true} {
		r, data, m := reproduce(t, true, fault, false, "development")
		if r.Measured.Reference.Verified != 12 || (!fault && r.Measured.Candidate.Verified != 12) || (fault && (r.Measured.Candidate.Verified != 10 || r.Decision != "regressed")) {
			t.Fatal("unexpected paired outcome")
		}
		requireOK(t, CheckExport(bytes.NewReader(data), m))
		independent(t, data, m)
		t.Logf("fault=%t joint=%d/12 execution_ns=%d verification_ns=%d", fault, r.Measured.JointlyVerified, r.Measured.Reference.Total.ExecutionNS+r.Measured.Candidate.Total.ExecutionNS, r.Measured.Reference.Total.EvaluationNS+r.Measured.Candidate.Total.EvaluationNS)
	}
	control, _, _ := reproduce(t, true, false, false, "holdout")
	if control.Measured.JointlyVerified != 4 {
		t.Fatal("synthetic holdout control")
	}
}

func independent(t *testing.T, data []byte, m Manifest) {
	dir := t.TempDir()
	path, manifest := filepath.Join(dir, "public.json"), filepath.Join(dir, "trusted.json")
	requireOK(t, os.WriteFile(path, data, 0600))
	requireOK(t, os.WriteFile(manifest, encoded(m), 0600))
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "../../scripts/check-comparison.py", path, manifest)
	if e := cmd.Run(); e != nil {
		t.Fatal("independent comparison failed", e)
	}
}

func BenchmarkReleaseBootstrap(b *testing.B) {
	cases := []cluster{}
	for i := range 6 {
		cases = append(cases, cluster{stratum: string(rune('a' + i/3)), repetitions: 2, success: [2]int{2, 2}, spend: [2]float64{6, 6}, delays: []float64{float64(i)}})
	}
	rules, e := guardrails([]string{"correctness", "cost", "latency", "reliability"}, Margins{})
	requireOK(b, e)
	b.ReportAllocs()
	for b.Loop() {
		for _, r := range rules[1:] {
			_, e := estimate(b.Context(), cases, r)
			requireOK(b, e)
		}
	}
}
