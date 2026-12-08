# Contributing

**Development of Wraith Box stopped on 2026-12-08, and the repository
is archived.** It doesn't accept issues or pull requests. The
[About page](https://wraithbox.nl/about/) says why. To continue the
work, fork the repository: the code is under the [Apache License,
version 2.0](LICENSE). The maintainer is open to proposals to transfer
the domain name and the GitHub organization.

The rest of this file is the old contribution process, kept as part
of the record. It still describes how to build and check a fork.

## Getting set up

The full gate needs an Apple Silicon Mac with Xcode installed (Swift
comes from Xcode). The Go code also builds and tests on Linux and
Windows: there, run the `go:*` tasks. [`mise`](https://mise.jdx.dev/)
installs every other pinned toolchain and runs every repo task.

```bash
mise trust        # allow this repo's .mise.toml
mise install      # install the exact pinned toolchains
mise run install  # install the docs site dependencies (and cspell)
```

## Before you open a pull request

```bash
mise run ci       # lint + typecheck + test + build, every language, Go for every OS
mise run audit    # zizmor supply-chain audit (needs `gh auth login`)
mise run vuln     # scan every lockfile for known vulnerabilities
```

`ci` is deliberately offline; `audit` and `vuln` both need network, which
is why they are separate. CI ran `ci` and `audit` on every pull
request, and `vuln` once a day.

`ci` includes the prose checks: Vale over Markdown (`mise run
prose:lint`) and cspell over every file (`mise run prose:spell`).
Add names and jargon to `cspell-words.txt`. The **Prose** guideline in
[AGENTS.md](AGENTS.md) explains the rest.

Design changes start in `docs/spec/`. Read
`docs/requirements/SEC00-index.md` first: the security requirements there
are not traded away for convenience.

Commit messages follow [Conventional Commits](https://conventionalcommits.org/),
with the language or component as the scope where it helps:
`feat(go): ...`, `fix(swift): ...`, `docs(spec): ...`. Open the pull
request against `main`.

## Reporting a security problem

Do not open a public issue for a vulnerability. See
[SECURITY.md](SECURITY.md).

## Issues

Use the issue forms for bugs, feature requests, and spikes (the `X*`
open questions in `docs/spikes/X00-index.md`). Labels
and triage are described in
[docs/agents/issue-tracker.md](docs/agents/issue-tracker.md).

## Working with agents

[AGENTS.md](AGENTS.md) is the canonical instruction file for coding
agents (`CLAUDE.md` is a symlink to it). Keep it current when you change
the toolchain or the task list.
