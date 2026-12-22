package benchmark

import (
	"bytes"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Use a fixed answer table independent of either candidate and of the host's
// Unicode implementation. Every input has a fresh unpredictable prefix.
func blindCorpus(t *testing.T, d *Definition) (Dataset, Answers) {
	in, out := t.TempDir(), t.TempDir()
	manifest := datasetManifest{SchemaVersion: 1, ID: "local", Version: "1.0.0"}
	alphabet := "abcdefghijklmnopqrstuvwxyz"
	upper := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	edges := [][2]string{{"ß", "SS"}, {"é", "É"}, {"λ", "Λ"}, {"ñ", "Ñ"}, {"ø", "Ø"}, {"α", "Α"}, {"ü", "Ü"}, {"ς", "Σ"}}
	for i := range 8 {
		var random [24]byte
		rand.Read(random[:])
		var input, expected []byte
		for _, b := range random[:20] {
			input = append(input, alphabet[b%26])
			expected = append(expected, upper[b%26])
		}
		stratum := "ordinary"
		if i >= 4 {
			stratum = "edge"
			for _, b := range random[20:] {
				pair := edges[int(b)%len(edges)]
				input = append(input, pair[0]...)
				expected = append(expected, pair[1]...)
			}
		}
		id := string(rune('a' + i))
		manifest.Cases = append(manifest.Cases, caseRecord{id, stratum, "holdout", digest(input), digest(expected)})
		requireOK(t, os.WriteFile(filepath.Join(in, id+".data"), input, 0600))
		requireOK(t, os.WriteFile(filepath.Join(out, id+".data"), expected, 0600))
	}
	raw := encoded(manifest)
	d.Dataset = Pin{manifest.ID, manifest.Version, digest(raw)}
	ds, answers, e := d.Resolve(bytes.NewReader(raw), in, out)
	requireOK(t, e)
	return ds, answers
}

func TestBlindLocalSample(t *testing.T) {
	if os.Getenv("MENGER_BLIND_SAMPLE") != "once" {
		t.Skip("requires explicit local authorization")
	}
	if os.Getenv("CI") != "" {
		t.Fatal("local only")
	}
	image := os.Getenv("MENGER_TEST_IMAGE")
	cli, e := exec.LookPath("docker")
	requireOK(t, e)
	plans := [2]experiment{setupStudy(t), setupStudy(t)}
	// Freeze all three sources, limits, pricing and the verification rule before
	// making the first draw. Neither comparison receives feedback from the other.
	for i := range plans {
		x := &plans[i]
		freezePrograms(x, cli, image, i == 1)
		x.d.Schedule = Schedule{Split: "holdout", Seed: 101, Repetitions: 2}
		x.d.Limits = Limits{MaxTrials: 32, TimeoutMS: 10000, OutputBytes: 1024}
		x.d.Evaluators = []Pin{{"bytes", "1.0.0", digest([]byte("exact bytes v1"))}}
		x.p.ExecutionPrice = &Charge{"hypothetical", "USD", 2}
		x.p.CheckPrice = &Charge{"hypothetical", "USD", 1}
		if !x.w.Runner.(DockerProfile).available(t.Context()) {
			t.Fatal("isolation unavailable")
		}
	}
	ds, answers := blindCorpus(t, &plans[0].d)
	var sessions [2]*Session
	for i := range plans {
		x := &plans[i]
		x.d.Dataset = ds.pin
		x.w.Data, x.w.Answers = ds, answers
		sessions[i] = x.new(t, "local")
	}
	ctx := t.Context()
	for i, s := range sessions {
		requireOK(t, plans[i].w.Run(ctx, s))
		requireOK(t, s.Seal(ctx))
	}
	for i, s := range sessions {
		if _, e := s.Export(ctx, PublicGrant{"example", "local", ds.pin, true, answers}, &bytes.Buffer{}); e == nil {
			t.Fatal("holdout export allowed")
		}
		result, e := Replay(ctx, plans[i].db, "example", "local", ReplayRequest{})
		requireOK(t, e)
		r := result.Report
		t.Logf("comparison %d, reference %d/16, candidate %d/16, joint %d/16, decision %s", i+1, r.Measured.Reference.Verified, r.Measured.Candidate.Verified, r.Measured.JointlyVerified, r.Decision)
		if r.Measured.Reference.Verified != 16 || r.Measured.Candidate.Verified != 16-i*8 || r.Measured.JointlyVerified != 16-i*8 || r.Measured.Candidate.Unevaluable != 0 || r.Measured.Candidate.Completed != 16 || (i == 1) != (r.Decision == "regressed") {
			t.Fatal("blind acceptance check failed")
		}
	}
}
