# Coding agents and execution hooks

Start with the [local example](local-execution.md). Use the same HOME,
binary `m`, configuration `cfg` and project `p`. Each integration is optional.
Menger reads only the stream you supply. It never searches session directories
or requires another client to be installed.

## Compatibility and controls

The adapter versions below describe Menger's offline fixtures. No live model
session or end-to-end client compatibility was tested. Check the flags and
sample event shapes for your installed release before relying on coverage.

| Source | Fixture reference | Observed | Controls |
| --- | --- | --- | --- |
| `claude-code` | [Claude Agent SDK 0.2.80 event types](https://unpkg.com/@anthropic-ai/claude-agent-sdk@0.2.80/sdk.d.ts), [Claude Code print mode](https://code.claude.com/docs/en/headless) | `system/init` and terminal `result`, aggregate usage, optional tool hooks | None |
| `gemini` | [Gemini CLI core 0.34.0 stream types](https://unpkg.com/@google/gemini-cli-core@0.34.0/dist/src/output/types.d.ts) | `init`, error severity and `result` with optional aggregate stats | None |
| `codex` | [Codex CLI 0.180.0 events](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/exec/src/exec_events.rs), local version and MCP flag checks | Turn boundaries, errors, aggregate usage, optional tool hooks and MCP result | Only the separately granted MCP operations below |

All three Menger stream adapters use version 1.0.0. Observation cannot
cancel a client, approve a tool or change its result. Stopping observation
only cancels ingestion. Client stderr and exit status remain the caller's
responsibility. In a shell pipeline use `pipefail` or collect both statuses.

## Observe one attempt

The examples use synthetic data. Pipe the output of a separately authorized
`claude -p "…" --verbose --output-format stream-json` or
`gemini -p "…" --output-format stream-json` in place of the corresponding
`printf` to observe a real invocation. A live client can use credentials,
incur costs and change the workspace.

```sh
printf '%s\n' '{"type":"system","subtype":"init"}' \
  '{"type":"result","subtype":"success","is_error":false,"usage":{"input_tokens":5,"cache_creation_input_tokens":2,"cache_read_input_tokens":3,"output_tokens":0}}' |
  "$m" observe --config "$cfg" --project "$p" --source claude-code \
    --label review --check-label independent

printf '%s\n' '{"type":"init"}' '{"type":"result","status":"success"}' |
  "$m" observe --config "$cfg" --project "$p" --source gemini \
    --label review --check-label independent
```

Use one newline-terminated JSON object per line, up to 1 MiB per line.
See the [passive Codex example](local-execution.md#observe-a-supplied-stream).
Replace both labels with `--task TASK_ID` to record a retry. To verify an
artifact, add `--artifact result.txt` to the observation and use its returned
`run_id` with the [independent verifier](local-execution.md#first-task).
A successful result leaves verification pending.

Only aggregate result counts enter usage. Message content, intermediate tool
output and session IDs are discarded. Claude input sums [uncached input,
cache writes and cache reads](https://platform.claude.com/docs/en/build-with-claude/prompt-caching)
when all three are present. Gemini's `cached` is already part of
`input_tokens`. Missing fields stay unknown. The examples report ten input
tokens and zero output for Claude, and no known token counts for Gemini.
A Claude error subtype or `is_error: true` and a Gemini error result or
error-severity event fail the attempt. A Gemini warning or recovered tool
error alone does not. Malformed or unknown records and unmatched turns can
leave an incomplete attempt. Stop piping to disable observation.

## Record passive hooks

Configure a trusted local command hook for [Claude Code](https://code.claude.com/docs/en/hooks)
or [Codex](https://developers.openai.com/codex/hooks/). Register the same
executable for `PreToolUse` and `PostToolUse`, plus `PostToolUseFailure`
on Claude Code. Limit the matcher to tools you want to observe. For example,
use this executable script with absolute paths and your fixed project ID.
Change the source to `codex` for Codex.

```sh
#!/bin/sh
[ -n "$MENGER_RUN_ID" ] || exit 0
exec /absolute/path/menger hook --config /absolute/path/config.yaml \
  --project PROJECT_ID --run "$MENGER_RUN_ID" --source claude-code
```

Start the trusted client under `run --hooks v1`. The child receives
`MENGER_RUN_ID`. Make sure the client passes it to the script. The project
and run select the original execution step, including its task and attempt.
The ledger records `hook.enabled` when the run starts. Only that attempt
accepts callbacks. Retries need their own `--hooks v1` flag. Runs created
before this marker was introduced ignore new callbacks.
Use the normal [run environment allowlist](local-execution.md#first-task)
and keep client output private. This offline child simulates both callbacks.

```sh
"$m" run --config "$cfg" --project "$p" --hooks v1 \
  --label hook-test --check-label independent -- /bin/sh -c '
  for event in PreToolUse PostToolUse
  do
    printf "{\"hook_event_name\":\"%s\",\"tool_use_id\":\"call_1\"}\n" "$event" |
      "$1" hook --config "$2" --project "$3" --run "$MENGER_RUN_ID" --source codex
  done' sh "$m" "$cfg" "$p"
```

- `hook` reads one JSON object through EOF, with a 64 KiB limit and one
  second for stdin. Allow additional time for process startup and database
  contention. The command exits zero with no output even on bad flags,
  storage failure or dropped input. It never authorizes or launches work.
  An `action` field is rejected. Use separately granted MCP tools for actions.
- `inspect --run ID` shows `hook.started` and `hook.completed`. Completion
  means the post callback arrived. A Claude failure becomes `hook.failed`
  or `hook.cancelled` when `is_interrupt` is true. Some interruptions
  produce no callback. Hooks add no tokens, exit status or verdict.
- Menger retains local IDs, receipt time, fixed kinds and a digest scoped to
  the project, run, source and `tool_use_id`. IDs accept 1–256 ASCII letters,
  digits, periods, colons, underscores or hyphens. Matching digest prefixes
  pair `.begin` and `.end` events. Exact repeats are ignored. Orphan ends,
  conflicting outcomes, late events, malformed payloads and read timeouts
  mark at most one `hook.gap` per run when storage is available.
- A gap or an unmatched start means partial coverage. Entirely missing pairs
  and failed writes can be invisible. Absence of a gap cannot prove complete
  delivery. Omit `--hooks v1` and remove the command hook to disable capture.

## Link a Codex task to an approved tool

Follow [local MCP setup](mcp.md#local-setup) in the same environment.
Keep just the single-step `greeting` operation for this example. Review the
plugin, enable its pinned `greet` grant and review the operations file before
[registering the stdio server](https://developers.openai.com/codex/mcp/).
Use the literal server name `menger`. The following commands configure
Codex and run a live task, so use a dedicated client configuration.

```sh
codex mcp add menger -- "$m" mcp serve --config "$cfg" --project "$p" \
  --dir "$dir" --operations "$ops"
codex exec --json 'Call greeting once on menger with schema_version 1 and empty input.' |
  "$m" observe --config "$cfg" --project "$p" --source codex --link mcp
```

The host rechecks grants and runs its own exact-output comparison. The
importer requires one turn and one distinct `item.completed` MCP call
with a single-step v1 `result.structured_content`. It checks the operation,
project, task, run, execution step, invocation marker and completed check
against local history. A denied or unavailable call, missing check, multiple
operations or a workflow cannot be linked. No fallback action runs.
Use passive observation for broader sessions.

The returned IDs identify the existing execution. The printed status and
duration describe ingestion. Inspect that run for `tool.invoked`, the
independent check and `client.completed`, `client.failed`, `client.cancelled`
or `client.incomplete`. The client cannot change the execution or verdict.
These events use local receipt times. Cancellation before a complete tool
reference arrives leaves the original tool history alone.

One transaction reserves `client.usage` for the first import of that
checked call. A linked replay must match the earlier linked status and
the original token counts and coverage. Exact replays are a no-op. Missing
counts differ from zero. A conflicting linked import leaves history unchanged.

A separate passive import creates its own attempt. When both streams
identify the same single call and agree on usage, the later attribution
shows `client.overlap` and contributes no extra usage. A conflicting passive
import closes its new attempt as incomplete with `client.conflict`. Both
paths reject conflicting usage with exit code 2 and preserve the original
measurement. Partial streams without that reference cannot be reconciled. Use
only one import path for them. Linked usage appears under the execution
step in `usage`. The `operations` report covers passive observation steps.

Stop the pipeline, run `codex mcp remove menger` and revoke the
[project grant](plugins.md) to disable future calls. Removing client
configuration leaves historical evidence in place.
