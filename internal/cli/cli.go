package cli

import (
	"fmt"
	"github.com/stubbies/menger/internal/config"
	d "github.com/stubbies/menger/internal/diagnostics"
	"io"
	"log/slog"
	"os"
	"syscall"
)

const help = `menger --help | --version
menger config validate --config FILE`

func Run(args []string, out, errOut io.Writer, version string) int {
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
	if len(args) != 4 || args[0] != "config" || args[1] != "validate" || args[2] != "--config" || args[3] == "" {
		return d.Report(errOut, slog.LevelInfo, "dispatch", d.New(d.Usage, nil))
	}
	cfg, err := load(args[3])
	if err == nil {
		fmt.Fprintln(out, "configuration valid")
	}
	return d.Report(errOut, cfg.Level, "validate", err)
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
