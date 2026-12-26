# Benchmark analysis and release checks

## Read a sealed study

Run the following command against initialized revision 10 state with a
[paired study](benchmark-trials.md) created by the controller. Use
`--format json` for the v1 machine report or omit it for text. Add
`--baseline NAME` to check a fresh study against an earlier pinned control.

```sh
menger benchmark report --config settings.yaml --project example --study comparison
```

The command opens existing SQLite state read-only and recomputes from
the frozen schedule and matching published evidence. It does not open
the original project, read answers, contact a provider or start a child.
A successful command means the report was written. Inspect its Decision
field for regressions. The CLI has no permission to launch trials.

Revision 9 adds retention expiry and linked rechecks. Back up the closed
database before upgrading. Restore that copy with the prior binary for
rollback. Older artifacts have no recheck grant. Historical schedules
without frozen rules and strata remain readable via LoadStudy, but cannot
support the new comparisons or further launches.

## Decision policy v1

The plan fixes required metrics, directions and practical margins before
launch. Every measured case is required. The report uses candidate minus
reference and separates warmups. No outcome changes the active component.

| Metric | Measurement | Improvement |
| --- | --- | --- |
| Correctness | First-attempt failure against a passing control | No new failures permitted |
| Reliability | Mean of per-case paired success differences in basis points | Higher |
| Latency | Median of case medians for jointly verified end-to-end differences in ns | Lower |
| Cost | Difference of total charge per verified slot in currency millionths | Lower |

Each component of a cost comparison needs complete prices and one common
billing category and currency. Separate subtotals stay visible when the
comparison is unavailable. Execution, verification, failed durations,
attempt counts and jointly verified coverage remain separate. Timing is
informational on shared CI runners.

The paired-strata-v1 estimator resamples distinct cases within each
stratum in first-appearance order. Every draw retains both arms, every
repetition and all charges for a case. Recompute cost denominators for
each draw. Use 10,000 draws per metric and a two-sided 95% nearest-rank
interval (sorted positions 250 and 9,750, counting from one). Reset the
Park–Miller sequence to 1 for each metric. Multiply by 48,271 modulo
2,147,483,647, subtract one for indexing and reject the incomplete final
block before taking the stratum modulus.

Require four distinct cases and at least two per stratum. These are
conservative reporting thresholds, not a population calibration. Missing
case-level paired latency, an undefined denominator in any draw, or
constant resamples withhold direction. The interval describes sensitivity
to the observed case mix. Repeating one case never adds independent support.

An interval must lie strictly beyond the practical margin. A boundary
touch or ambiguous interval remains inconclusive. Incompatible baseline
fields stop comparison. An isolation violation, cleanup failure or newly
failing required case blocks improvement even after a successful retry.
Otherwise incomplete required evidence prevents a decision. A supported
harmful interval flags a regression. Improvement requires a favorable
direction on every requested quantitative metric.

## Authorization and retention

The internal Replay API defaults to analysis. A trusted controller issues
a ReplayGrant for one project, study, operation, new ID, optional attempt
and deadline. Never derive grants or runtime profiles from candidate data.

- Call Session.RetainUntil before launch to opt in to retaining development
  artifacts for offline checks. The current worker buffers at most 64 MiB
  and publishes retained bytes atomically on seal. Restart loses that
  buffer and does not re-enable retention. Expiry blocks access. It does
  not erase stored bytes. Project purge removes the database rows.
- A recheck requires a retained, unexpired, size- and digest-matching
  artifact, pinned answers and an offline evaluator. It inserts a separate
  linked verdict. Original study evidence never changes.
- A rerun needs a distinct study ID, all pinned inputs and approved local
  isolation. The grant deadline also bounds launch. Recovery after an
  interruption follows the [trial procedure](benchmark-trials.md).
  Replays requesting external effects, holdout re-execution and Phase 1
  records are refused.

## Independent reproduction

Prepare Go modules first. Run the same offline checks as CI on Linux or
macOS with Go 1.27 and Python 3. The second command exercises the optional
live Docker profile from the [trial guide](benchmark-trials.md).

```sh
GOPROXY=off sh scripts/check-synthetic.sh
go test ./internal/benchmark -run '^TestDocker' -count=1 -v
```

The offline script runs historical regressions, correct, faulty and
missing-price scenarios. It verifies that a deliberate defect fails the
same required check, and that missing, reordered or modified facts are
rejected. No provider secrets, artifact uploads or private datasets are
needed. The dedicated Ubuntu job installs a digest-pinned official Python
image and requires a local Docker socket, cgroup v2, quota, task, memory
and swap support. Unavailable isolation fails the job. Without the explicit
image and socket the normal local suite does not exercise Docker.

PublicGrant authorizes a particular public synthetic development study,
dataset and answer set for exact-byte export. Never grant this for sensitive
inputs. The v1 bundle contains opaque case and stratum ordinals, ordered
attempts, public expected and result hashes, measurements, prices, rules
and aggregate report. Holdouts allow aggregate reporting only. No raw
output, project identifiers or component digests belong in public facts.

Keep the manifest returned by Session.Export in a separately trusted
location. Its SHA-256 covers the entire byte stream including order and
final newline. A digest stored beside a replaceable export cannot prove
authenticity. For the six-case release suite the [independent reader](../scripts/check-comparison.py)
uses only the Python standard library. Run it with the export and the
trusted manifest as separate arguments. The reader recomputes byte
verdicts, pairing, arm totals, failed durations, costs, coverage,
uncertainty and the aggregate decision. It deliberately targets this
fixed release suite with two repetitions, one attempt and no warmups.
The automated check creates both files locally for a round trip.
Independent review still requires a separate trust channel.

## Local release evidence

A clean source checkout on macOS 14.1 arm64, Apple M3 Pro, Go 1.27.4 and
Docker Desktop with a cached linux/amd64 Python image ran two Unicode
uppercase implementations and a deliberately faulty byte-only version.
Six development cases cover ordinary words, mixed case, whitespace,
empty input, accents and line breaks. Each case runs twice in opposite
orders. The synthetic practice split adds two cases and four pairs.

| Scenario | Jointly verified | Result |
| --- | --- | --- |
| Two correct implementations | 12 / 12 | No supported directional conclusion |
| Byte-only candidate | 10 / 12 | Regression on both accented trials |
| Offline missing verification price | 12 / 12 | Incomplete cost coverage |
| Synthetic practice split | 4 / 4 | Aggregate control passed |

Each execution costs two hypothetical USD millionths and verification
costs one. Each measured arm spends 36, including failures. The passing
arm costs 3 per verified slot and the faulty candidate costs 3.6. Removing
the check price leaves 24 known millionths per arm and no full ratio.

Three local 300 ms benchmark samples measured 0.877–0.896 ms for reading
and analyzing a 16-slot two-case study and 1.349–1.389 ms for all three
six-case bootstrap metrics (247,848 bytes, 33 allocations). Across 24
launches per comparison, the first live run recorded 6.50 s execution
and 40 µs verification for correct implementations, 6.78 s and 48 µs for
the faulty comparison. Execution includes container setup and teardown.
These measurements set no performance gate.

```sh
go test ./internal/benchmark -run '^$' -bench 'FrozenAnalysis|ReleaseBootstrap' -benchtime=300ms -count=3
```

Keep the milestone open. The synthetic practice split does not establish
independent holdout control. Hosted CI and an independent reviewer with a
trusted manifest must still confirm the release.

## Solo developer review

A separate reader can work without seeing the comparison decisions. After
configuring the approved local Docker profile in the trial guide, run
these commands from the repository root outside CI. Use fresh private
directories outside the checkout.

```sh
review=$(mktemp -d)
mkdir "$review/public"
MENGER_REVIEW_OUTPUT="$review/public" go test -count=1 ./internal/benchmark -run '^TestPublicReviewPacket$'
python3 -I scripts/prepare-review.py "$review/public" "$review/blind"
```

Give the reviewer only the blind files, checksums over a separate channel
and the versioned decision rules above. Ask them to verify the checksums,
recompute all metrics and state their decisions before sharing any reports.
The labels conceal the answers only if the reviewer has no implementation
or release notes. Do not send a holdout or any credentials.

For a separate local challenge, freeze the code and image before running
`MENGER_BLIND_SAMPLE=once go test -count=1 -v ./internal/benchmark -run '^TestBlindLocalSample$'`.
Each invocation draws new cases with OS randomness. Expected answers come
from an explicit mapping independent of the Python programs. Both schedules
freeze before execution and receive the same inputs. Temporary records are
removed on normal test completion. Repeating the test creates a different
sample. Do not tune against it or select the best run.

A separate AI reviewer reproduced all three public decisions without the
verdicts. The local challenge verified 16/16 correct trials and detected
eight failures in the faulty candidate. Detailed holdout export was refused
for both. This provides a solo verification path. It leaves hosted CI and
any requirement for external review or independently held data unverified.
