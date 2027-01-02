package inference

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"
	"unicode/utf8"

	"github.com/stubbies/menger/internal/ledger"
	"github.com/stubbies/menger/internal/observation"
)

// Failure values are the entire public error vocabulary for inference.
// No provider error text, arguments, URLs or response bodies cross this boundary.
type Failure string

func (f Failure) Error() string { return string(f) }

const (
	Invalid      Failure = "inference_invalid"
	Unsupported  Failure = "inference_unsupported"
	Denied       Failure = "inference_denied"
	Storage      Failure = "inference_storage"
	Budget       Failure = "inference_budget"
	Credential   Failure = "inference_credential"
	RateLimit    Failure = "inference_rate_limited"
	Unavailable  Failure = "inference_unavailable"
	MissingModel Failure = "inference_model_missing"
	Mismatch     Failure = "inference_model_mismatch"
	Malformed    Failure = "inference_invalid_response"
	Truncated    Failure = "inference_truncated"
	Rejected     Failure = "inference_rejected"
	Cancelled    Failure = "inference_cancelled"
	Timeout      Failure = "inference_timeout"
	Artifact     Failure = "inference_artifact"
)

type Request struct {
	Prompt    string `json:"-"`
	MaxOutput int
	Format    string
}

type Capabilities struct {
	Text      bool `json:"text"`
	MaxOutput int  `json:"max_output_tokens"`
	Local     bool `json:"local"`
}

type Result struct {
	Version int `json:"schema_version"`
	ledger.Ref
	ledger.Outcome
	ledger.Model
	Capabilities Capabilities       `json:"capabilities"`
	Usage        observation.Totals `json:"usage"`
	Failure      Failure            `json:"failure,omitempty"`
}

type Attempt struct{ Task, Label, Check string }
type completion struct {
	text   string
	counts observation.Counts
}
type provider interface {
	capabilities(context.Context, *client) (Capabilities, Failure)
	complete(context.Context, *client, Request) (completion, Failure)
}

// Run reserves before the first network request. Only the explicit artifact
// sink receives the generated text. No raw text enters the result or ledger.
func (p Plan) Run(ctx context.Context, db *sql.DB, a Attempt, q Request, save func(string) error) (Result, error) {
	g := p.g
	if p.backend == nil || save == nil || q.Prompt == "" || len(q.Prompt) > MaxPrompt || !utf8.ValidString(q.Prompt) || q.MaxOutput < 1 {
		return Result{}, Invalid
	}
	if q.Format != "text" || q.MaxOutput > g.MaxOutput {
		return Result{}, Unsupported
	}
	c := client{g: g, approved: func(ctx context.Context) (bool, error) { return p.approved(ctx, db) }}
	if f := c.checkApproval(ctx); f != "" {
		return Result{}, f
	}
	if g.Credential != "none" {
		c.key = os.Getenv(g.Credential)
		if len(c.key) == 0 || len(c.key) > 8192 {
			return Result{}, Credential
		}
		for _, v := range c.key {
			if v < 33 || v > 126 {
				return Result{}, Credential
			}
		}
	}
	identity := ledger.Model{Provider: g.Provider, Name: g.Model, ModelDigest: g.Digest, Pin: p.pin}
	ref, e := ledger.StartInference(ctx, db, g.Project, a.Task, a.Label, a.Check, ledger.Reservation{Model: identity, MaxCalls: g.MaxCalls, BudgetMicros: g.Budget, MaxCallMicros: g.Price})
	switch {
	case e != nil && ctx.Err() != nil:
		return Result{}, contextFailure(ctx)
	case errors.Is(e, ledger.ErrGrant):
		return Result{}, Denied
	case errors.Is(e, ledger.ErrBudget):
		return Result{}, Budget
	case e != nil:
		return Result{}, e
	}
	start := time.Now()
	deadline, cancel := context.WithTimeout(ctx, time.Duration(g.TimeoutMS)*time.Millisecond)
	defer cancel()
	result := Result{Version: 1, Ref: ref, Model: identity}
	result.Capabilities, result.Failure = p.backend.capabilities(deadline, &c)
	if result.Failure == "" && (!result.Capabilities.Text || q.MaxOutput > result.Capabilities.MaxOutput) {
		result.Failure = Unsupported
	}
	var answer completion
	if result.Failure == "" {
		answer, result.Failure = p.backend.complete(deadline, &c, q)
	}
	var counter observation.Counter
	// A provider can report billable tokens even when it rejects the output.
	if answer.counts != (observation.Counts{}) || result.Failure == "" || result.Failure == Truncated {
		output := answer.counts[observation.Output]
		if output != nil && *output > int64(q.MaxOutput) || counter.Add(1, answer.counts, false) != nil {
			result.Failure = Malformed
		}
	}
	if deadline.Err() != nil {
		result.Failure = contextFailure(deadline)
	}
	if result.Failure == "" {
		if save(answer.text) != nil {
			result.Failure = Artifact
		} else {
			result.Outcome.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(answer.text)))
		}
	}
	result.Usage = counter.Totals
	result.Usage.Incomplete = counter.Seen[observation.Input] == 0 || counter.Seen[observation.Output] == 0
	switch result.Failure {
	case "":
		result.Status = "completed"
	case Cancelled:
		result.Status = "cancelled"
	case Timeout:
		result.Status = "timed_out"
	case Artifact, Truncated:
		result.Status = "incomplete"
	default:
		result.Status = "failed"
	}
	ms := time.Since(start).Milliseconds()
	result.Duration = &ms
	if e = ledger.EndObservation(context.WithoutCancel(ctx), db, ref, result.Outcome, "inference", result.Usage); e != nil {
		result.Status = "uncertain"
		return result, e
	}
	if result.Failure != "" {
		return result, result.Failure
	}
	return result, nil
}
