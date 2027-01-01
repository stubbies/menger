// Package command adapts trusted local executables to Menger's adapter contract.
package command

import (
	"context"
	"io"
	"time"

	"github.com/stubbies/menger/internal/adapters"
	"github.com/stubbies/menger/internal/contracts"
	"github.com/stubbies/menger/internal/execution"
	"github.com/stubbies/menger/internal/ledger"
)

// Adapter runs in an explicit absolute directory. The caller owns authorization,
// ledger transitions and verification. HookRun is set only for an opted-in run.
type Adapter struct {
	Dir      string
	Timeout  time.Duration
	PassEnv  []string
	HookRun  string
	Out, Err io.Writer
}

func (Adapter) Describe() adapters.Descriptor {
	return adapters.Descriptor{
		Component:  contracts.Component{SchemaVersion: 1, ID: "generic-cli", Version: "1.0.0"},
		Observed:   adapters.Set(adapters.Duration),
		Controlled: adapters.Set(adapters.Cancel),
	}
}

// Run preserves argument boundaries, including empty arguments. The trusted
// runner handles PATH lookup, process groups and cancellation.
func (a Adapter) Run(ctx context.Context, executable string, args []string) ledger.Outcome {
	return execution.Run(ctx, execution.Request{
		Dir: a.Dir, Args: append([]string{executable}, args...),
		Pass: a.PassEnv, HookRun: a.HookRun, Timeout: a.Timeout,
		Out: a.Out, Err: a.Err,
	})
}
