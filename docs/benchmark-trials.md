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
   revision 9. Back up the closed database before upgrading. Restore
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
