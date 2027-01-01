# Approved tools and workflows over MCP

Menger serves one registered project over stdin and stdout. It opens no
network listener and starts no tunnel. A local operator selects the project,
approved operations and installed plugins. Every invocation runs trusted
local code with the operator's privileges. Only expose actions safe for
arbitrary text from the intended client.

## Local setup

Start with the [disposable plugin](plugins.md) and its shell variables.
Use a fresh disposable home, keep the same shell and set `pin` to the
reviewed value. The example grants a fixed greeting action. It ignores
the input, so it is safe to repeat for this demonstration.

```sh
"$m" plugin enable --config "$cfg" --project "$p" --dir "$dir" --pin "$pin" --grant greet
ops="$demo/operations.json"
cat > "$ops" <<JSON
{
  "schema_version": 1,
  "project_id": "$p",
  "operations": [
    {"name": "greeting", "timeout_ms": 5000, "steps": [
      {"pin": "$pin", "action": "greet", "expected_output": "hello"}
    ]},
    {"name": "greet_twice", "timeout_ms": 10000, "steps": [
      {"pin": "$pin", "action": "greet", "expected_output": "hello"},
      {"pin": "$pin", "action": "greet", "expected_output": "hello"}
    ]}
  ]
}
JSON
```

Set your MCP client's stdio command to the absolute binary path and use
the following arguments with their expanded values. Use the same HOME as
the initialized installation. A local server without both optional flags
has an empty catalog. Supplying only one flag fails.

```sh
"$m" mcp serve --config "$cfg" --project "$p" --dir "$dir" --operations "$ops"
```

For a manual check, start the server, send each line below in order and
wait for each request's reply. The initialized notification has no reply.
Leave stdin open until the workflow finishes. EOF ends the session and
cancels any active work.

```jsonl
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"local-check","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"greet_twice","arguments":{"schema_version":1,"input":""}}}
```

The last response should have `isError: false` and two verified entries in
`structuredContent.steps`. Copy a returned run ID into `run` and inspect
the corresponding execution and independent check locally.
See [Codex attribution](agents.md#link-a-codex-task-to-an-approved-tool)
to attach one client turn to a checked single-step call.

```sh
"$m" inspect --config "$cfg" --project "$p" --run "$run"
```

## Execution policy

- Keep the operations file in an operator-controlled location. It is a
  strict v1 JSON document of at most 64 KiB. Restart after policy edits.
  Select 1–16 distinct names matching `^[a-z][a-z0-9_]{0,47}$`. Each
  operation has 1–8 ordered steps and a total timeout of 1–300000 ms.
  Each step requires the exact plugin pin, a granted action and an expected
  string. The reserved cancellation action cannot be used as work.
- Only fully available operations appear in discovery. The host checks the
  entire chain before launch. The [plugin host](plugins.md) rechecks each
  pin and project grant at execution. The caller supplies only the schema
  version and input string. Strings for input and expected output are
  limited to 4,096 Unicode code points each.
- The first step receives the input. The host compares each output byte for
  byte with its expected UTF-8 string and binds the check to the recorded
  output digest. The verified string becomes the next input. This policy
  checks text only. It makes no claim about side effects or file contents.
- Each attempted step has its own local task, run and execution step, plus
  a check ID when verified or mismatched. An ordered response links them.
  A failure stops the chain, marks later entries skipped and sets
  `isError`. Prior side effects remain. If persistence is uncertain,
  inspect local history before retrying.
- The host returns structured JSON and equivalent text. It discloses tool
  names, schemas, step counts, opaque local references, indexes and statuses.
  It omits project IDs, paths, pins, expected answers, inputs, plugin output
  and stderr. Local storage retains normal ledger metadata and result digests.
- The [handshake protocol](https://modelcontextprotocol.io/specification/2025-11-25/basic/lifecycle)
  supports 2025-06-18 and 2025-11-25. For other offers the host returns
  2025-11-25. A client unable to use that version must disconnect.
  [Per-request negotiation](https://modelcontextprotocol.io/specification/2026-07-28/basic/lifecycle)
  supports 2026-07-28 with `server/discover` and required version and
  capabilities metadata. It grants no legacy session access.
- Use one UTF-8 JSON-RPC object per LF-terminated line, up to 64 KiB
  before LF. Oversized or truncated frames end the connection. The CLI
limits each stdout pipe write to five seconds. One tool
  call runs at a time. Send `notifications/cancelled` with the original
  `requestId` to stop it. A cancelled call receives no further result.
  The server writes only protocol data to stdout.

## Private ChatGPT connection

This is an optional, single-operator integration using the
[OpenAI Secure MCP Tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels).
Keep the tunnel and plugin restricted to the intended operator. The tunnel
runtime authenticates to OpenAI with its restricted runtime key. Menger
authorizes the local process through a private, expiring access file. It
does not authenticate individual ChatGPT users. Anyone allowed to use
this tunnel can request the granted actions. Avoid shared or public
deployment without separate user authentication and authorization.

### Local opt-in

Review the complete operations file. For a smaller remote catalog, create a
separate file with only the intended operations and use that path throughout.
Generate a fresh owner-only access file authorizing this exact project and
policy for 15 minutes. This example uses Python 3 for local setup only.

```sh
access="$demo/chatgpt-access.json"
python3 - "$p" "$ops" "$access" <<'PY'
import datetime, hashlib, json, os, pathlib, sys
project, ops, access = sys.argv[1:]
expiry = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(minutes=15)
grant = dict(schema_version=1, project_id=project, expires_at=expiry.isoformat(),
             operations_sha256=hashlib.sha256(pathlib.Path(ops).read_bytes()).hexdigest())
with os.fdopen(os.open(access, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "w") as f:
    json.dump(grant, f)
PY
```

Test the restricted command with the manual exchange above before setting up
a tunnel. The same policy, grants, verification and redaction apply.

```sh
"$m" mcp chatgpt --config "$cfg" --project "$p" --dir "$dir" --operations "$ops" --access "$access"
```

The grant expires at the RFC 3339 timestamp, at most 24 hours after
startup. Deleting or changing it revokes the running session's tool access.
The host checks access before listing, dispatch, each step and delivery,
and polls every 200 ms during work. Stop the tunnel and server to end
access permanently, then remove the grant. Disable the plugin pin to
revoke its underlying project grant too.

### Optional live check outside CI

1. Follow [OpenAI's tunnel setup](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels)
   to associate a dedicated tunnel with the intended ChatGPT workspace.
   Install the official client and provide its restricted runtime key through
   the client's environment. Keep secrets out of command arguments, files
   and chat. Use a host where the child can access the correct HOME.
2. With the previous local test stopped, use the following profile for
   absolute paths without spaces. Set `TUNNEL_ID` locally. Keep a single
   runtime active per stdio tunnel. Never forward the unrestricted local
   serve command.

   ```sh
   tunnel-client init --sample sample_mcp_stdio_local --profile menger-private \
     --tunnel-id "$TUNNEL_ID" \
     --mcp-command "$m mcp chatgpt --config $cfg --project $p --dir $dir --operations $ops --access $access"
   tunnel-client doctor --profile menger-private --explain
   tunnel-client run --profile menger-private
   ```

3. In [ChatGPT's custom MCP setup](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt),
   choose the private tunnel. Select no additional app authentication only
   for this isolated single-operator test. Review the tool names and schemas.
   Keep explicit confirmation enabled for each action. If your workspace
   cannot restrict access to the intended operator, stop here.
4. Ask ChatGPT to call `greet_twice` with schema version 1 and empty input.
   Check both returned run IDs locally. Revoke the grant, confirm the next
   request fails and check that local history has no new executions. Disconnect
   the plugin, stop the runtime and revoke temporary tunnel credentials.
   No live credentials or tunnel are required by the offline tests.
