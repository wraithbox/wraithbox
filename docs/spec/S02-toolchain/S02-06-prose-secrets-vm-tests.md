# S02-06 - Prose, Secrets and VM Tests

**Purpose:** How prose is checked, how secrets are kept out of the tree,
and where the tests that run guest VMs run.

## Design

### Prose

Prose is checked like code. Both checks are part of `lint` and run in
the CI docs job.

- `prose:lint` runs Vale over every Markdown and MDX file: specs,
  README, AGENTS.md, and the docs site. Errors fail, and warnings
  advise. CI and `ci` run all of it.
- `prose:lint-changed` runs Vale for local work. It lints the Markdown
  and MDX files changed against `origin/main` and prints only the
  alerts on changed lines, so an agent isn't led to reword text it
  didn't write. It fails on an error anywhere in a changed file. CI
  and `ci` don't run it.
- `prose:spell` runs cspell (American English) over every tracked
  file that isn't source code: Markdown, MDX, YAML, JSON, TOML and
  similar. It depends on the frozen install of the docs package, which
  holds cspell, so a fresh worktree needs no other setup.
- `prose:spell-code` runs cspell over source code (`*.go`, `*.swift`,
  `*.proto` and the other code files named in `.mise.toml`). It only
  warns, and nothing runs it by default: not `prose:spell`, `lint`,
  `ci` or the CI workflow. The spell check of all of it was an
  experiment. Over a week it reported 178 distinct misses in `.go` files,
  mostly package names, test fixtures and escaped bytes, and the one
  real typo it caught was in `renovate.json` (I760). Words that only
  code needed stay in `cspell-words.txt`.

`cspell.json` skips the generated `github-refs.json` of the docs site,
which holds issue titles that no pull request reviews as prose.

Vale is pinned in `.mise.toml`. Its style packages are vendored under
`.vale/styles/`, with the pinned release and checksum recorded in
`.vale.ini`. So `ci` stays offline.

cspell is an exact-pinned devDependency of the docs package. mise's
`npm:` backend does not record a checksum, and `bun.lock` pins the
whole tree.

### Secrets

Secrets use `op://` references, resolved by
[`fnox`](https://fnox.jdx.dev/). An `[env]` block loads an optional
gitignored `.env`. Plaintext tokens are never written to disk.

### Tests that run guest VMs

Tests that need to run guest VMs can't run on hosted runners, and are
not part of `ci`. They are the conformance suite and the benchmarks
(S11-verification-and-spikes).

- Until v1 is close, they run on the maintainer's Mac.
- Issues that need a running macOS guest carry the `needs-vm` label. A
  wave builds one of them at a time.
- Whether to add a self-hosted Apple Silicon runner is revisited near
  v1.

## Decisions

### Vale doesn't lint source code comments

- **Why:** a trial run over the Go, Swift, and config comments found
  little besides section rulers, command-line flags, and terse comment
  style.

### One `needs-vm` issue per wave

- **Decided:** I50.

**Status:** Active
