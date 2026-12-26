# Supervised formatting experiment

This opt-in exercise checks an optimization on six clean Go files. A
developer who requests both a list of unformatted files and a diff can run
`gofmt -l` and `gofmt -d` separately or request both in one process with
`gofmt -l -d`. Both outputs must be empty and every process must exit
successfully. This deliberately narrow claim excludes dirty files, error
messages and arbitrary programs. The exercise does not change repository
settings or claim that the existing build runs redundant checks.

## Reproduce locally

Use a trusted checkout, a trusted Go 1.27 toolchain and prepared dependencies.
The test-only worker starts only the toolchain formatter with fixed flags,
an isolated temporary working directory and source on stdin. The code
being checked is never executed. This is a local tool profile, without
Docker or general-purpose isolation for untrusted executables.

First measure journal overhead on three synthetic no-op tasks. Review the
results before authorizing real work. From the repository root run

```sh
export GOPROXY=off GOTOOLCHAIN=local
go test ./internal/benchmark -run '^TestCycleOverhead$' -v -count=1
out=$(mktemp -d)
go test -c -o "$out/cycle.test" ./internal/benchmark
```

Obtain operator authorization for up to 128 formatter invocations, five
minutes including review, zero provider spend and no network. The six
inputs are the tracked Go files named in `formatStudy`. Use a clean
checkout so the expected empty output is meaningful. Only after approval,
run the binary directly in an interactive terminal.

```sh
(
  cd internal/benchmark
  MENGER_CYCLE=authorized-local-format "$out/cycle.test" \
    -test.run '^TestSupervisedCycle$' -test.v -test.timeout=5m
)
```

The exercise uses temporary SQLite state. It records an observation and
an independently bound verification for each baseline task. Two passes
over the six files give six repeated groups. An input fingerprint
establishes recurrence. The clean-output contract and the paired checks
establish the scope of the proposed substitution. The control schedule
is sealed before the candidate trial. The trial reserves 24 slots, 60
seconds and zero provider charges. Arm order alternates within cases.

The test stops unless all 12 measured pairs verify and the upper bound
of the 95% case-bootstrap interval for candidate minus control latency
is below zero. Inspect the result and local review digest. To decline,
enter `deny`. To authorize only this temporary selection, enter `approve`,
a space and the exact displayed digest. The local operator controls the
terminal. The test records the decision in its temporary ledger.

Activation covers the next 12 tasks. Missing verification, lost coverage,
unexpected charges or slower aggregate formatting fail the demonstration.
The test rolls back even on a failed follow-up and checks that the original
pin is selected. Never publish the local digest, source, paths or ledger.
The normal Go test suite skips the interactive run.

## Local evidence

Go 1.27.4 on macOS arm64. Three synthetic journal and verification samples
took 3.793, 3.480 and 3.360 ms. The authorized paired trial verified all
12 pairs. Estimated end-to-end latency fell by 3.55 ms per pair, with a
95% interval of 3.24–4.10 ms saved. The six files are the independent
sampling units. Repeated passes do not increase that count.

The operator approved the exact review after seeing the paired result.
The temporary selection passed all 12 follow-up checks and the rollback
check restored the original pin. The exercise used 120 formatter invocations
in 106 seconds including human review, with zero provider charges. No
repository configuration changed.

| Measurement | Result |
| --- | ---: |
| Separate commands, 12 baseline tasks | 113.231 ms |
| Combined command, 12 follow-up tasks | 66.642 ms |
| Gross formatter time saved | 46.588 ms (41.1%) |
| Paired experiment including admission and sealing | 177.198 ms |
| Time saved after subtracting the paired experiment | −130.610 ms |
| Predicted and observed net provider savings | $0 |

Times are rounded independently. The formatter totals exclude ledger writes.
The first follow-up batch was faster but did not recover the trial cost.
The time balance also excludes baseline preparation, analysis and human
review. It cannot establish a lifecycle saving or predict performance on
other workloads.
