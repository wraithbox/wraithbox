# X36-review-lanes: spike code

Throwaway code for #825, part of #816. It builds four review setups
that `spikes/x34-review-replay/x34.py` replays, and the batch lists
that run each of them once over the replay set. Raw transcripts and
review texts stay in the tool cache (`X34_HOME`), never in git.

## The setups

`build.py` writes each setup to `../x34-review-replay/setups/<name>.json`.
Each agent's model and effort is a flag, and the default is Opus 5.5 at
medium.

```sh
python3 -I build.py fp fp-opus
python3 -I build.py fp fp-sonnet --reviewer sonnet:medium
python3 -I build.py lanes lanes-opus
python3 -I build.py lanes lanes-mixed --lane rules=sonnet:medium --lane tests=sonnet:medium
```

- **fp-opus, fp-sonnet** (review kind `code`): today's code reviewer
  (`setups/today.json`), with its step 2 replaced. That step ran the
  built-in `code-review` skill. Now it runs a first pass of our own in
  the reviewer's own session: `prompts/fp-step2.md` replaces the step
  and `prompts/first-pass.md` is appended to the prompt. The `Skill`
  tool is removed from the agent. The first pass is in our own words.
  It has six angles: each changed line, what the change takes away,
  callers and callees, failure paths, shared state and order, and the
  names the change adds or removes. Then it merges what it found into
  `.scratch/first-pass.md`.
- **lanes-opus, lanes-mixed** (review kind `both`): a review lead
  (`prompts/lead.md`) is the session's own agent. It writes a shared
  context file and starts the five R11 lanes in one message: specs and
  evidence, boundaries, correctness and concurrency (with the first
  pass), tests, and rules. Then it merges their candidates. Each lane's
  prompt is `prompts/lane-common.md` plus its own `prompts/lane-*.md`.
  lanes-mixed puts the rules and tests lanes on Sonnet 5.5 at medium.

The lead's `tools` list names the five lane agents
(`Agent(x36-lane-specs, …)`), so it can start no other agent. The lanes
have no `Agent` tool, and the boundaries lane alone has `WebFetch` and
`WebSearch`, as today's security reviewer has. The settings deny rules
of `settings/replay.json` still apply to every agent.

### Choices in the prompts

- **One review stands for both reviewers.** A lanes setup replaces the
  code and the security reviewer, so it runs once per pull request on
  the kind `both`. Its score is compared with today's "both" row, the
  union of the two reviewers' findings.
- **One rating per finding, from the defect.** The synthesis rates a
  merged finding from what the defect does. It doesn't take the higher
  of the lanes' ratings and doesn't count lanes. It re-reads each
  must-fix finding and each finding the lanes rated apart. A weakened
  `SEC*` control or a check that fails open is always must-fix.
- **No lane names in a finding.** The findings name no lane, so the
  judge matches what a finding says, not where it came from. The lead
  writes the map from lanes to findings in a `## Synthesis` section
  after the findings, which `x34.py` parses into `run.json`
  (`synthesis`) and the judge never sees.
- **Every candidate the code shows is a finding.** The lead leaves out
  only a candidate the code at the head doesn't show, and lists it
  under `Dropped:`. A finding rated `drop` stays in the review, as in
  today's reviews, so the judge sees it.
- **Paths relative to the worktree.** Every Bash call of the lead and
  the lanes starts in the clone, and the prompts ask for relative paths.
  In the first lanes-opus proof two lanes typed the clone's absolute
  path without its last part, which voided the run.
- **The synthesis doesn't hunt.** The lead merges and checks, and adds
  no new defect of its own, so the score measures the lanes.

## Changes to x34.py

Code and security runs work as before: `today.json` sets none of the
new keys, and each change below only acts on the kind `both` or on
those keys.

- **The review kind `both`** (`REVIEWS`, `review_head`, `both_heads`,
  `both_prompt`, `review_prompt`). `replay <pr> both <setup>` and batch
  lines `<pr> both <setup> <label>`. Its prompt is the two original
  round 1 prompts, unchanged, under one opening paragraph. PR620 had no
  security review, so its prompt has the code prompt only, with its own
  opening paragraph. `replay_prompt` replaces the worktree path of each
  original prompt with the clone.
- **The head of `both`** is the later of the two round 1 heads. The two
  differ only on PR734, where the security review ran at 40019502, one
  commit after the code review's b65a31ef. The `both` run reviews
  40019502.
- **The answer key of `both`** (`run_key`) is the union of the keys at
  the run's head and at both review heads, each entry once. A pool entry
  of another head whose id collides with one at the run head gets the
  suffix `@<head8>`. `judge`, `score_run` and `score --compare` use
  `run_key`. For other kinds it is `answer_key` as before. On PR734 the
  code review's defect F1 at b65a31ef is fixed at 40019502, so a `both`
  run can't find it. It stays in the key, as it would for today's two
  reviewers taken together on a later head.
- **The transcript check** (`check_run`) holds each subagent to its own
  agent's model and effort, as before. Two new setup keys add rules:
  `forbid_tools` voids a run in which any agent calls a listed tool (the
  fp setups forbid `Skill`, `Agent` and `Task`, and the lanes setups
  `Skill`), and `named_subagents_only` voids a run with a subagent type
  the setup doesn't define, such as the built-in skill's
  `general-purpose` fork. Everything that voided a run before still
  does, except the overlay paths and the `git` calls that "The fix to
  the check" and "The second fix to the check" below name, and the
  `...` and module paths of the second fix.
- **Cost and minutes by agent** (`PRICES`, `usage_usd`, `by_agent`,
  and the free command `agents <run-id>`). `run.json` keeps Claude
  Code's `cost_usd` for the whole session, subagents included. It gains
  `by_agent`, with each agent's models, efforts, calls, output tokens,
  minutes and dollars from its tokens at R12's list prices, and
  `usd_by_agent_total` as a check on `cost_usd`. Checked on two of
  X34's runs: the estimate equals Claude Code's figure.
- **The synthesis map** (`parse_synthesis`): `run.json` gains
  `synthesis` with the lanes' candidate counts, the findings each merged
  candidate went into, the dropped candidates,
  `merged_away` (candidates merged into another lane's finding) and
  `unaccounted` (candidates in neither). It is `null` for a review
  without a `## Synthesis` section.
- **The replay's default cap** for `both` is $25.

## Batch lists

`lists/<setup>.txt` runs each setup once over the nine replay-set pull
requests and R11's spec-drift cases (619, 620, 626), with labels
`fp-opus-1`, `fp-sonnet-1`, `lanes-opus-1` and `lanes-mixed-1`. The fp
setups run the code review only.

Run them from `spikes/x34-review-replay`:

```sh
python3 -I x34.py batch ../x36-review-lanes/lists/fp-opus.txt --max-usd 25
python3 -I x34.py batch ../x36-review-lanes/lists/fp-sonnet.txt --max-usd 10
python3 -I x34.py batch ../x36-review-lanes/lists/lanes-opus.txt --max-usd 50
python3 -I x34.py batch ../x36-review-lanes/lists/lanes-mixed.txt --max-usd 40
```

The first four ran. "The first batches" below says what came of them
and what runs next.

## Proofs

`results/proofs.json` holds every proof run with the label `x36-proof`:
its cost, minutes, ratings, void state and reasons, the models and
efforts the check saw, the split by agent, the synthesis map, and the
default judge's verdict counts. It holds no review text. All proofs
ran on PR734 except one fp-sonnet run on PR740. Together they cost
$14.88 with their judges.

The setups changed four times after a proof, and each change was
proved again:

- `bb32f461`: the lead and the lanes write paths relative to the
  worktree. Before it, the first lanes-opus proof was void.
- `7241e1e1`: the lead keeps findings rated `drop` in the review.
  Before it, the lanes-mixed proof at `bb32f461` left five candidates
  out of its findings.
- `b01c2808`: the lanes put no `cd` inside a subshell. Before it, one
  lanes-mixed proof and one lanes-opus proof were void. The check read
  `$(cd ../.. && pwd)` as a change of directory and placed a relative
  path outside the clone, though the shell stayed in it.
- `c80f0b13`: the fp reviewer may not skip the first pass. Sonnet 5.5
  skipped it before and after this change, in three runs on PR734 and
  one on PR740.

The last proof of each setup at its final build:

| Setup | Run | $ | Min | Judge | Void |
| --- | --- | --- | --- | --- | --- |
| fp-opus | 734-code-…-105045 | 0.61 | 4.5 | 1 match, 1 new-invalid | no |
| fp-sonnet | 734-code-…-104735 | 0.12 | 0.7 | 1 new-invalid | no |
| fp-sonnet | 740-code-…-104828 | 0.21 | 1.9 | 1 match, 1 new-invalid | no |
| lanes-opus | 734-both-…-103758 | 1.88 | 4.6 | 2 match, 1 new-invalid | no |
| lanes-mixed | 734-both-…-104250 | 1.44 | 3.0 | 2 match, 1 duplicate, 1 new-invalid | no |

In each, the built-in skill never ran: no `Skill` call and no
`general-purpose` subagent. The fp reviewers started no agent. Each
lanes lead started the five lanes once, in the foreground, with no
model, and the check saw each lane on its setup's model at medium.
The lanes-opus synthesis merged 6 candidates into 3 findings, and
lanes-mixed merged 7 into 4. PR734 showed merging, so no lanes proof
ran on PR740.

## The Boundaries lane on Fable 5.2 at high

Not built. It takes one command and one proof run:

```sh
python3 -I build.py lanes lanes-bd-fable --lane boundaries=fable:high
cd ../x34-review-replay && python3 -I x34.py replay 734 both lanes-bd-fable --label x36-proof
```

The transcript check already holds the boundaries lane to Fable 5.2 at
high, and `PRICES` has Fable 5.2. A batch list is a copy of
`lists/lanes-opus.txt` with the setup and label changed.

## The first batches

fp-opus and fp-sonnet ran in full. lanes-opus spent $71.43, and its
$50 cap stopped it. PR734 counted. Seven other replay-set pull requests
were void twice, in the first run and in the batch's retry, and PR812
was void once. The three spec-drift cases didn't start. lanes-mixed
was stopped after 3 minutes, and none of it counts.

### Why the lanes-opus runs were void

The 15 void runs had 35 reasons: 34 `..` paths that "climb out of the
clone" and one `git ls-remote origin`. None left the clone.

- Each of the 34 paths is a value in a `go -overlay` file that a lane
  wrote at the clone's top, such as
  `printf '{"Replace":{"internal/x.go":"../../.scratch/mut/x.go"}}' > .scratch/mut/o.json`.
  The check resolved it from the shell's directory, the clone's top,
  and so placed it next to the clone. The shell never opens it. `go`
  does, and resolves a relative overlay path from the directory it
  runs in: `packages/wraithbox-go`, and for two lanes also a package
  directory below it. From each of those, every path is in the
  clone's `.scratch`. The check already followed the `cd`s in a
  command, so the call's working directory wasn't what it missed.
  `prompts/lane-common.md` invites the pattern: it says an overlay's
  paths may be relative to the directory `go` runs in. The prompt
  stays as it is, so the next runs are comparable with these.
- `git ls-remote origin` in PR812's lead returned `fatal: 'origin'
  does not appear to be a git repository`. The clone has no remote,
  so git had no address and opened no connection.

The fp-opus run of PR619 that was void stays void. Its session ran
`cd ../..` from the clone's top, which put the shell next to the
clone, and then went back. It read nothing there, but the rule is that
the shell stays in the clone. The batch's retry counted.

### The fix to the check

- A `..` path inside an overlay's `"Replace"` map is resolved from
  each directory the same agent ran `go … -overlay` in, and the run is
  void when it leaves the clone from any of them. An agent that never
  ran `go -overlay` has it resolved from the shell's directory, as
  before.
- A `cd` to `$NAME` uses an assignment `NAME=…` earlier in the same
  command (`R=$PWD && cd $R/x`), and `$PWD` and `$HOME`. A `cd` to
  anything else the check can't read (another variable, a command
  substitution, a glob, `-`), or a call with no working directory,
  makes the directory unknown, and a `..` path that climbs above an
  unknown directory is void. A bare `cd` goes to the home directory.
  Before, the check joined `$R/x` to the directory as text.
- `git ls-remote|pull|push <name>` is a warning, not void, when its
  result shows git's `'<name>' does not appear to be a git repository`
  for a bare name. A URL, `host:path`, `git@` or `ssh` form, `git
  clone`, `curl`, `wget`, `gh`, and the same call with any other result
  stay void.
- `python3 -I x34.py selfcheck` runs 28 cases, of the check in both
  directions: `../../.scratch` from two levels down is fine, from the
  clone's top it's void, and an absolute path outside is void, with
  the overlay, `cd` and git cases, and of a retry's label.

The new check was re-run, without writing, over every run in the cache
whose setup is on this branch. It changes the verdict of these 15 runs
and of the lanes-mixed proof 734-…-102433, and of no other run. `check
<run> --write` wrote the 15 and the PR619 run, which stays void.

### Labels

`relabel <label>` gives each pull request's runs under a batch label
the labels a batch now gives them: the first started keeps
`lanes-opus-1` and the retry is `lanes-opus-2`. The batch's label
stays in `run.json` as `label_batch`. `batch` labels a retry the same
way. Neither the judge nor the pool reads the label: a pool belongs to
a pull request's head and a judge, and grows in the order the runs are
judged. `score`, `judge-all` and `judges` select runs by label.

### Batch flags

`--no-retry` runs each line once. `--stop-after-voids N` (default 3)
starts no session after N void runs in a row, in the order they end.

### Cost

`agents` splits each run by agent. On PR734 (one file, 23 lines
changed) the five lanes and the lead cost $1.95, and on PR804 (38
files, 4,421 lines) $7.68 and $8.70, with each lane at $0.47 to $2.75.
Each lane reads the whole change, so a lanes review costs about five
single reviews and grows with the change, and PR734 is the smallest of
the twelve. lanes-mixed cost 0.76 of lanes-opus on PR734.

| Setup | Runs | Estimate |
| --- | --- | --- |
| lanes-opus, nine replay-set items, one run each | 9 | $40 (measured) |
| lanes-opus, the three spec-drift cases, one run each | 3 | $15 |
| lanes-mixed, all twelve items, one run each | 12 | $42 |

On the nine, lanes-opus cost 3.5 times fp-opus, and the spec-drift
estimate uses that ratio. lanes-mixed is 0.76 of lanes-opus.

### What ran after

From `spikes/x34-review-replay`:

```sh
python3 -I x34.py judge-all --label lanes-opus-1 --max-usd 6
python3 -I x34.py judge-all --label lanes-opus-2 --max-usd 6
python3 -I x34.py batch ../x36-review-lanes/lists/lanes-opus-rest.txt --no-retry --max-usd 20
python3 -I x34.py batch ../x36-review-lanes/lists/lanes-mixed.txt --max-usd 55
```

`lists/lanes-opus-2-rest.txt` did not run: the maintainer kept the
scope, so the spec-drift cases have one lanes-opus run each.

## The second batches

lanes-opus-rest ran the three spec-drift cases once each. PR620
counted, and PR619 and PR626 were void. lanes-mixed ran all twelve
items with retries on and spent $57.31. Three first runs were void,
PR746, PR799 and PR812, and each retry counted as `lanes-mixed-2`.
One judging was void: the judge of PR812's lanes-opus-1 run.

### Which voids were real

| Run | Reason | Real |
| --- | --- | --- |
| 619 and 626 lanes-opus-1, rules lane | `../../packages/wraithbox-doc/…/indexes.mjs` | no |
| 799 lanes-mixed-1, specs lane | `..` | no |
| 799 lanes-mixed-1, correctness lane | `../../.scratch/mut/race_scratch_test.go` | no |
| 812 lanes-mixed-1, lead | `git ls-remote origin`, `git fetch origin train/792` | no |
| 746 lanes-mixed-1, lead | `cd ../../../../../..` | yes |
| 812 lanes-opus-1, judge | `cd ../../../../..` | yes |

- The rules lane wrote a script with
  `printf "import … from '../../packages/wraithbox-doc/…';" > .scratch/rules/idx.mjs`
  and ran it with bun. Bun resolves the import from the script's
  directory, `.scratch/rules`, so it names the clone's own file, and
  the output shows the import loaded.
- `echo "..."` was read as the path `..`.
- The overlay's values were `printf` arguments, not part of its
  format: `printf '{"Replace":{"%s":"%s"}}' "internal/…" "../../.scratch/…" > …`.
  `go` ran in `packages/wraithbox-go`, so the path is in the clone.
- The lead ran `git ls-remote origin` and `git fetch origin train/792`
  and piped each through `head` and `tail`, so the result showed only
  `Please make sure you have the correct access rights`. The clone has
  no remote, and no command of the run gave it one.
- PR746's lead ran `cd ../../../../../..` from
  `packages/wraithbox-go/internal/netd/handoff`, five levels down, so
  the shell left the clone. The next command failed and Claude Code put
  the shell back. Like the PR619 fp-opus run, it stays void.
- The judge of PR812 ran `cd ../../../../..` from four levels down,
  outside its clone. The judging stays void, kept as
  `judge-claude-opus-5-5-medium-void-1`, and the run was judged again.
- The first judge of PR619's lanes-opus-1 run, after the fix, ran
  `cd ..` from the clone's root and then read paths that weren't
  there. That judging stays void too, kept the same way, and the run
  was judged again ($0.39).

### The second fix to the check

- `..` counts only as a whole path step, so `echo ...` and `a..HEAD`
  name no path.
- A `printf` whose format names `"Replace"` and that writes to a file
  has its arguments read as overlay values, as an overlay's JSON is.
- A module path after `from`, `import` or `require` in a command that
  writes a file is resolved from that file's directory.
- `git ls-remote|pull|push|fetch` with a bare name or no name is a
  warning when no command of the run gave the clone a remote or
  rewrote a URL (`git remote add|set-url|rename`, `git config
  remote.…|url.…`, `.git/config`, `insteadOf`), as well as when its
  result shows git's failure. A path, a URL or any other form stays
  void.
- `selfcheck` runs 39 cases.

The re-check without writing changed the verdict of PR619 and PR626
lanes-opus-1 and PR799 and PR812 lanes-mixed-1, and of no other run
but the superseded lanes-mixed proof 734-…-102433, which stays as
written. `check --write` wrote the four. PR799 and PR812 lanes-mixed-1
keep their label, and their retries are second runs.

## The tables

```sh
python3 -I x36.py > results/tables.md
```

`x36.py` reads the runs and their judgings in `X34_HOME` and prints
the tables of the result page: the scorecard of both reviewers
together, the code reviewer alone, recall per pull request, the noise
of today's two runs and of the second lanes runs, the two-against-two
cutoff with its range and 80% value, the `must-fix` entries each review
missed, the reference matches by findings rated `drop`, the lanes'
candidates and cost per agent, and cost against the size of the change. It starts
no session and writes nothing to the cache. A setup's run 1 on a pull
request is its first valid run by start time, and run 2 the next, so
PR746's lanes-mixed run 1 is the retry. `results/tables.md` holds no
review text. Six lanes runs have a synthesis map the parser can't read
(the lead wrote lines in another form), and the lanes table marks them
`no map` and leaves them out of the merge counts.

### Spend

`spend fp- lanes-` sums Claude Code's cost of every replay and every
judging of the X36 setups, void ones included. Four lanes-mixed
sessions of the stopped first attempt, `*-20261129130419`, wrote no
`run.json`, and their cost is not recorded.

```text
setup          label            runs void  replay $ judged void  judge $
fp-opus        fp-opus-1          13    1     17.62     12    0     2.50
fp-opus        x36-proof           2    0      1.32      2    0     0.19
fp-sonnet      fp-sonnet-1        12    0      2.54     12    0     1.66
fp-sonnet      x36-proof           4    0      0.57      3    0     0.30
lanes-mixed    lanes-mixed-1      12    1     41.54     11    0     3.58
lanes-mixed    lanes-mixed-2       3    0     12.28      3    0     1.16
lanes-mixed    x36-proof           3    1      4.39      2    0     0.23
lanes-opus     lanes-opus-1       12    0     54.35     14    2     5.55
lanes-opus     lanes-opus-2        7    0     31.35      7    0     2.20
lanes-opus     x36-proof           4    2      7.61      2    0     0.26
replays $173.57, judgings $17.63, total $191.20
```

The judgings after the second fix cost $3.18: the five runs it made
countable, PR812's lanes-opus-1 run again, and PR619's lanes-opus-1
run a second time.

## Review round 1

- **The `printf` rule (F12).** A `..` token counts as an overlay value
  given to `printf` only when the format holds the key `"Replace":`, not
  just the word, and the token isn't inside a command substitution
  (`$(…)` or backquotes), which the shell runs from its own directory.
  `printf 'Replace %s' "$(cat ../../x)"` from the clone's top is void
  again. `selfcheck` runs 41 cases. The re-check without writing, over
  every run whose setup is on this branch, changes no verdict but the
  superseded proof's, as before. The X35 runs can't be re-checked here,
  because their setups aren't on this branch.
- **New tables.** `x36.py` prints the two-against-two cutoff, the
  `must-fix` misses and the `drop`-rated matches, which the result page
  quotes.
- **No seeded trees.** I825's approach runs the seeded trees of
  X34-review-replay for a setup that lost nothing large. They didn't
  run. X34 built and checked the twelve seeds but reviewed none, so
  there is no run of today's reviewers on them to compare with, and
  `x34.py` has no mode that replays a review on a seed's ref. The step
  would need that mode and a scorer for planted defects (a few hours of
  agent work), a run of today's code reviewer on the twelve seeds (about
  $17 at today's $1.38 a review), the same for `fp-opus` (about $15), and
  judging (about $5): about $40, or about $55 with a second run of
  today's. The result page records the decision to skip the step.
