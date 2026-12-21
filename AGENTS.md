# Menger engineering conventions

## Scope and workflow

- Work from one reviewed issue in the current milestone. Check dependencies and restate acceptance criteria before changing behavior. Flag new scope separately.
- Branch from current `main` with the actual issue number, for example `feat/2-cli-entry-point`. Check the working tree first and preserve unrelated edits.
- Obtain explicit authorization before committing, pushing, merging or publishing external updates. Preserve the configured Git author and committer. Never add unsolicited co-author trailers.
- Use commit messages such as `feat(cli): add version output (#2)`. Link the issue in the pull request and explain behavior, verification, risks and rollback where relevant.

## Code and boundaries

- Use Go and prefer the standard library. Explain new dependencies, their licensing, maintenance and test impact. Keep modules tidy.
- Add packages as needed. Keep `main` thin, dependencies explicit and interfaces small at their point of use. Keep provider details inside adapters.
- Preserve standalone local operation. Core behavior must work without a Git checkout, specific project language, AI account or external service.
- Validate external inputs. Distinguish missing measurements from zero. Version public data contracts and document compatibility effects.
- Limit writes and network access to declared operations. Allowlist diagnostic fields and keep raw inputs out of errors.
- Never track private plans, discussions, transcripts, credentials, raw sessions, local databases, telemetry or generated binaries. Inspect staged paths and contents before any authorized commit.

## Verification

- Add automated tests for behavior and failure paths. Prefer table tests, synthetic fixtures, temporary directories and injected dependencies. Keep core tests runnable offline after dependency preparation. Never weaken existing tests.
- For documentation changes, review the rendered text, links and file list. Check for private data and unsupported claims.
- Once the Go module exists, check changed Go files with `gofmt -l`. From the repository root, run `go mod verify`, `go vet ./...`, `go test ./...` and `go build ./...`. Run `go test -race ./...` on supported hosts for concurrency changes.
- Exercise migrations on fresh and existing files. Repeat application and verify rollback on failure. Never edit an applied migration.
- Benchmark performance-sensitive changes on comparable inputs and report the environment and variance. Protect correctness and reliability.
- Document consequential decisions and user-visible changes. Report checks run, failures, skipped checks and remaining risks accurately. Claim passing CI only with evidence.
