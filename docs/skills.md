# Local skills

A skill packages instructions, exact skill dependencies and required
capabilities. Each project has its own registry. Registration grants no
permissions. The registry works offline and never invokes an agent or tool.

Revision 13 adds an empty registry. For an existing installation, stop
writers, back up the closed database and run `menger init --config FILE`.
To roll back, restore that backup with the previous binary.

## Register and inspect

Build the binary and initialize the disposable home in the [README](../README.md).
Continue in the same shell. The example uses a temporary workspace and never
writes to the agent directories in your real home.

```sh
export HOME="$demo"
m="$demo/menger"
cfg="$demo/config.yaml"
work="$demo/skill-work"
mkdir "$work"
p=$("$m" project register --config "$cfg" --root "$work" --name skills)
cat > "$demo/skills.json" <<'JSON'
[
  {
    "schema_version": 1,
    "component": {"schema_version": 1, "id": "review-patch", "version": "2.0.0"},
    "description": "Review a supplied patch and report regressions.",
    "instructions": "List affected paths, evidence and a test for each finding.",
    "dependencies": [{"schema_version": 1, "id": "read-patch", "version": "1.0.0"}],
    "required_capabilities": []
  },
  {
    "schema_version": 1,
    "component": {"schema_version": 1, "id": "read-patch", "version": "1.0.0"},
    "description": "Identify the intended change.",
    "instructions": "Read the supplied patch and summarize the expected behavior.",
    "dependencies": [],
    "required_capabilities": []
  }
]
JSON
"$m" skill register --config "$cfg" --project "$p" --file "$demo/skills.json"
"$m" skill list --config "$cfg" --project "$p"
"$m" skill resolve --config "$cfg" --project "$p" --id review-patch --version 2.0.0
```

- Supply one [v1 record](../schemas/skill.json) or an array of up to 64
  records, at most 64 KiB total. Names use lowercase letters, digits and
  single interior hyphens, up to 64 characters. Use an exact
  [component version](../schemas/component.json), up to 128 characters.
  Provide a single-line description, Markdown instructions and both arrays.
- Listing prints only pins, ordered by ID then version text. Resolution
  prints full records in dependency order, shared prerequisites once and
  the requested skill last. The graph can contain at most 64 distinct pins.
- Import order is immaterial. Identical records are safe to register again.
  Changed content needs a new version. A conflict, missing dependency or
  cycle rolls back the entire import. The first missing pin appears as
  `missing_dependency` on stdout with a fixed error code on stderr.
- Review instructions before importing or sharing them. The private
  database stores their full text. Resolution, previews and generated files
  also contain that text. Keep credentials and sensitive material out.

## Preview and install

By default, generation returns a JSON map of relative filenames to exact
contents. Inspect both previews before writing. Each includes the pinned
instructions of all dependencies.

```sh
"$m" skill generate --config "$cfg" --project "$p" --id review-patch --version 2.0.0 --target codex
"$m" skill generate --config "$cfg" --project "$p" --id review-patch --version 2.0.0 --target claude-code
```

Pass an existing skills directory to `--dest`. Menger creates a private
subdirectory named for the skill. Repeating an identical install leaves
files unchanged. A different or incomplete installation reports
`skill_destination_conflict`. Review the existing files and move the old
directory aside before installing a replacement. Menger never merges
directories or overwrites conflicting files. Use a trusted local filesystem
supporting hard links and a destination that is not a symlink.

```sh
mkdir -p "$work/.agents/skills" "$work/.claude/skills"
"$m" skill generate --config "$cfg" --project "$p" --id review-patch --version 2.0.0 \
  --target codex --dest "$work/.agents/skills"
"$m" skill generate --config "$cfg" --project "$p" --id review-patch --version 2.0.0 \
  --target claude-code --dest "$work/.claude/skills"
```

- [Codex](https://learn.chatgpt.com/docs/build-skills) reads
  `.agents/skills/review-patch/SKILL.md`. The accompanying
  `agents/openai.yaml` in that skill directory disables implicit invocation.
  Invoke the skill with `$review-patch`.
- [Claude Code](https://code.claude.com/docs/en/skills) reads
  `.claude/skills/review-patch/SKILL.md`. Its frontmatter disables model
  invocation and grants no tools. Invoke the skill with `/review-patch`.

For a personal installation, use the corresponding skills directory beneath
your home instead of the workspace. Restart the client if needed to refresh
discovery. Claude Code expands certain syntax before it reads instructions.
Menger rejects dynamic shell snippets and argument or Claude variable
placeholders for that target with `skill_unsupported_feature`.

## Required tools

For a tool-backed skill, declare a requirement such as
`"required_capabilities": ["mcp:greeting"]`. Configure the [local MCP
server](mcp.md) under the name `menger` in the target agent. When generating,
add `--dir PLUGINS --operations FILE` with that server's plugin directory
and operations policy for the selected project.

The generator uses the same offline catalog as MCP discovery. Every
required operation, including inherited requirements, must be available
with all pins and grants in place. Otherwise generation fails with
`skill_tool_unavailable` before writing. Other capability types produce
`skill_unsupported_feature`. The generated instructions refer to the
operation by name for Codex and by its [qualified tool
name](https://code.claude.com/docs/en/mcp) for Claude Code. Generation
cannot confirm that an agent is connected. The server rechecks grants
at invocation.

## Remove

Registry removal and agent installation are independent. Remove dependents
first. A referenced version reports `skill_in_use`. Other projects and
versions are unaffected. Confirmed project purge removes its registry.

```sh
"$m" skill remove --config "$cfg" --project "$p" --id review-patch --version 2.0.0
"$m" skill remove --config "$cfg" --project "$p" --id read-patch --version 1.0.0
"$m" skill list --config "$cfg" --project "$p"
```

To uninstall from Codex, move the generated `review-patch` directory out
of `.agents/skills`. For Claude Code, move it out of `.claude/skills`.
Check for local edits and unrelated files before discarding either copy.
Removing a skill leaves MCP grants unchanged.
