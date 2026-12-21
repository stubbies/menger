package cli

import (
	"fmt"
	"io"
)

func Run(args []string, out, errOut io.Writer, version string) int {
	if len(args) == 1 {
		switch args[0] {
		case "--help":
			fmt.Fprintln(out, "menger --help | --version")
			return 0
		case "--version":
			fmt.Fprintln(out, version)
			return 0
		}
	}
	fmt.Fprintln(errOut, "usage")
	return 2
}
