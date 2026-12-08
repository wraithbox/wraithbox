---
title: Contributing
description: Building the docs site. Wraith Box is archived and doesn't take contributions.
---

Development of Wraith Box stopped on 2026-12-08, and the repository is
archived, so it takes no contributions. The [About page](/about/) says
why. A fork can build the site as described here.

This site is built with [Astro Starlight](https://starlight.astro.build/) and
published to GitHub Pages at [wraithbox.nl](https://wraithbox.nl).

## The site

Tools are pinned in `.mise.toml`. Run `mise install` once, then:

- `mise run doc:install`: install the site dependencies (bun).
- `mise run doc:dev`: start the live-reloading dev server.
- `mise run doc:build`: build the static site into `packages/wraithbox-doc/dist`.
- `mise run doc:check`: run the Astro type/content check.
- `mise run prose:lint` and `mise run prose:spell`: check the writing
  with Vale and cspell.

Pages are in `packages/wraithbox-doc/src/content/docs/`, and static assets in `packages/wraithbox-doc/public/`.

## Conventions

Commit messages follow [Conventional Commits](https://conventionalcommits.org/).
Use the language or component as the scope when relevant (`docs(doc): ...`).
The full CI gate runs with `mise run ci`, and `mise run doc:check` plus
`mise run doc:build` cover the docs site. Design changes start in the
specifications under `docs/spec/`. See `AGENTS.md` at the repo root for the
guidelines.
