# Local execution and observability

The CLI runs trusted commands in an explicitly registered directory. It does
not isolate their effects. Commands can access the filesystem and network
with your privileges. Review the program, workspace and verifier before use.
The CLI never needs to start an AI client.

## First task

Build the binary and create a disposable configuration using the
[README](../README.md). Continue in the same shell in a subshell with a
temporary home. The example uses ordinary Unix utilities and no Git metadata.

```sh
(
  export HOME="$demo"
  cfg="$demo/config.yaml"
  m="$demo/menger"
  mkdir "$demo/work"
  p=$("$m" project register --config "$cfg" --root "$demo/work" --name demo)
  "$m" discover --config "$cfg" --root "$demo/work" --project "$p"
  "$m" run --config "$cfg" --project "$p" --label greeting --check-label contents \
    --artifact result.txt -- sh -c 'echo hello > result.txt'
  "$m" history --config "$cfg" --project "$p"
)
```

For the remaining commands set HOME, cfg, m and p as above in the same
subshell. Set `run` to the returned `run_id`. Use the printed IDs rather than
assuming the most recent record belongs to your process.

```sh
"$m" verify --config "$cfg" --project "$p" --run "$run" \
  --artifact result.txt --verifier exact-line-v1 -- grep -qx hello result.txt
"$m" inspect --config "$cfg" --project "$p" --run "$run"
"$m" usage --config "$cfg" --project "$p" --format json
"$m" export --config "$cfg" --project "$p" --format jsonl
```

- Registration canonicalizes an existing directory. Discovery chooses the
  nearest registered ancestor, without scanning files. The explicit project
  ID selects the default working directory, regardless of the caller's
  current directory. Repeat registration with the same name to recover an ID.
- Separate command arguments with a literal `--`. The example explicitly
  invokes a shell for redirection. Menger never interprets shell syntax.
  Executables must be absolute or resolved through absolute PATH entries.
  Only PATH, HOME, TMPDIR, LANG and LC_ALL are passed by default. Allow
  extra variables by name with `--pass-env GOPROXY,GOCACHE`. The child has
  no interactive stdin. Both child output streams go to the terminal on
  stderr and may contain sensitive content. Keep stderr out of shared logs.
- The default timeout is five minutes. Set `--timeout 15s` before the delimiter.
  Cancellation targets the Unix process group, with two seconds for cleanup.
  A detached descendant may escape group termination.
- Use `--task TASK_ID` instead of both labels to retry. Check the returned
  status and exit code. A completed command still needs verification.
  Only a successful independent command against the same artifact digest
  recorded by the run, matched before and after the check, counts as verified.
  Without a matching regular file inside the workspace, a passing check is
  unbound and exits 1. This binds only the selected artifact. The operator
  controls the quality of the check. A verifier label identifies its version.
- History accepts `--after CURSOR --limit 50` (maximum 100). Inspection returns
  ordered event envelopes. A crashed writer leaves an unfinished step.
  Inspect possible side effects before retrying. `reconcile --config FILE
  --project ID --run ID` records interruption only if the local writer PID
  has gone away. PID reuse can delay recovery. Never assume a child stopped
  merely because its writer died. No command is replayed automatically.

## Generic CLI adapter

`run` and `verify` use the built-in `generic-cli` adapter, version `1.0.0`.
It starts the executable after `--` directly and passes each remaining
argument literally. No Git checkout, shell, plugin or agent is required.
It measures elapsed time and supports cancellation. Results include status
and an exit code when available. Token counts and costs remain unknown.

Use `--cwd DIR` before `--` to select an existing directory inside the
registered workspace. Relative paths start at the project root. Absolute
paths work too. Menger follows symlinks before evaluating a subsequent
`..`. Missing components, non-directories and paths that resolve outside
the workspace are rejected before opening an attempt or check.
Directory selection does not restrict what a trusted program can access.
Each invocation defaults to the project root. Resolve `--artifact` relative
to the selected directory and repeat `--cwd` on the verifier.

With `--artifact`, Menger holds the selected directory open and reads the
file through that handle. If the directory has been removed or replaced
when Menger checks it, a successful run is marked `incomplete` and a
passing verifier is marked `unbound`, even if the new file has identical
contents.

Continue the [first task](#first-task) example in the same disposable
workspace. The quotes keep the calling shell from expanding the asterisk.

```sh
mkdir "$demo/work/copies"
printf 'hello\n' > "$demo/work/copies/input *.txt"
"$m" run --config "$cfg" --project "$p" --cwd copies --timeout 5s \
  --label copy --check-label identical --artifact result.txt \
  -- cp 'input *.txt' result.txt
```

Set `run` to the new `run_id`. The comparison gets its own step under
the same run. A mismatch fails verification even if the copy exited zero.

```sh
"$m" verify --config "$cfg" --project "$p" --cwd copies --run "$run" \
  --verifier cmp-v1 --artifact result.txt -- cmp -s 'input *.txt' result.txt
"$m" inspect --config "$cfg" --project "$p" --run "$run"
```

## Observe a supplied stream

The adapter reads the [Codex non-interactive JSONL format](https://developers.openai.com/codex/noninteractive/).
Use a synthetic example without credentials or network access.

```sh
printf '%s\n' '{"type":"turn.started"}' \
  '{"type":"turn.completed","usage":{"input_tokens":8,"output_tokens":0}}' |
  "$m" observe --config "$cfg" --project "$p" --source codex \
    --label example --check-label independent
```

Feed one newline-terminated stream per invocation. A line may contain up
to 1 MiB before the newline. Unknown event types, malformed records and
partial frames can make coverage incomplete. Raw item content and thread IDs
are discarded. The [agent guide](agents.md) covers matching local tool
references, Claude Code and Gemini CLI, and opt-in command hooks.
No session directory is read. CLI 0.179.0 advertised the
JSONL transport during development. Parser checks use synthetic fixtures.
An observation duration measures ingestion wall time, not historical
provider runtime. A completed turn never establishes verification.

## Review repeated operations and input volume

Run `"$m" operations --config "$cfg" --project "$p" --input-limit 8000`.
Choose a positive threshold appropriate to the workload. The command reads
local observation steps only. It accepts the same first-attempt date window
as `retries` and supports `--format json` (schema version 1).

Input volume sums reported input tokens across turns, including cached input
once. It does not measure peak context size. Only complete observations
strictly above the threshold count toward `complete_above_limit`. The measured
subtotal includes partial observations and retries. It is null when no
input was measured and zero when measured values sum to zero. Subtract
complete and partial counts from observations to find missing inputs.

To check repeats, add `--fingerprints - < operations.tsv`. Supply 1–10,000
tab-separated rows without a header. Each row contains three fields in order.

1. An observation step ID from the selected project and window (see
   `export --format jsonl`). Include each selected step at most once.
2. A project-local fingerprint of the operation, version, normalized inputs
   and relevant environment, encoded as 64 lowercase hexadecimal digits.
3. A digest in the same format referencing a reviewed equivalence record
   for a specific deterministic replacement, or `-` if unavailable.
   The record should cover behavior, side effects and preconditions.
   Never use a matching output, raw command or label as proof.

The report groups completed first attempts with matching fingerprints across
at least two tasks. Find each group by its earliest eligible TSV line
(numbered from 1). Retries may be necessary and never add support. A
replacement candidate requires the same evidence reference on every eligible
row in the group. The operator supplies and verifies that evidence. The
command does not fetch it, persist fingerprints, launch trials or claim
savings. Without the flag, repeat detection is disabled.

## Draft and rank proposals

Run `"$m" proposals --config "$cfg" --project "$p"` to get a version 1 JSON
baseline. Use the same optional `--from` and `--until` window as `usage`.
Keep this report private. It includes the project ID, coverage and charges.
The evidence digest covers ordered ledger facts. The baseline digest also
binds the project, window, summary and guardrail. Save the report locally
if you need a record. The command writes nothing to the database.

Copy `baseline_sha256` into a plan like this one. Replace both example
digests with real values. Use the SHA-256 of the exact planned variant
specification, including its component versions. Provide 1–100 distinct
variants in a JSON document of at most 65,536 bytes.

```json
{
  "schema_version": 1,
  "baseline_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "cost_basis": "USD/actual",
  "alternatives": [{
    "hypothesis": "reduce_retries",
    "variant_sha256": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    "low_cost_micros": 700,
    "high_cost_micros": 1100,
    "experiment_micros": 100
  }]
}
```

Run the same command with `--plan - < plan.json`. A changed baseline or
different project invalidates the plan. Pick one currency/category key
from `usage.costs`. Estimate the entire comparable workload including failed
attempts and verification, then specify one-time experiment overhead separately.
For a baseline of 1,000 millionths, this example predicts a net change from
a loss of 200 to a saving of 200. These bounds reflect operator assumptions.
They have no statistical confidence level.

Each hypothesis requires supporting evidence.

- `reduce_retries` requires at least one retry.
- `reduce_input` requires complete input coverage and positive total input.
- `replace_repeated_operation` requires at least two completed first observations
  and a `repeat_evidence_sha256` field in the alternative. Supply the digest
  of reviewed repeat evidence for this baseline and variant. The operator
  verifies the external record and variant. The command checks digest syntax
  and never fetches either document.

If any hypothesis lacks support, a step is active, or charges do not cover
every step, the entire set returns `insufficient_evidence` with null bounds
in variant digest order. Otherwise the highest lower bound ranks first,
with ties broken by ascending variant digest. Every draft requires no
regressions on verified tasks. Drafting never tests, approves or activates
a variant.

## Investigate retries

Run `"$m" retries --config "$cfg" --project "$p"` for a read-only summary.
Add `--format json` for the version 1 record. Use `--from` and `--until`
with RFC 3339 timestamps to select tasks by the start of their first attempt.
The start is inclusive and the end exclusive. Later attempts on a selected
task count even when they fall outside that window.

A task with three attempts contributes one retried task and two additional
attempts. Verification steps have their own count. Active retries count as
attempts but contribute no duration. The report sums only measured execution
and observation times on retries. Check `timed_retries` against
`additional_attempts` for coverage. A null `retry_ms` means no duration was
measured. A zero is an actual measurement.

Each failure pattern groups execution or observation steps by terminal
status across all attempts, including the first. A task contributes once to
`tasks` for each pattern it exhibits and once to `repeated_tasks` if that
same pattern appears at least twice. Patterns with the most repeated tasks
appear first. Investigate these patterns before proposing changes. Repeated
work can be necessary, and the measured time does not establish savings.

## Accounting and export

Use `charge --config FILE --project ID --step ID --price FILE` with an
explicit local JSON document up to 64 KiB. For example, this synthetic
subscription allocates 25 of 300 quota units from a USD 30 period.

```json
{"version":1,"source":"example-v1","currency":"USD","category":"allocated",
 "from":"2026-01-01T00:00:00Z","until":"2027-01-01T00:00:00Z",
 "unit":"quota","micros":30000000,"units":25,"denominator":300}
```

Use a project-specific budget and denominator. Periods include the start
and exclude the end. Use one stable source and period for the same plan.
Allocations reconcile by differences between rounded running totals in entry
order. A missing or zero denominator leaves monetary allocation unknown.
Use one category per charge and at most one entry per category per step.
For actual amounts use category `actual` and unit `step`, omitting units and
denominator. Estimated and hypothetical charges accept `step` or
`per_million_tokens` (one blended input plus output rate, rounded half up).
Prices are explicit integer millionths of a currency unit. No inferred rates.

Usage includes tasks whose first attempt started in the optional RFC3339
`--from` and `--until` window, including all their retries and checks. Each
task counts once when at least one attempt's latest check is verified.
First pass requires a passing first check on the first attempt. Elapsed
milliseconds sum measured step durations. The cost ratio for each currency
and category is null unless all steps are covered and at least one task
succeeded. No charge means unknown. A measured free step needs an explicit
zero. Never add allocations, estimates and billed amounts together.

The [JSONL schema](../schemas/export.json) describes one step per line,
ordered by first attempt, attempt number and step creation. Group by task
and run, keeping the final verification verdict per run. Sum each covered
step charge once. Token arrays use input, cached input, output and reasoning
order. Cached and reasoning counts are subsets. A null count is unavailable.
Compare each seen count with sample count and observed steps with all steps.
Export omits local paths, private labels, verifier names, digests, price
provenance and raw content. Treat IDs, timestamps and usage as private too.

## Operations

The optional foreground `daemon --config FILE` listens at `menger.sock` in
the private state directory. Its full path must fit the OS Unix socket limit.
Each connection accepts one newline-terminated JSON request of at most
4096 bytes including the newline. Send `{"op":"status"}` or
`{"op":"history","project_id":"ID","after":0,"limit":10}`.
At most eight clients run concurrently with three-second deadlines.
Stop with SIGINT or SIGTERM. All ordinary CLI commands work independently.

Before upgrading, stop all clients and the daemon. Copy the closed private
state directory, including any SQLite companion files, into an owner-only
backup location. Run `init --config FILE` to apply forward migrations.
Other commands require the current revision. To restore, stop writers,
preserve the failed state separately, restore the complete closed copy with
its original permissions and use the matching binary. Test on a disposable
copy first. Do not mix database and journal files from different snapshots.

Registration roots, labels, result digests, usage and charge evidence stay
local until explicitly removed. Supply short non-sensitive labels.
`purge --config FILE --project ID` previews dependent row counts. Adding
`--confirm ID` deletes that registration and its ledger in one transaction
if no steps are active. It never removes workspace files. SQLite free pages,
backups and prior exports may retain data. Purge does not guarantee erasure.
