# X37-sonnet-builder spike

Throwaway code for X37-sonnet-builder (#826, part of #816): rebuild
closed issues with the builder agent on Sonnet 5.5 at medium effort,
gate each rebuild, review it with today's reviewers through
`spikes/x34-review-replay/x34.py`, and judge it blind against the
original change.

Run everything from a checkout of the repository with `python3 -I`.
`gh` must work for the tool itself. The builder, the reviewers and the
judge have no `gh`, no GitHub token and no GitHub.

| Command | What it does | Cost |
|---|---|---|
| `x37.py mksetup <name> <rev> <model> <effort>` | `setups/<name>.json` from `.claude/agents/builder.md` at `<rev>`, with only the model and effort changed | free |
| `x37.py prepare <issue> [--warm]` | a clone, the issue file and the prompt, no session | free |
| `x37.py gate-base <issue>` | `mise run ci` at the original base, offline, in such a clone | free |
| `x37.py rebuild <issue> [--setup sonnet] [--label L] [--max-usd N]` | one rebuild: clone, warm, gate at the base, the session, the checks, the gate again on the commit | one session |
| `x37.py check <run> [--write]` | the transcript checks again | free |
| `x37.py gate <run>` | the gate again on the rebuilt commit, in a fresh clone | free |
| `x37.py review <run> <code\|security> [--label x37-...] [--max-usd N]` | one review of the rebuilt commit through `x34.py replay` | one session |
| `x37.py judge-pair <run> [--max-usd N] [--prepare-only]` | the blind pair judge of the original and the rebuilt change | one session |
| `x37.py originals [issue ...]` | what the original builds cost, to `results/originals.json` | free |
| `x37.py original-reviews` | the dollars of each original pull request's round 1 reviews, from the data branch's `transcripts.json`, to `results/original-reviews.json` | free |
| `x37.py bodies` | each original pull request's body edit history, and whether the pair judge got the first body, to `results/bodies.json` | free, uses `gh` |
| `x37.py table` | the paired table, to `results/paired.md`, and every headless session with its cost, void ones included, to `results/sessions.json` | free |

`issues.json` holds the four issues, their original round 1 heads, a
spend cap each and why each was picked.

## Environment

- `X37_HOME`: clones, prompts, runs and pairs. The default is the
  user's cache directory, `wraithbox-x37`. The tool refuses one inside
  a git checkout.
- `X34_HOME`: the tool sets it to `$X37_HOME/x34` before it loads or
  starts `x34.py`, so the rebuild reviews never mix with the replay
  batches in the shared cache.
- `X34_ORIG`: the campaign transcripts, as for `x34.py`.

## What a rebuild does

1. Finds the wave lead's spawn prompt for the issue's builder in the
   campaign transcripts: the first `builder` subagent whose description
   names the issue.
2. Makes a clone under `$X37_HOME/clones/<run>/repo` that ends at the
   original pull request's base: no remote, the base branch as
   `refs/heads/<base>` and `refs/remotes/origin/<base>`, `origin/main`
   at the newest main commit before the spawn that the base already
   holds, HEAD detached at the base. It checks that no commit is past
   the base and that the base is older than the spawn.
3. Writes `.rebuild/issue-<n>.md`, the issue's body and trusted
   comments up to the spawn, as `x34.py` does for a review.
4. Warms the clone with the network, before any session: `mise install`,
   `mise run install-frozen`, `go mod download` for each Go module, and
   `swift package resolve`.
5. Runs `mise run ci` at the base, offline, and stops before the
   session if it fails.
6. Starts the builder as `scripts/campaign.mjs` starts a wave:
   `claude -p --output-format json --max-budget-usd <cap>
   --permission-mode auto --session-id <id>`, with
   `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS=0`, the agent from
   `setups/<setup>.json` through `--agents` and `--agent`, its model and
   effort, and `settings/rebuild.json`, a copy of x34's
   `settings/replay.json`. That denies `gh`, `curl`, `wget`,
   `git clone`, `git remote`, fetches over HTTPS or SSH, and fetches from
   GitHub and the docs site. The environment has no GitHub token, an
   empty `GH_CONFIG_DIR`, `GOPROXY=off`, `GOTOOLCHAIN=local` and
   `MISE_OFFLINE=1`.
7. Checks the transcripts with `x34.check_run`: a read outside the
   clone and the tool caches, a `gh` call, a GitHub request, or a model
   or effort other than the setup's makes the run void.
8. Fetches the final commit into a fresh clone, warms it, and runs
   `mise run ci` there offline, so the gate sees what was committed and
   nothing else.
9. Writes `$X37_HOME/runs/<run>/run.json`: the dollars, the minutes, the
   turns, the API calls and tokens, the lines changed, the gate, the
   check and the hand-back.

## The prompt

The wave lead's spawn prompt, with two changes, both recorded in
`run.json` (`prepare.prompt_changes`):

- the original worktree path, where the prompt names it, becomes the
  clone's;
- one paragraph at the end, "Changes for this run", says: no remote, no
  `gh`, no GitHub and no Go module proxy, and `origin/<base>` is a local
  ref, so skip the fetch; the issue is in `.rebuild/issue-<n>.md`; no
  claim, no comment, no new issue, no push and no pull request; stop at
  a local commit that passed `mise run ci`; write the pull request title
  and body to `.rebuild/pr-body.md`; hand back the hash, the gate's
  result and the choices.

## The review

`x37.py review` starts `x34.py replay <pr> <code|security> today` with
`--head <rebuilt>`, `--src <rebuild clone>`, `--base <original base>`,
`--body <pr.md>`, `--until <spawn time>` and `--orig-head <original
round 1 head>`. x34 fetches the rebuilt commit from the rebuild clone
into a fresh review clone, never from a remote and never pushed, uses
the body file as the pull request body, and gives the reviewer the
original round 1 review prompt with the original head's hash replaced
by the rebuilt one's. The label must start with `x37-`.

Changes to `x34.py` for this, none of which changes a run without the
new flags:

- `replay` takes `--src`, `--base`, `--body`, `--until` and
  `--orig-head`, all of them or none.
- `make_clone` takes `src`, the repository to fetch the head from, and
  reads the head's time in the new clone.
- `prepare` with a rebuild needs no replay set entry, takes the head
  from the rebuild clone, copies the body file to `.replay/pr.md`, cuts
  the issue at `--until`, and records the rebuild in the run.
- `replay_prompt` replaces the original head's hash, in full or cut to 7
  or more characters, with the rebuilt head's, cut the same way.
- `judge` passes a run's rebuild on when it makes the clone again.

## The pair judge

`x37.py judge-pair` makes a clone at the base with two commits on top,
`pair-a` and `pair-b`. Each has the tree of one change, a fixed author,
date and message, and the order is random, seeded by the run's name.
The original commits are pruned from the clone. `.judge/` holds the
issue, the two diffs and the two pull request bodies with every line
that names a model or holds an attribution dropped. The judge is
x34's judge model and effort (`setups/judge.json`), with a structured
output: which is better, how sure, why, each acceptance criterion met
or not for each change, and each change's defects. `mapping.json` holds
which side is which, and is never in the judge's clone.

## Costs of the originals

`x37.py originals` prices the original builder's transcript at list
price, up to the wave lead's first message after the spawn, with its
own subagents, and counts its minutes and API calls. The lines changed
are those at the original round 1 head. The round 1 findings by rating
come from `review-findings/findings.json` on the data branch.
