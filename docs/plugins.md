# Local plugins

Use only trusted programs. Both enablement and invocation execute code with
your privileges in the registered workspace. The child receives only
`PATH=/usr/bin:/bin` from the host. It can read files, write to the workspace
and access the network. A grant controls host dispatch. It provides no OS
sandbox, authentication of the author or containment of detached processes.
Review the executable, its interpreter and the workspace before enabling it.

## Try a disposable plugin

Build the binary and initialize the temporary home in the
[README](../README.md). For an existing installation, back up the closed
database before running `init` to upgrade to revision 14. New installations start
without any project grants. Restore the backup with the previous binary to roll back.

This example uses a fixed shell responder for a single action with no input.
Use a JSON parser for real plugins. The example creates a fresh project and
lists the plugin without launching it.

```sh
export HOME="$demo"
m="$demo/menger"
cfg="$demo/config.yaml"
dir="$demo/plugins"
mkdir "$dir" "$demo/plugin-work"
p=$("$m" project register --config "$cfg" --root "$demo/plugin-work" --name plugins)
cat > "$dir/demo.plugin.json" <<'JSON'
{"schema_version":1,"component":{"schema_version":1,"id":"demo","version":"2.0.0"},"entry_point":"demo","protocol_versions":[1],"observed":[],"controlled":["greet"]}
JSON
cat > "$dir/demo" <<'SH'
#!/bin/sh
IFS= read -r init || exit 1
echo '{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"2.0.0"},"observed":[],"controlled":["greet"]}}'
IFS= read -r call || exit 0
echo '{"jsonrpc":"2.0","id":"2","result":{"output":"hello"}}'
SH
chmod 700 "$dir/demo"
"$m" plugin list --config "$cfg" --project "$p" --dir "$dir"
```

Set `pin` to the reviewed 64-character value from the list. Only the exact
manifest and executable bytes match. Even a whitespace change to the manifest
requires a new pin.

```sh
"$m" plugin enable --config "$cfg" --project "$p" --dir "$dir" --pin "$pin" --grant greet
"$m" plugin run --config "$cfg" --project "$p" --dir "$dir" --pin "$pin" \
  --action greet --label greeting --check-label contents --timeout 10s
"$m" plugin disable --config "$cfg" --project "$p" --pin "$pin"
```

The run returns the attempt IDs, host status and elapsed time, and
`result.output` equal to `hello`. Treat output as untrusted data. Optional
`--input FILE` supplies UTF-8 text. The entire encoded request must fit one
frame. Use `--task ID` instead of both labels to retry an existing task.
Plugin completion still needs [independent verification](local-execution.md).
Use `--artifact FILE` for a workspace artifact that a verifier can check.
The ledger tracks each run and its status, including failures, without
storing request bodies, replies, plugin stderr or plugin error messages.

## Discovery and grants

- Supply one local directory per command. Discovery reads direct children
  ending in `.plugin.json` in filename order. No recursive search, execution,
  state writes or registry access occurs. A missing directory, duplicate
  component ID and version, invalid manifest or invalid executable fails
  the listing. An empty directory gives an empty JSON array.
- The [v1 manifest](../schemas/plugin.json) embeds an exact
  [component](../schemas/component.json). Use a simple executable basename
  beside the manifest. Both files must be regular files without symlinks.
  Limits are 1,024 directory entries, 64 KiB per manifest, 128 MiB per
  executable and 512 MiB of executable reads per scan. The pin is lowercase
  hex SHA-256 of the raw 32-byte manifest SHA-256 followed by executable bytes.
- A compatible candidate starts `disabled`. A project grant makes it
  `available` and lists the granted actions. A candidate with no common
  protocol version is `incompatible`. Use a comma-separated subset of
  `controlled` with `--grant`. Grant `cancel` separately in that list for
  cooperative cancellation. It is reserved and cannot be invoked as work.
- Enablement probes initialization and clean exit on EOF, then rechecks the
  pin before replacing the project's prior selection for that component ID
  in one SQLite statement. Keep the prior files intact during upgrades.
  A failed probe leaves the old grant unchanged. Disable by exact pin even
  if the files disappeared. Confirmed project purge removes its grants.
- Each invocation uses a fresh process. The host checks the grant before
  launch, hashes the staged executable in a private temporary directory,
  checks the negotiated declaration and rechecks authorization before sending
  the action. Revocation blocks future dispatch. It cannot undo work already
  dispatched. There is no automatic retry after a crash.

## JSON-RPC 2.0 over stdio, profile 1

Use one UTF-8 JSON object per line, terminated by LF, at most 65,536 bytes
before LF. Use stdout only for replies. The host discards stderr. Unknown
fields, duplicate keys, nulls, mismatched string IDs, batches, extra output
and malformed or oversized frames fail the exchange. Use integer literals
for versions and measurements. JSON object key order is irrelevant.

The host first offers protocol versions. The plugin chooses a common version
and returns its exact component and both capability arrays in manifest order.
The manifest schema, component SemVer and protocol version evolve independently.
Each example pair shows the request followed by the reply.

```jsonl
{"jsonrpc":"2.0","id":"1","method":"initialize","params":{"protocol_versions":[1]}}
{"jsonrpc":"2.0","id":"1","result":{"protocol_version":1,"component":{"schema_version":1,"id":"demo","version":"2.0.0"},"observed":["duration_ms","tokens"],"controlled":["greet","cancel"]}}
```

For a probe the host closes stdin here. For work it sends one invocation.
Return a string output. Report only declared measurements as nonnegative
64-bit integers. Here duration is measured zero and token count is unknown.

```jsonl
{"jsonrpc":"2.0","id":"2","method":"invoke","params":{"action":"greet","input":"Ada"}}
{"jsonrpc":"2.0","id":"2","result":{"output":"Hello Ada","duration_ms":0}}
```

Return either a result or an error. Use -32001 for incompatibility, -32002
for a denied or unsupported action and -32003 for execution failure. Supply
a nonempty message. The host maps other codes to a protocol error.

```json
{"jsonrpc":"2.0","id":"2","error":{"code":-32002,"message":"unsupported action"}}
```

Initialization has a five-second limit, invocation five minutes, and clean
exit after stdin EOF one second. A shorter caller deadline takes precedence.
During an authorized cooperative cancellation the host sends this notification
without expecting a separate reply.

```json
{"jsonrpc":"2.0","method":"cancel","params":{"id":"2"}}
```

The host allows up to 200 ms for cooperative cancellation. It terminates the
process group on failure or cancellation, waits for the direct child and
removes the staged copy. Success requires a valid reply, clean EOF and exit
status zero.
