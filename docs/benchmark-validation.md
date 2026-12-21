# Offline benchmark validation

Run this example from the repository root with Go 1.27 and prepared
dependencies. It uses a synthetic uppercase task and a public practice
holdout. Never commit actual hidden cases or private answer keys.

```sh
fixtures=internal/benchmark/testdata
go run ./cmd/menger benchmark validate \
  --config "$fixtures/config.yaml" --project example \
  --manifest "$fixtures/benchmark.json" --dataset "$fixtures/dataset.json" \
  --inputs "$fixtures/inputs" --answers "$fixtures/answers"
```

Expected stdout

```json
{"cases":2,"measured_trials":12,"warmup_trials":4,"total_trials":16}
```

The two development cases each have three measured repetitions and one
warmup per arm. The holdout case is excluded from the count. To check that
split, change the schedule's split in a separate copy of the definition
to `holdout`. Expect one case, six measured trials and two warmups.

The validator reads the explicit YAML v1 settings and compares the supplied
project ID with the definition. It does not consult the project registry,
create state, run an evaluator or launch a candidate. Matching an ID checks
scope only. The caller must be authorized to read both stores. Diagnostics
omit source paths and contents. Exit 0 means the plan validated, 2 signals
usage or invalid input, and 1 signals an operational failure such as being
unable to open the specified manifest.

## Definition and counts

See the [example definition](../internal/benchmark/testdata/benchmark.json)
and [definition schema](../schemas/benchmark.json). A reference, a candidate,
a dataset and each evaluator are identified by an ID, exact semantic version
and lowercase SHA-256 digest. The example uses synthetic component pins.
The validator checks their form and verifies dataset bytes. It does not
resolve executable components. Evaluator IDs must be unique.

- Use the explicit split and a nonnegative seed. Measured trials equal
  selected case count × repetitions × two arms. Warmups use the same
  formula. The total must fit the supplied limit and cannot exceed
  1,000,000. The validator checks the factors before multiplying.
- Declare a positive per-trial timeout up to 86,400,000 milliseconds and
  output bound up to 16 MiB. These are declarations for future execution.
- Correctness is required. Other selectable metrics are reliability,
  cost and latency. Specify nonnegative margins in basis points for
  reliability, currency millionths for cost and nanoseconds for latency.
  Numeric values must use signed 64-bit integer literals within schema bounds.

## Immutable records and split boundaries

The [dataset manifest](../internal/benchmark/testdata/dataset.json) is
pinned by the exact bytes of the file, including its trailing newline.
Use a trusted definition as the source of the expected digest. A digest
cannot authenticate a definition that an untrusted party can also replace.

The [dataset schema](../schemas/dataset.json) requires a stratum and split
for every case. Each ID begins with an ASCII letter or digit and contains
only letters, digits, underscores or hyphens, up to 96 characters. Store the
exact input and answer bytes as `<id>.data` in two distinct, non-nested
directories. Records may be binary. Keep them regular, single-link files.
The validator rejects links as store roots or record files, case-insensitive
ID collisions, shared input digests across splits, mismatched versions or
digests, and an empty selected split.

The controller verifies both stores across the entire manifest. It keeps
selected records in manifest order and exposes answers separately. Pass
only the copy returned by `Dataset.Input(id)` to a candidate. Never pass
the dataset, answer store, controller filesystem or full manifest.
These data boundaries alone do not isolate an executing process.

Limits are 4,096 cases, 1 MiB per record and 64 MiB total across both
stores. Each JSON document is limited to 2 MiB and 24 nesting levels.
Unknown keys, duplicate names at any depth and unsupported schema versions
are rejected. Schemas resolve locally using [shared definitions](../schemas/benchmark-common.json)
and the existing [component version pattern](../schemas/component.json).

## Reading evidence

The [evidence fixture](../internal/benchmark/testdata/evidence.json) and
[evidence schema](../schemas/evidence.json) describe a study with nested
trials, ordered attempts, optional result artifacts, checks and measurements.
The Go reader `benchmark.ReadEvidence(reader, projectID)` requires a matching
project. Children inherit that project and study. Trial IDs, attempt IDs
and the combination of arm, case, repetition and warmup flag must be unique
within their respective study scopes. The arm selects the pinned component.

Environment, configuration, price and evaluator versions are explicit.
Model and provider identities are optional. UTC timestamps must use a
trailing Z and at most nine fractional digits. Durations use nonnegative
nanoseconds. Omit an unavailable measurement. Zero is measured, and null
is invalid. Charges are unique by currency and category within an attempt.

Execution status and check verdicts are distinct. A completed process may
have no checks. A pass requires successful execution, the matching artifact
digest and an exact declared evaluator pin. Negative checks also identify
the tested artifact. Evaluator errors and unavailable checks can be recorded
without an artifact. Validation checks internal consistency. It cannot
establish that a declared program ran or that a reported measurement is true.
