# Menger

Menger aims to help people measure AI-assisted workflows, verify outcomes and compare changes across projects, languages, models and agents. The core is designed to work locally without a hosted service or AI account.

## Development status

This repository currently contains contribution guidelines only. The Go module and CLI are planned in [issue #2](https://github.com/stubbies/menger/issues/2). Build and test commands will become available with that work.

Use Go 1.27 for development. Check the installed toolchain with `go version`.

## Contributing

1. Choose a reviewed issue in the current milestone and check its dependencies.
2. Create a branch from current `main` using the issue number, such as `chore/1-repository-conventions`.
3. Keep the change focused on the acceptance criteria. Include tests for behavioral changes.
4. Link the issue in the pull request and report what you verified and what remains unchecked.

Agents must obtain explicit authorization before committing, pushing, merging or publishing external updates. See [AGENTS.md](AGENTS.md) for engineering, privacy and testing conventions.
