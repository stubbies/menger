# Direct inference

Use `infer` for one bounded text completion. A project grant selects exactly
one provider, endpoint, credential source, model and set of limits. Menger
has no default provider. The CLI writes text to a new file you select.
An independent `verify` command decides whether the result meets the task.

## Setup and rollback

Use the [local example](local-execution.md#first-task) to initialize a
disposable home and project. Keep `HOME`, `m`, `cfg` and `p` from that
example. The workspace in these examples is `$demo/work`. Database revision
14 adds empty grant and reservation tables. Before upgrading an existing
installation stop all writers, back up the closed database and run
`"$m" init --config "$cfg"`. To roll back, restore that backup with the
previous binary. Later local history will be absent from the backup.
Configuration version 1 and existing export records are unchanged.

Run the offline checks without a model, account or external connection
after preparing dependencies. Tests bind temporary loopback ports.

```sh
GOPROXY=off go test -count=1 ./internal/inference
GOPROXY=off go test -count=1 ./internal/cli -run '^TestInferCLI$'
```

The following setup examples are for actual servers. Review each grant
before enabling it. Prompt files, output files, grants and provider keys
belong outside source control. Use a private workspace.

## Choose a local Ollama model

Use a trusted, local-only Ollama server with the model already installed.
Set [`OLLAMA_NO_CLOUD=1`](https://docs.ollama.com/faq) on the server
and restart it before use. From the server's
[installed model list](https://docs.ollama.com/api/tags), copy an exact
tag and its 64-character lowercase hex digest into `model` and `digest`.
This command queries only the loopback address.

```sh
curl --noproxy '*' -fsS http://127.0.0.1:11434/api/tags
```

Create a local [v1 grant](../schemas/inference-grant.json) in the same shell.
The commands below assume the example model runs without a monetary charge.

```sh
umask 077
grant="$demo/local.json"
cat > "$grant" <<JSON
{
  "schema_version": 1,
  "project_id": "$p",
  "provider": "ollama",
  "endpoint": "http://127.0.0.1:11434",
  "model": "${model:?set an installed name:tag}",
  "digest": "${digest:?set the installed digest}",
  "credential_env": "none",
  "max_output_tokens": 64,
  "timeout_ms": 60000,
  "max_calls": 5,
  "budget_micros": 0,
  "max_call_micros": 0
}
JSON
```

The Ollama adapter accepts only HTTP origins with literal loopback IPs,
including `[::1]`. It sends no credential. Before sending the prompt it
matches the installed name and digest and requires `completion` in
[model capabilities](https://docs.ollama.com/api-reference/show-model-details).
It rejects cloud tags and advertised remote hosts or models. It sends one
[chat request](https://docs.ollama.com/api/chat) with streaming disabled
and an explicit [`num_predict` limit](https://docs.ollama.com/modelfile).
The response must name the same model. Keep the installation stable during
a request. The server resolves a tag at generation time, so Menger cannot
attest to loaded weights or prevent a separate server from making its own
network calls.

## Run and verify

```sh
pin=$("$m" provider enable --config "$cfg" --project "$p" --file "$grant")
printf '%s' 'Return the word hello in lowercase with no punctuation or newline.' > "$demo/prompt"
printf '%s' 'hello' > "$demo/work/expected.txt"
"$m" infer --config "$cfg" --project "$p" --grant "$grant" \
  --prompt "$demo/prompt" --max-output-tokens 32 --artifact local.txt \
  --label greeting --check-label exact
```

Set `run` and `task` to the returned `run_id` and `task_id`. Text is
preserved byte for byte, including whitespace. A successful response may
still fail the byte comparison.

```sh
"$m" verify --config "$cfg" --project "$p" --run "$run" \
  --artifact local.txt --verifier cmp-v1 -- cmp -s local.txt expected.txt
"$m" inspect --config "$cfg" --project "$p" --run "$run"
"$m" usage --config "$cfg" --project "$p" --format json
"$m" provider disable --config "$cfg" --project "$p" --pin "$pin"
```

## Switch to an OpenAI-compatible provider

This path sends the prompt and bearer credential to the chosen origin and
may incur charges. Use an operator-trusted HTTPS origin and a fixed model
snapshot that the server returns verbatim. Check its price and the maximum
cost of one request before choosing limits. HTTP is accepted only for
literal loopback test endpoints. Set `endpoint`, `snapshot`, `cap` and
`per_call` in the shell. Supply the key through the named environment
variable using your normal secret manager. Never place a key in the file.

```sh
grant="$demo/hosted.json"
cat > "$grant" <<JSON
{
  "schema_version": 1,
  "project_id": "$p",
  "provider": "openai",
  "endpoint": "${endpoint:?set the HTTPS origin without a path}",
  "model": "${snapshot:?set a fixed model ID}",
  "credential_env": "MENGER_PROVIDER_KEY",
  "max_output_tokens": 64,
  "timeout_ms": 30000,
  "max_calls": 2,
  "budget_micros": ${cap:?set the total USD microdollars},
  "max_call_micros": ${per_call:?set the maximum USD microdollars per call}
}
JSON
pin=$("$m" provider enable --config "$cfg" --project "$p" --file "$grant")
"$m" infer --config "$cfg" --project "$p" --grant "$grant" \
  --prompt "$demo/prompt" --max-output-tokens 32 --artifact hosted.txt --task "$task"
```

Use the new run ID, `hosted.txt` and the same `cmp-v1` check. Disable the
new pin when finished. The adapter sends one non-streaming
[Chat Completions request](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create)
to `/v1/chat/completions` with `max_completion_tokens`. It rejects model
substitutions, multiple choices and names ending in `latest`. The operator
must confirm that the selected model ID is immutable on their server.

## Limits and evidence

- The grant is strict JSON up to 16 KiB. Use an origin without user info,
  path, query or fragment. Menger hashes the validated settings. Reordering
  keys or changing whitespace preserves the pin. Changing settings requires
  a new approval. Disable obsolete pins separately.
- Approval is project-specific. Each approved pin has its own cumulative
  `max_calls`. The optional `budget_micros` is in millionths of a US dollar.
  Under a cap a missing `max_call_micros` blocks dispatch. Explicit zero
  means free. Supply a conservative upper bound for the whole call including
  input and output. This controls reservations using operator pricing.
  It cannot enforce a provider invoice. Use separate provider-side limits.
- A transaction starts the attempt and reserves one slot and the configured
  amount before network access. No automatic refunds occur, including on
  missing models, failures or interruption. Re-enabling the same pin preserves
  its usage. A new approved pin has a separate allowance. Reservations stay
  separate from [actual and estimated charges](local-execution.md#accounting-and-export).
- Menger rechecks the grant before each HTTP request. A failed lookup
  blocks that request. `provider disable` exits with an error if the pin
  has no active grant in the selected project. Revocation blocks future
  dispatch and cannot retract a request already sent.
- Both adapters use a fresh HTTP/1.1 connection per request to prevent
  automatic retries. HTTP/2-only endpoints are unsupported. The adapters
  bypass environment proxies, refuse redirects and never select an alternate
  provider. The shared network timeout covers discovery and generation,
  up to 300000 ms.
- The prompt is a nonempty UTF-8 regular file up to 64 KiB. The v1 request
  supports only `--format text`, one user message and 1–65536 output tokens
  within the approved maximum. Each response is limited to 2 MiB.
  Use a new workspace-relative artifact path with an existing parent.
  Menger creates it exclusively with mode 0600. A failed write can leave
  a partial file. Inspect it before retrying with a fresh path.
- Stdout uses `schema_version: 1`. Admitted results include task, run and
  step IDs, status, duration, selected identity, grant pin, capabilities,
  usage and any failure code. `inspect` includes the approved identity
  on the execution start. Prompt, response body, endpoint and key stay
  out of the ledger and diagnostics. Artifacts can contain sensitive text.
  Project purge deletes local grants and reservations. It leaves files alone.
- Usage arrays use input, cached input, output and reasoning order.
  `null` means unknown. Zero is measured. Compare each `seen` count with
  `samples`. Missing input or output sets `incomplete` and prevents
  token-based pricing. Menger retains valid token counts for rejected and
  truncated completions, including content filters, without writing the
  text to an artifact. A completed inference still requires independent
  verification.
- Check `failure` for `inference_denied`, `inference_budget`,
  `inference_credential`, `inference_unsupported`, `inference_model_missing`,
  `inference_model_mismatch`, `inference_unavailable`, `inference_rate_limited`,
  `inference_timeout`, `inference_cancelled`, `inference_rejected`,
  `inference_invalid`, `inference_invalid_response`, `inference_truncated`,
  `inference_storage` or `inference_artifact`. A grant lookup that fails
  because of a database error returns `inference_storage`. Pre-admission
  refusals can return just the version and failure. Invalid CLI inputs
  and file errors use the usual fixed
  diagnostics. If status is `uncertain`, inspect local history and any
  artifact before deciding whether to submit another request.
