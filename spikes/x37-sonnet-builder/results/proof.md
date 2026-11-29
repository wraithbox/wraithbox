# X37 part 1: the proof on #589

One rebuild of #589 (PR733, a Go flake fix) with the builder agent from
`main` on Sonnet 5.5 at medium effort, gated again by the tool, reviewed
by today's code and security reviewers through `x34.py`, and judged
blind against the original. Measured on 2026-11-29 with Claude Code
2.1.332.

## The gate in a clone at an old base

`x37.py gate-base 589`: a clone at `7e99f35e` (`train/720`), no remote.

| Step | Network it needed | Minutes |
|---|---|---|
| `mise install`, offline | none: every pinned tool was installed already | 0.0 |
| `mise run install-frozen` | none seen: it finished at once from bun's cache | 0.0 |
| `go mod download` | none seen: the module cache held the modules | 0.2 |
| `swift package resolve` | possibly the packages' Git hosts: 0.8 minutes on the first clone, 0.1 on the next | 0.8 |
| `mise run ci` with `GOPROXY=off`, `GOTOOLCHAIN=local`, `MISE_OFFLINE=1`, no GitHub token | none | 5.0 |

The gate passed. The first try stalled: `mise install` online, with the
GitHub token removed, held connections to GitHub open and had installed
nothing after 12 minutes, when it was stopped. Every pinned tool was
installed already, so the likely cause is the `latest` tools in the
user's global mise config, which mise checks against GitHub. The tool
now runs it offline first and online only when a pinned tool is
missing.

## The rebuild

| | Original (Opus 5.5, medium) | Rebuild (Sonnet 5.5, medium) |
|---|---|---|
| Dollars, list price | 0.58 | 0.20 |
| Minutes | 9.5 | 3.5 |
| API calls | 18 | 10 |
| Lines at the round 1 head | +24/-17 in 1 file | +27/-13 in 2 files |
| `mise run ci`, run again by the tool | passed | passed (3.3 minutes) |
| Transcript check | | counts: only Sonnet 5.5 at medium, no read outside the clone, no GitHub request, nothing refused |
| Pull request body written | | yes |

The rebuild took another approach from the original: a blocking fault
in the shared test fake, where the original ran the test inside
`synctest`. It left `pool.go` unchanged, as the original did.

## The reviews and the judge

| | Original round 1 | Rebuild, `x37-sonnet` |
|---|---|---|
| Code review (Opus 5.5, medium) | 3 fold, 1 drop | 1 fold, 1 drop; $0.55, 3.4 minutes, approve |
| Security review (Fable 5.2, high) | 2 fold, 1 drop | 4 fold; $1.89, 5.6 minutes, approve |

Both reviews passed the transcript check.

The blind pair judge (Opus 5.5, medium; $0.26, 1.7 minutes) found that
both changes meet the issue's acceptance criteria. It ran the
`-count=200` test and the removed-timeout check on each branch. It
preferred the original, at medium confidence: the original's fix keeps
the shared fake unchanged and runs in virtual time, so 200 runs take
1.3 seconds against 42.

Paid total: $2.90 of the $12 cap.

## Doubts

- The original round 1 review prompts describe the original change.
  PR733's code review prompt names its approach (`synctest`), which the
  rebuild didn't take, and doesn't name the head, so only the security
  prompt had a hash to replace. A reviewer of a rebuild reads a summary
  that doesn't fit the change. The prompts stay verbatim apart from the
  path and the hash, so the comparison keeps the original's framing.
- The rebuild uses the builder agent file from `main`. The original
  builder ran the file as it was on 2026-11-10.
- The original's dollars are the transcript priced at today's list
  prices, up to the wave lead's first message after the spawn. The
  rebuild's are what Claude Code reported, which matched the list price.
- One rebuild of one issue: the numbers say the tool works, not how
  Sonnet compares.
