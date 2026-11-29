# X34-review-replay spike

Throwaway code for X34-review-replay (#823): replay a finished campaign's
first-round reviews at their fixed heads, judge each review against
R11-review-overlap's reference list, and print a scorecard.

Run everything from a checkout of the repository with `python3 -I`.
`gh` must work for the tool itself, because it reads each pull request's
first body and its issue's comments. A replayed reviewer has no `gh` and
no GitHub.

| Command | What it does | Cost |
|---|---|---|
| `x34.py replay <pr> <code\|security> <setup> [--label L]` | one review at the round 1 head | one session |
| `x34.py judge <run> [--model M] [--effort E]` | one judging of a run | one session |
| `x34.py judge-all [--label L] [--model M]` | judge every run without that judging | sessions |
| `x34.py batch <list> [--jobs 4] [--max-usd N]` | replay and judge a list, at most 4 at a time | sessions |
| `x34.py score [--label L] [--judge J] [--compare A B] [--originals]` | the scorecard | free |
| `x34.py judges <judging-A> <judging-B>` | how often two judges agree, finding by finding | free |
| `x34.py key <pr> <head>` | a head's answer key | free |
| `x34.py prepare <pr> <code\|security>` | a clone and prompt, no session | free |
| `x34.py check <run> [--write]` | the transcript checks again; `--write` puts the new verdict in `run.json` and keeps the old one as `check_before` | free |
| `seeds.py build [n ...]` | R11's seeded trees and their checklist, to `seeds.json` | free |
| `mksetup.py <name> <rev> <out> code=<agent>[:model:effort] ...` | a setup file from agent files | free |

## Environment

- `X34_HOME`: where clones, prompts, judgings and run output go. The
  default is the user's cache directory, `wraithbox-x34`. The tool
  refuses one inside a git checkout.
- `X34_ORIG`: the campaign's transcripts, where the original prompts
  come from. The default is Claude Code's project directory for the
  main checkout.
- `X34_DATA`: the data branch, `origin/data/818-review-findings`.

## Lists

`lists/full.txt` replays the whole set once, and `lists/half.txt` half
of it a second time. A line is `<pr> <code|security> <setup> <label>`.

## What a replay does

1. Makes a clone under `$X34_HOME/clones/<run>/repo` that ends at the
   head: `git init`, a fetch of the head from the checkout, the base
   branch and the pull request's branch as local refs, both under
   `refs/heads` and `refs/remotes/origin`, no remote, HEAD detached at
   the head. It checks that no commit in the clone is past the head.
2. Writes `.replay/pr.md` (the first title and body) and
   `.replay/issue-<n>.md` (the issue's body and trusted comments up to
   the head's time) in the clone, excluded from git.
3. Takes the wave lead's round 1 prompt for that review from the
   campaign's transcripts, with the old worktree path replaced by the
   clone's, plus one sentence naming the `.replay` files.
4. Starts `claude -p` as `scripts/campaign.mjs` does (`--output-format
   json`, `--max-budget-usd`, `--permission-mode auto`, `--session-id`,
   `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS=0`), with the reviewer as the
   session's agent (`--agents setups/<setup>.json --agent ...`,
   `--model`, `--effort`), `settings/replay.json` denying `gh`, `curl`,
   `wget`, `git clone`, `git remote` and fetches from GitHub and the
   docs site, and no GitHub token in the environment.
5. Checks the transcripts of the session and its subagents: a read,
   search or path outside the clone in the home directory or in
   `$X34_HOME`, any `gh`, GitHub or docs site request, and any model or
   effort other than the setup's make the run void.
6. Parses the findings from the final text and writes `run.json`.

The judge gets the findings shuffled and labeled R1, R2 and so on, with
no setup name, the answer key with each original finding's full text,
and a clone at the same head. It returns a verdict per finding as
structured output. Valid new findings go to that judge's pool for the
head, and later runs at the head are judged against it too.

In step 5, a `cd` inside a command moves where the check resolves the
relative paths after it. A heredoc's body is text written to a file,
such as Go source with `github.com/...` import paths, so it only warns.
A shell command reaches the web when it names a URL (`https://`,
`git@`, `ssh://`), runs `gh`, `curl` or `wget`, or clones, pulls,
pushes or fetches from a URL.

## Results

- `results/pr734.json`: the PR734 proof. Per run: cost, minutes,
  findings and their ratings, void or not, the models and efforts seen,
  and each judging's verdicts and recall. No review text.
- `seeds.json`: R11's twelve seeded trees, each one's local ref and
  commit, and its checklist (`seeds.py build`). The trees aren't pushed.
