package cli

import (
	"encoding/json"
	"flag"
	"io"
	"log/slog"
	"os"
	"syscall"

	"github.com/stubbies/menger/internal/benchmark"
	d "github.com/stubbies/menger/internal/diagnostics"
)

// Validation needs no database, execution grant, provider or working project.
func validateBenchmark(args []string, out, diag io.Writer) int {
	level := slog.LevelInfo
	fail := func(err error) int { return d.Report(diag, level, "benchmark", err) }
	if len(args) == 0 || args[0] != "validate" {
		return fail(usage)
	}
	fs := flag.NewFlagSet("benchmark validate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	values := map[string]string{}
	for _, name := range []string{"config", "project", "manifest", "dataset", "inputs", "answers"} {
		fs.Func(name, "", func(value string) error {
			if values[name] != "" || value == "" {
				return usage
			}
			values[name] = value
			return nil
		})
	}
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || len(values) != 6 {
		return fail(usage)
	}
	cfg, e := load(values["config"])
	if e != nil {
		return fail(e)
	}
	level = cfg.Level
	manifest, e := regularFile(values["manifest"])
	if e != nil {
		return fail(e)
	}
	defer manifest.Close()
	def, e := benchmark.ReadDefinition(manifest)
	if e != nil || def.Project != values["project"] {
		return fail(d.New(d.Invalid, e))
	}
	data, e := regularFile(values["dataset"])
	if e != nil {
		return fail(e)
	}
	defer data.Close()
	ds, _, e := def.Resolve(data, values["inputs"], values["answers"])
	if e != nil {
		return fail(d.New(d.Invalid, e))
	}
	plan, e := def.Plan(int64(len(ds.IDs())))
	if e != nil {
		return fail(d.New(d.Invalid, e))
	}
	if e = json.NewEncoder(out).Encode(plan); e != nil {
		return fail(e)
	}
	return 0
}

func regularFile(path string) (*os.File, error) {
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return nil, d.New(d.Permission, e)
	}
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, d.New(d.Permission, e)
	}
	return f, nil
}

func benchmarkReport(r request) error {
	format := r.flags["format"]
	if r.flags["study"] == "" || format != "" && format != "text" && format != "json" {
		return usage
	}
	var request benchmark.ReplayRequest
	if name := r.flags["baseline"]; name != "" {
		baseline, e := benchmark.LoadBaseline(r.ctx, r.db, r.flags["project"], name)
		if e != nil {
			return e
		}
		request.Baseline = &baseline
	}
	result, e := benchmark.Replay(r.ctx, r.db, r.flags["project"], r.flags["study"], request)
	if e != nil {
		return e
	}
	return result.Report.Write(r.ctx, r.out, format)
}
