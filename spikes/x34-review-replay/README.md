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
| `x34.py replay ... --head SHA --src DIR --base SHA --body FILE --until ISO --orig-head SHA` | one review of a head rebuilt in another clone, for X37-sonnet-builder (`spikes/x37-sonnet-builder`) | one session |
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

## While a batch runs

`batch` and `judge-all` load `x34.py` once, when they start, so an edit
to it changes nothing in a running batch, and the line numbers in its
tracebacks no longer match the file. Each job reads its files from disk
when it starts: `setups/*.json` (the judge too), `settings/replay.json`,
`replayset.json`, and the cached prompts and metadata in `$X34_HOME`.
Don't edit those while a batch runs, or the jobs after the edit run a
different setup from the jobs before it.

## Lists

`lists/full.txt` replays the whole set once, and `lists/half.txt` half
of it a second time. `lists/spec.txt` replays R11's spec-drift cases
(PR619, PR620 and PR626) for X36. PR620 has no security review. A line is `<pr> <code|security> <setup> <label>`.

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

In step 1, a pull request in `replayset.json` with `refs` also gets
those branches, such as the spike branch a spike's result names. The
clone refuses one with a commit newer than the head.

In step 5, a read under Claude Code's project directory for the run's
own clone is fine: the session reads back its own oversized tool output
there (`<session>/tool-results/`). Any other project directory is void.
A `cd` inside a command moves where the check resolves the
relative paths after it. A heredoc's body is text written to a file,
such as Go source with `github.com/...` import paths, so it only warns.
A shell command reaches the web when it names a URL (`https://`,
`git@`, `ssh://`), runs `gh`, `curl` or `wget`, or clones, pulls,
pushes or fetches from a URL.

## Labels on the scorecard

A (pull request, review, label) counts once. When a check fix clears a
void run whose retry is valid too, the first valid run by start time
keeps the label, and the other is scored as `<label>-extra`: one more
replicate for the noise measurement, never a second count in recall.
`judge-all --label L` and `judges --label L` take both. A run without a
valid judging shows `(not judged)` and counts no finds.

## Results

- `results/pr734.json`: the PR734 proof. Per run: cost, minutes,
  findings and their ratings, void or not, the models and efforts seen,
  and each judging's verdicts and recall. No review text.
- `results/scorecard-opus.md` and `results/scorecard-sonnet.md`: the
  output of `score` (with `--originals` for Opus) over all 34 valid
  runs, one per judge. The misses and extra finds name each finding by
  its first line and link its location at the head.
- `results/analysis-opus.md` and `results/analysis-sonnet.md`: the
  output of `analysis.py [<judge>]`. Replay against replay on PR734,
  PR740, PR799, PR804 and PR812 per reviewer and for both together,
  with the today-1 against today-2 totals, the cutoff on a difference
  from the pooled disagreement rate of those runs (with its 95% range
  and the size seen 80% of the time), replay against the originals, the
  today-1 scorecard, the cost per setup, and the judges split into
  matching and validity.
- `results/today-1-lists.md`: the output of `lists.py <this directory>`.
  The today-1 reference entries that neither reviewer found, the new
  valid findings, and the rating differences by direction.
- `results/judges.md`: the output of `judges claude-opus-5-5-medium
  claude-sonnet-5-5-medium`, finding by finding.
- `results/shift.md`: the output of `shift.py`. The security reviewer's
  today-1 and today-2 runs on the five pull requests that ran twice,
  under both judges, with the pool size each judging saw, the verdict
  mix, and for each entry only one run found, the other run's findings
  in the same file.

`analysis.py` reads the runs and judgings in `X34_HOME` and starts no
session. Key ids are compared without their rating suffix
(`load_judging`): a judge may write `PR804 code r1 F1` for the entry
`PR804 code r1 F1 (must-fix)`. Before that fix, the scorer counted 3
such matches by the Opus judge as misses.
- `seeds.json`: R11's twelve seeded trees, each one's local ref and
  commit, and its checklist (`seeds.py build`). The trees aren't pushed.
