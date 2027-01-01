package cli

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	d "github.com/stubbies/menger/internal/diagnostics"
	"github.com/stubbies/menger/internal/mcp"
)

var mcpCommands = map[string]command{
	"serve":   {"project dir operations", true, false, serveMCP},
	"chatgpt": {"project dir operations access", true, false, serveChatGPT},
}

func serveChatGPT(r request) error {
	if r.flags["access"] == "" {
		return usage
	}
	return serveMCP(r)
}

func serveMCP(r request) error {
	server, e := mcp.New(r.host(), r.flags["operations"], r.flags["access"])
	if errors.Is(e, mcp.ErrAccess) {
		return d.New(d.Permission, e)
	}
	if e != nil {
		return d.New(d.Invalid, e)
	}
	// A stalled stdio client must not hold shutdown or an active plugin
	// indefinitely. Use a pollable descriptor for the CLI's stdout pipe.
	if out, ok := r.out.(*os.File); ok && out == os.Stdout {
		info, err := out.Stat()
		if err != nil {
			return d.New(d.Execution, err)
		}
		if info.Mode()&os.ModeNamedPipe != 0 {
			pipe, err := responsePipe(out)
			if err != nil {
				return d.New(d.Execution, err)
			}
			defer pipe.Close()
			stop := context.AfterFunc(r.ctx, func() { pipe.Close() })
			defer stop()
			r.out = pipe
		}
	}
	if e = server.Serve(r.ctx, os.Stdin, r.out); e != nil && r.ctx.Err() == nil {
		return d.New(d.Execution, e)
	}
	return nil
}

type timedPipe struct{ *os.File }

func responsePipe(out *os.File) (timedPipe, error) {
	fd, e := syscall.Dup(int(out.Fd()))
	if e != nil {
		return timedPipe{}, e
	}
	syscall.CloseOnExec(fd)
	if e = syscall.SetNonblock(fd, true); e != nil {
		syscall.Close(fd)
		return timedPipe{}, e
	}
	return timedPipe{os.NewFile(uintptr(fd), "mcp-output")}, nil
}

func (p timedPipe) Write(b []byte) (int, error) {
	if e := p.SetWriteDeadline(time.Now().Add(5 * time.Second)); e != nil {
		return 0, e
	}
	return p.File.Write(b)
}
