---
title: Getting started
description: Set up a development environment for a fork of Wraith Box.
---

Development of Wraith Box stopped on 2026-12-08 (see [About](/about/)).
This page is how a fork gets set up to build and check the code. The
tools are pinned to their versions of December 2026, and `mise install`
may fail later as those releases age.

## Prerequisites

- For the full gate: an Apple Silicon Mac with Xcode installed. Swift,
  `swift-format`, and `xcodebuild` come from Xcode. The Go code also
  builds and tests on Linux and Windows (`mise run go:test` etc.).
- [mise](https://mise.jdx.dev/), which installs every other pinned tool:
  Go, linters, bun (docs site).

```bash
mise trust
mise install
mise run install   # docs site dependencies (and cspell)
```

## The gate

```bash
mise run ci        # lint + typecheck + test + build, offline
mise run vuln      # dependency vulnerability scan, needs network
```

Tasks are namespaced by language: `go:test`, `swift:lint`, `doc:build`.
`mise tasks` lists them all.

## The docs site

```bash
mise run doc:dev     # dev server at http://localhost:4321/
mise run doc:build   # static build into packages/wraithbox-doc/dist
mise run doc:check   # Astro type/content check
```

Pages are in `packages/wraithbox-doc/src/content/docs/`. Until the
repository was archived, a push to `main` deployed the site to GitHub
Pages at [wraithbox.nl](https://wraithbox.nl), through
`.github/workflows/deploy.yml`.

## Where to read on

- Read the [design overview](/design/), then the specifications in
  `docs/spec/`, starting with `S03-requirements.md`, and the
  requirements in `docs/requirements/`.
- [Writing pages](/guides/writing-pages/) for adding documentation.
