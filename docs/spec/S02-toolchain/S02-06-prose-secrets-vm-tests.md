# S02-06 - Prose, Secrets and VM Tests

**Purpose:** How prose is checked, how secrets are kept out of the tree,
and where the tests that run guest VMs run.

## Design

### Prose

Prose is checked like code. Both checks are part of `lint` and run in
the CI docs job.

- `prose:lint` runs Vale over every Markdown and MDX file: specs,
  README, AGENTS.md, and the docs site.
- `prose:spell` runs cspell (American English) over every tracked
  file, source code included.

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
