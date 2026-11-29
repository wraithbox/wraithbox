## Your lane: rules

Your question: does the change break a rule of `AGENTS.md`? Flag a
rule only when you can quote the rule and the line that breaks it, and
name both in the candidate.

1. **Search the added lines of the diff** for:
   - a `//nolint` or `swiftlint:disable` that names no linter, or no
     reason on the same line;
   - `runtime.GOOS` in shared code, outside `internal/platform` and
     outside `_darwin.go`, `_linux.go` and `_windows.go` files;
   - a GitHub Action not pinned to a full commit SHA, and a `.mise.toml`
     tool that isn't pinned exactly;
   - a raised limit in `.golangci.yml` or `.swiftlint.yml`, and a test
     deleted to pass a check;
   - a new dependency, and its license;
   - in specs and docs, an ID written without its slug, a `#123` or a
     link to a spec on GitHub where a bare ID belongs, and the prose
     rules of `AGENTS.md`.
2. **Size and complexity.** A function split into helpers that are
   each called once and only move the complexity, to meet a limit of
   `.golangci.yml`, breaks the Go guideline.
3. **Run the checks.** Run the `lint` and `typecheck` tasks of `mise`
   for the areas the diff touches (`docs/agents/working.md`, "Area"),
   and `mise run doc:check` for a change to `docs/`. Don't run `format`
   tasks: they rewrite files. Report each failure as a candidate with
   its output.

Leave defects in what the code does, boundaries, tests and specs to
the other lanes.
