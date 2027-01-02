# Menger

Menger aims to help people measure AI-assisted workflows, verify outcomes and compare changes across projects, languages, models and agents. The core is designed to work locally without a hosted service or AI account.

## Try the local CLI

Use Go 1.27 on Linux or macOS. Run these commands from the repository root.
The temporary directory keeps both the binary and the example state outside the checkout.

```sh
go mod download
demo=$(mktemp -d)
go build -o "$demo/menger" ./cmd/menger
printf 'version: 1\nlog_level: info\n' > "$demo/config.yaml"
"$demo/menger" --help
"$demo/menger" --version
"$demo/menger" config validate --config "$demo/config.yaml"
HOME="$demo" "$demo/menger" init --config "$demo/config.yaml"
```

Validation reads one explicit regular YAML file up to 64 KiB and writes no state.
Version 1 requires integer `version: 1`. Optional `log_level` accepts `debug`,
`info` (default), `warn` or `error`. Unknown fields, duplicate keys, aliases
and multiple documents fail validation. Development builds report `dev`.

Run the last command twice. Both runs should report `schema revision 14`.
Delete the temporary demo directory after inspecting it. For ordinary use,
omit the HOME override. The local ledger and migration history reside in
`~/.local/share/menger/menger.db` on Linux or
`~/Library/Application Support/menger/menger.db` on macOS.

Use a trusted, user-owned home directory. The CLI rejects symlinks beneath
the home on the state path, group/world-writable parents, and unsafe state
permissions. The application directory requires 0700 and database files
require 0600. This boundary assumes trusted processes under the same user.
If initialization fails, inspect ownership and history before retrying.
Never discard an existing database to bypass an error.

See [Local execution](docs/local-execution.md) for running, checking and
reporting on tasks. The [generic CLI adapter](docs/local-execution.md#generic-cli-adapter)
can run a trusted program in a project subdirectory without a shell or agent.

See [Coding agents and execution hooks](docs/agents.md) for Claude Code,
Gemini CLI and Codex streams, passive tool callbacks and Codex MCP attribution.

See [Direct inference](docs/inference.md) for project grants, call limits,
OpenAI-compatible Chat Completions and local Ollama. A fresh installation
has no enabled providers. Existing installations need a backup and `init`
to upgrade to database revision 14.

Results go to stdout. Structured diagnostics on stderr use fixed operation
and code values. Exit 0 means success, 2 means invalid usage or configuration,
and 1 means an operational failure or unsuccessful task or check. The passive
`hook` command always exits zero and stays silent. No model, account or network is needed
to run the built CLI.

See [Local plugins](docs/plugins.md) to discover, enable, run and disable a
trusted executable using project-specific grants and JSON-RPC over stdio.

See [MCP tools and workflows](docs/mcp.md) for a project-scoped stdio server,
verified multi-step operations and optional private ChatGPT access.

See [Local skills](docs/skills.md) to register versioned instructions, resolve
dependencies and preview or install skills for Codex and Claude Code.

## Validate a benchmark

The [benchmark guide](docs/benchmark-validation.md) includes a synthetic
uppercase task, separate input and answer stores, and an example evidence
record. Validate the plan offline before initializing a database. Validation
counts trials without launching any component. See the [paired trial guide](docs/benchmark-trials.md)
for the internal runner, recovery and comparison APIs. The
[analysis guide](docs/benchmark-analysis.md) covers offline reports,
replay authorization and independent reproduction.

See the [supervised formatting experiment](docs/supervised-cycle.md) for a local approval and rollback exercise.

## Verify a clean checkout

Prepare dependencies with `go mod download`, then run the checks below.
CI runs on Ubuntu 24.04 and macOS 15 with Go 1.27.x. Linux also runs the
race detector. Run the race check locally with a supported C toolchain.

```sh
set -e
files=$(gofmt -l .)
test -z "$files" || { echo "$files"; exit 1; }
go mod verify
go vet ./...
go test ./...
go test -race ./...
go build ./...
test -z "$(git status --porcelain)"
```

Use `go test -run '^$' -bench=. -benchmem -count=5 ./internal/config ./internal/storage`
to compare YAML decoding and fresh versus current database initialization.
Report the machine, toolchain, median, spread and allocations. Storage timing
includes open, migrate and close. Fresh runs exclude file cleanup.

## Contracts and dependencies

The [JSON Schemas](schemas/) describe closed v1 records. Reject duplicate
keys before validation and enable format checks. Use integer literals for
schema versions and milliseconds. Missing duration means unknown, while
zero is a measurement. Adapter declarations convey capability only.
Add shared Go and schema fixtures for changes. Preserve existing readers
by introducing a new wire version for incompatible shapes. Component
SemVer and database revisions evolve independently.

- `go.yaml.in/yaml/v3` (MIT and Apache 2.0) exposes nodes for explicit type, key and alias checks.
- `modernc.org/sqlite` (BSD 3-Clause) keeps the CLI build free of a C compiler at the cost of more transitive code and compile time. Exercise locking, rollback and reopen tests on upgrades.
- `github.com/santhosh-tekuri/jsonschema/v6` (Apache 2.0) validates draft 2020-12 benchmark documents at runtime and checks contract fixtures in tests. Benchmark schemas are embedded and external resolution is disabled.

Review module and checksum changes, maintenance status and licenses on upgrades.
Run malformed-input and schema parity tests before accepting dependency updates.

## Contributing

1. Choose a reviewed issue in the current milestone and check its dependencies.
2. Create a branch from current `main` using the issue number, such as `chore/1-repository-conventions`.
3. Keep the change focused on the acceptance criteria. Include tests for behavioral changes.
4. Link the issue in the pull request and report what you verified and what remains unchecked.

Agents must obtain explicit authorization before committing, pushing, merging or publishing external updates. See [AGENTS.md](AGENTS.md) for engineering, privacy and testing conventions.
