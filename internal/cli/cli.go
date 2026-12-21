package cli

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"syscall"

	"github.com/stubbies/menger/internal/config"
	d "github.com/stubbies/menger/internal/diagnostics"
)

const help = `menger --help | --version
menger config validate --config FILE
menger init --config FILE`

func Run(args []string, out, errOut io.Writer, version string, initialize func() (int, error)) int {
	if len(args) == 1 {
		switch args[0] {
		case "--help":
			fmt.Fprintln(out, help)
			return 0
		case "--version":
			fmt.Fprintln(out, version)
			return 0
		}
	}
	if len(args) > 0 {
		if spec, ok := commands[args[0]]; ok {
			return execute(spec, args, out, errOut)
		}
	}
	op := "dispatch"
	switch {
	case len(args) == 4 && args[0] == "config" && args[1] == "validate":
		op = "validate"
	case len(args) == 3 && args[0] == "init":
		op = "init"
	}
	if op == "dispatch" || args[len(args)-2] != "--config" || args[len(args)-1] == "" {
		return d.Report(errOut, slog.LevelInfo, "dispatch", d.New(d.Usage, nil))
	}
	cfg, err := load(args[len(args)-1])
	if err == nil {
		if op == "init" {
			var rev int
			rev, err = initialize()
			if err == nil {
				fmt.Fprintf(out, "schema revision %d\n", rev)
			}
		} else {
			fmt.Fprintln(out, "configuration valid")
		}
	}
	return d.Report(errOut, cfg.Level, op, err)
}

func load(path string) (config.Settings, error) {
	// Nonblocking open prevents a FIFO from hanging validation.
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return config.Settings{}, d.New(d.Permission, e)
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return config.Settings{}, d.New(d.Permission, e)
	}
	return config.Decode(f)
}
