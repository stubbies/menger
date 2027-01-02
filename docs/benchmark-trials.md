# Paired benchmark trials

The internal Go package `internal/benchmark` supports local trials.
The CLI validates plans and [reports on sealed evidence](benchmark-analysis.md) offline. Validation, evidence reads,
baseline loading and comparisons require no Docker installation.

## Exercise the runner

Use a trusted local Linux Docker daemon with cgroup v2, CPU quota, PID,
memory and swap controls. Approve a credential-free, volume-free image
with Python 3 and no private data. Check its full ID independently.
The tests never pull an image. With the local Unix socket and image
already approved, run from the repository root.

```sh
export MENGER_TEST_SOCKET=/var/run/docker.sock
export MENGER_TEST_IMAGE=sha256:REPLACE_WITH_APPROVED_FULL_IMAGE_ID
go test ./internal/benchmark -run '^TestDocker' -count=1 -v
```

On Docker Desktop use the local socket from your Docker context, often
`$HOME/.docker/run/docker.sock`. With no test image the live tests skip.
Run `go test ./internal/benchmark` for the offline fixtures.

The controller supplies a `DockerProfile` with an absolute trusted CLI
path, socket, image ID, and separate maps of approved Python sources for
programs and verifiers. Key each map by exact ID, version and SHA-256 of
source bytes. The study environment digest must match the runtime image.
Freeze other environment details such as daemon and host versions in the
configuration pin. The controller owns these approvals and must keep
them immutable for the session.

Each invocation has its own non-root container, read-only root, no network
route, no host mounts, no capabilities, no privilege escalation, one task,
half a CPU, 64 MiB with no swap, 1 MiB scratch and 1 MiB shared memory.
The bootstrap checks effective cgroup limits and clears the process
environment before running the approved source. The controller sends
only the source and input on stdin. The component reads its input through
`sys.stdin.buffer`. It returns bytes on stdout and exits zero. Any other
exit fails execution. The combined stdout and stderr budget includes
diagnostics, which are discarded. Docker container logging is disabled.

The deadline includes preflight, creation, execution and exit inspection.
Overflow cancels collection. Forced container removal has a separate
ten-second cleanup budget. The single-task limit denies forks. Removal
must finish before result verification. A cleanup failure stops the run.
A controller or daemon crash can leave a container behind. Inspect and
stop that work before recovery. This profile depends on a trusted host,
daemon, kernel and image. The [isolation study](isolation.md) records
the tested host and residual risks.

## Verification

A policy selects one evaluator. For `bytes`, `json` and `schema`, use the
[offline rules](benchmark-validation.md) and answers returned by the
same verified dataset resolution. For `command`, supply independent
verification limits. The verifier receives a read-only copy of the
digest-checked result on stdin. It receives no answer store, candidate
filesystem or candidate-selected command. The controller checks the
verifier pin against the verifier map only.

| Verifier outcome | Interpretation |
| --- | --- |
| Empty stdout, exit 0 | Pass |
| Empty stdout, exit 1 | Negative check |
| Other exit or any stdout | Invalid exit or malformed output |
| Missing approval, tooling or controls | Unavailable |
| Timeout, cancellation, excess output or changed artifact | Evaluator error with a fixed reason |

## Schedule and recovery

1. Read the definition, resolve its dataset and migrate SQLite to
   revision 14. Back up the closed database before upgrading. Restore
   that copy with the prior binary for rollback.
2. Call `NewSession` with the raw definition, resolved dataset and
   policy. Version 1 accepts one evaluator, cold workspace isolation
   and at most 256 total attempts including retries. This bounds journal
   rewrites and the final evidence document. The policy records optional
   flat execution and check prices in currency millionths per invocation.
3. Create a `Worker` with the approved runner and resolved data. Call
   `Run` or use `Baseline.Run` for a pinned comparison. The stored order
   uses a PCG shuffle seeded with the schedule seed and 1. Warmups precede
   measurements. Arm order alternates by repetition and case index, with
   seed parity selecting the first arm. Every slot starts fresh.
4. Each intent commits before execution. The artifact identity, execution
   duration, known execution cost and verification intent commit before
   the check. The terminal write records both timings, verdict and charges.
   Use `Session.Receipt` for the charge split and reason. No raw output
   is retained by default. The session has one writer. Reload after storage errors.
5. `OpenSession` performs no launches. After confirming a crashed worker
   has stopped, `Recover` leaves its incomplete attempt interrupted.
   Calling `Run` explicitly resumes unstarted slots. Only `Retry` adds a
   new attempt to an unsuccessful slot. Cancellation stops further launches.
   `Seal` publishes observed trials once, preserving missing slots in the
   journal. An empty reservation can be abandoned. Project purge includes
   schedules and baseline names and refuses unpublished work.

## Baselines and comparisons

`PinBaseline` requires a sealed schedule with all slots and completed
reference checks, timings and required prices. Supersede by creating a
new name with the previous name as predecessor. `LoadBaseline` checks
the published evidence digest and workload fingerprint. `Drift` exposes
field names only. `Baseline.Compare` uses the fresh study's paired
control and candidate. The historical control supplies identity only.

`Summarize` separates warmups and measurements. Counts for started,
completed and verified refer to logical slots. Failure, timeout and
interruption counts refer to attempts. Pair deltas use candidate minus
reference through the first verified attempt, including prior failures.
Missing or unverified pairs contribute no latency improvement. Raw time
totals and observation counts distinguish missing durations from zero.
End-to-end timing includes controller work between intent and finalization.

Charges include unsuccessful attempts and verification. Each category and
currency has its own subtotal and coverage. Divide only with full coverage
and at least one verified slot. Three executions at two units plus three
checks at one unit cost nine, even if one check fails. Two verified slots
then cost 4.5 each. No currency conversion or automatic promotion occurs.

## Bounded development experiments

Revision 10 adds project reservations. Back up the closed database before
running `menger init` with the new binary. Restore the backup with the previous
binary for rollback. Preserve the current reservation history for reconciliation
before authorizing further work after a restore.

Use the internal Go controller API for experiments. Only the trusted controller
may issue a grant or choose the runtime, budgets and component approvals.
An ordinary Phase 2 study has no experiment budget. Never route a proposed
change through the ordinary worker entry point.

1. Prepare a [ranked proposal](local-execution.md#draft-and-rank-proposals)
   and a pinned benchmark baseline. These serve different purposes. The
   proposal binds the project usage window. The benchmark fixes the control,
   dataset, pricing, evaluator, schedule and decision rules.
2. Create a fresh development study with `NewSession`. Use the exact candidate
   pin approved by the operator. For this runner, the proposal variant digest
   must identify the approved executable source bytes. Include any prompt,
   tool or model selection in those bytes. The controller must review that
   binding. The supported kinds are `deterministic`, `prompt`, `tool` and
   `model`. Substitutions run only when available in the approved offline
   runtime. There is no provider or network fallback.
3. Issue an `ExperimentGrant` for the project, fresh study ID, pinned baseline
   name, kind and candidate. Supply the normalized proposal window and the
   lowercase SHA-256 of the exact JSON plan bytes. Set `Allocation.Ceiling`
   to the authorized cumulative project limits in runs, milliseconds and
   millionths of a single currency/category such as `USD/actual`. Specify
   the study deadline in milliseconds and additional fixed overhead separately.
4. Call `RunExperiment(ctx, db, worker, grant, planBytes)`. The immediate
   transaction rechecks the proposal against current usage and reserves all
   paired slots, including warmups. Each slot consumes a run and both fixed
   prices even if it fails before verification. Unknown prices and mixed
   billing bases fail admission. The total including overhead must also fit
   the proposal's experiment estimate. For example, 16 slots at two units
   for execution and one for checking, plus seven units of overhead, reserve
   55 units. The deadline covers runtime preflight and work. Cleanup and
   terminal journal persistence can finish after cancellation.
5. Reopen the study after the worker stops. Seal the observed evidence and
   call `EvaluateExperiment` for the reserved budget, overhead and paired
   report. Measured costs appear separately for each arm and for warmups.
   A reservation is a conservative budget debit. It is not measured spend.
   Analysis never activates a change.

### Interrupted experiments

Reservations accumulate across studies until project purge. A higher
cumulative ceiling requires explicit controller authorization. Cancellation,
failure and crashes never release capacity. After confirming the worker
and any containers have stopped, abandon a study with no launch intent
using `AbandonStudy`. Its ID and allocation remain consumed. If an intent is
pending, call `Recover` before sealing. Missing comparisons remain incomplete.
Reopened experiments cannot resume, retry or launch a replay. Use a new
study and grant for further work.

## Supervised selection and follow-up

Revision 11 adds an append-only project history and attempt bindings.
Back up the closed database before upgrading. A restore returns both the
selection and budget reservations to their earlier state. Keep selection
disabled until you reconcile any later approvals, rollbacks and spending.

The internal Go controller owns operator authentication and the available
component binaries. Digest comparisons bind an authenticated decision to
a review. They cannot authenticate the person making it. No CLI command
automatically enables or modifies a selection.

### Prepare a comparable cohort

Before collecting the proposal baseline, choose a workload definition
that fixes the task population, input mix and verification policy. Hash its
canonical bytes with SHA-256. For every attempt, including retries, use
`ledger.StartMeasured` with the executed component's source digest and
that workload digest. Use lowercase hexadecimal. Record independent
verification and charges for every step. A controller must supply truthful
identities at launch. The ledger cannot detect a change that the controller
conceals under the same digest.

Choose a fixed baseline window and follow the proposal and bounded experiment
steps above. Uninstrumented history cannot be retroactively labeled. Set
`SelectionPolicy` explicitly with the control pin, authority digest, workload
digest, cohort size (2–10,000 tasks), nonnegative maximum net loss in currency
millionths and the enable flag. Choose enough tasks for the intended comparison.
The minimum is an input bound and provides no statistical guarantee.

### Review, activate and roll back

1. Call `ProposeSelection` with the original plan bytes, policy and sealed
   study. It requires an improved result and a fully verified, priced,
   matching baseline with exactly the configured task count. Present the
   returned review and its `ID()` to the operator. A newer proposal supersedes
   a pending review. Only one selection can be active per project.
2. Authenticate the operator outside the candidate runtime. Send the exact
   reviewed ID, authenticated authority digest and explicit decision to
   `DecideSelection`. Approval requires a future expiry in whole Unix seconds.
   Denial closes that review.
3. Call `ActivateSelection` separately with the reviewed ID and current policy.
   The writer transaction checks expiry, policy, usage evidence and benchmark
   baseline before recording the activation and task boundary together.
   Expiry limits the activation opportunity. It does not expire an already
   active selection.
4. Resolve the pin with `Selected` before dispatch. Supply the trusted control
   and current policy. Keep the control available locally. On a mismatch
   or disabled policy, use the control. After restart, `CurrentReview`
   recovers the latest review and state.
5. To revert, call `RollbackSelection` with the project and active review ID.
   This records a local event without executing either component. Reusing an
   approval after rollback is prohibited. Project purge removes the history.

### Interpret follow-up evidence

`MonitorSelection` reads the first configured number of new tasks after
activation in ledger order. It retains all their attempts and checks, including
failures. Later tasks never replace ineligible tasks. Inspect the returned
coverage and reason codes. Active work, missing verification, mismatched
bindings, missing costs or insufficient support prevent a gain claim.

For complete cohorts, gross benefit equals baseline charges less follow-up
charges. Net benefit also deducts experiment execution, verification, warmups
and fixed overhead. Compare this with the frozen predicted net range in the
same currency and category. Only actual charges can yield `observed_gain`.
Other positive comparisons yield `modeled_gain`. Neither establishes causality.

A completed window with an unresolved failed check or a net loss above
the approved limit returns `rollback`. A missing check alone is inconclusive.
Monitoring is read-only. The supervising controller uses the same review ID
to request rollback and must preserve the evidence before reverting.
