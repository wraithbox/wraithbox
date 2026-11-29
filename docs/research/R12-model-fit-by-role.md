# R12 - Model fit by agent role

**Purpose:** Which agent roles could run on Sonnet 5.5, or at a lower
effort, at the same quality, what each move would save, and how to test
each one before deciding. Measured over the session transcripts, ledgers
and pull requests of campaigns I604, I622, I720 and I792 (2026-11-08 to
2026-11-29), with list prices read on 2026-11-29. Part of the plan in
I816. The note ranks and designs tests. It doesn't decide.

**Requirements:** none. This note is about the agent harness, not the
product.

## The question

Today every agent runs on Opus 5.5 at medium effort, except the
security reviewer (Fable 5.2 at high) and the wave lead and train
reporter (Opus 5.5 at high). The agent files in `.claude/agents/` set
this, and `docs/agents/orchestration.md` ("Effort") says a spawn
doesn't set its own. R02-builder-effort moved builders and code
reviewers from high to medium. R03-fix-rounds-compaction measured what
a fix round costs. Nobody has measured a cheaper model for any role.

I817 measures campaign cost and time by role in detail, and I818
designs the review lanes and a reference defect list. This note uses a
simple cost share and leaves both of those to them.

## Method

- **Transcripts.** The 15 sessions of the four campaigns under
  `~/.claude/projects/-Users-lsimons-git-wraithbox-wraithbox/`: one
  manager session and one headless `/wave` session per wave. Each
  subagent's `.jsonl` and `.meta.json` give its type, parent, spawn
  depth and description. Each manager session is cut at the time its
  campaign report was written, so later attended work isn't counted. A
  script in `.scratch/bin/` reads every `assistant` record once per
  message ID and sums `usage` (input, 5-minute and 1-hour cache writes,
  cache reads, output). It reads `params.model` and
  `params.output_config.effort` from the `api-request` records, so the
  model and effort below are what the API received, not what a file
  asked for. Run with `python3 -I`, read only.
- **Roles.** A subagent's `agentType`. The main conversation of a
  `/wave` session is the dispatcher, and of a `/campaign` session the
  manager. A `general-purpose` agent whose parent is a code reviewer is
  the fork of the built-in `/code-review` skill.
- **Cost.** Each call priced at the list prices below. The per-wave sums
  match the ledgers' `costUsd` within 1% for I604, I622 and I720 (wave
  2 of I720: 19.31 against 19.31 dollars). For I792 they come out 5% to
  13% under the ledger (wave 3: 69.48 against 73.71). The I792 sessions
  have an `auto-mode-classifier-error.txt`, so the gap is probably the
  auto mode classifier's calls, which the transcripts don't hold
  (inferred).
- **Reviews.** `gh pr view` on the 34 pull requests against
  `train/604`, `train/622`, `train/720` and `train/792`. A script counts
  the `Code review, round N` and `Security review, round N` comments and
  the rating of each finding (`F1 · must-fix · …` for code,
  `F1 · medium · must-fix · …` for security). I604 and I622 used an
  older format, so their counts are rounds only. The findings lists in
  the I720 and I792 wave files give the outcome of each folded or dropped
  finding.
- **Mistakes.** The campaign narratives and wave files under
  `.scratch/campaign/<n>/`.
- **Prices and mechanics.** The pages named in "Prices" and "How Claude
  Code picks a model", fetched on 2026-11-29. No outside repository was
  cloned and nothing was run but `gh` and the scripts.

The repository is public. The note gives figures and short quotes about
the harness, and nothing from a security finding's content beyond its
count, severity and file.

## Prices

From https://platform.claude.com/docs/en/about-claude/pricing, read
2026-11-29, in dollars per million tokens:

| Model | Input | 5-minute write | 1-hour write | Cache read | Output |
|---|---|---|---|---|---|
| Fable 5.2 | 8 | 10 | 16 | 0.20 | 40 |
| Fable 5.1 | 10 | 12.50 | 20 | 0.25 | 50 |
| Opus 5.5 | 4 | 5 | 8 | 0.20 | 20 |
| Sonnet 5.5 | 2 | 2.50 | 4 | 0.10 | 10 |
| Haiku 5.5, prompt up to 100k | 0.10 | 0.125 | 0.20 | 0.01 | 0.50 |
| Haiku 5.5, prompt over 100k | 0.50 | 0.625 | 1 | 0.05 | 2.50 |

- Sonnet 5.5 costs half of Opus 5.5 in every column, so moving a role
  saves half its cost if the tokens stay the same.
- Fable 5.2 costs twice Opus 5.5 except for cache reads, which cost the
  same. Fable 5.1 ran 78 of the security reviewers' calls in I604 and
  I622.
- `anthropic.com/pricing` redirects to `claude.com/pricing`, which
  wasn't fetched. The API page above is the source.

On speed, https://platform.claude.com/docs/en/about-claude/models/overview
rates latency as "Moderate" for Fable and Opus, "Fast" for Sonnet and
"Fastest" for Haiku, with no tokens-per-second figure. It gives each a
1M context and 128k of output, and a default effort of high for Fable
and Sonnet and medium for Opus and Haiku. This note doesn't measure
speed.

## Results

### Cost by role

Over the four campaigns, 178 agents cost 510.65 dollars at list price
(I604 55.49, I622 61.23, I720 143.90, I792 250.03). Median calls,
context and minutes are per agent.

| Role | Agents | Dollars | Share | Calls | Context, median and largest | Minutes | Model, effort |
|---|---|---|---|---|---|---|---|
| Builder | 40 | 182.41 | 35.7% | 71 | 126k, 167k | 43 | Opus, medium |
| Security reviewer | 28 | 154.44 | 30.2% | 34 | 157k, 378k | 12 | Fable, high |
| Code reviewer | 38 | 38.45 | 7.5% | 20 | 67k, 164k | 6 | Opus, medium |
| Manager | 4 | 29.66 | 5.8% | 186 | 195k, 211k | | Opus, medium and high |
| Wave lead | 11 | 28.77 | 5.6% | 45 | 119k, 165k | 62 | Opus, high |
| Train reporter | 3 | 23.15 | 4.5% | 100 | 286k, 305k | | Opus, high |
| Spike builder | 5 | 20.47 | 4.0% | 92 | 162k, 167k | | Opus, medium |
| `/code-review` fork | 38 | 19.49 | 3.8% | 12 | 46k, 102k | 2 | Opus, medium |
| Dispatcher | 11 | 13.80 | 2.7% | 39 | 80k, 102k | | Opus, medium and high |

Where the money goes inside a role, as cache writes, cache reads and
output (input is under 1%):

| Role | Writes | Reads | Output |
|---|---|---|---|
| Builder | 34% | 38% | 28% |
| Security reviewer | 45% | 15% | 40% |
| Code reviewer | 50% | 22% | 28% |
| `/code-review` fork | 47% | 16% | 37% |
| Wave lead | 36% | 34% | 30% |
| Train reporter | 28% | 45% | 28% |

Builders, wave leads, managers, spike builders and dispatchers write
the 1-hour cache, and reviewers, forks and the train reporter write the
5-minute one (observed).

### What each role does

The tool calls, with Bash split by its command:

- **Builder** (4,699 calls): Bash reads (`cat`, `grep`, `sed`) 38%,
  other Bash 14%, `git` 12%, Edit 12%, Write 6%, `go` 4%, `gh` 4%, `mise
  run ci` and check watching 3%. Most calls read code. The judgment is
  in the few edits and in what the builder chooses to test.
- **Security reviewer**: Bash reads 45%, `git` 14%, Read 13%, `go` 7%.
  It reads and reasons. 40% of its cost is output.
- **Code reviewer**: reads 40%, `git` 12%, `mise` 12%, Skill 4%. The
  skill call starts the fork, which does the reading behind the
  findings.
- **Wave lead**: Agent 14%, Write 13%, SendMessage 10%, `gh` 9%, other
  Bash 35%. It spawns, routes findings, merges and writes reports.
- **Train reporter**: other Bash 50% and reads 19%. It reads the
  ledgers and writes one page.
- **Dispatcher**: other Bash 48%, reads 19%, `gh` 11%.

Builders and both reviewers do the
work the reviews exist to check: their mistakes are defects. Leads,
managers, dispatchers and the train reporter follow a written procedure,
and their mistakes cost rounds and checks, not defects on `main`.

### Builders by kind of issue

Sorted by what each builder changed, from its description and pull
request. Security-sensitive means a change in `wb-netd`, `wb-proxyd`,
`wb-hostd`'s socket handlers, the hand-off path or git transport. A
"later round" is everything after the builder's first resume message,
which is a fix round in most cases.

| Kind | Builders | Dollars | First build | Later rounds | Resume messages |
|---|---|---|---|---|---|
| Security-sensitive | 23 | 148.85 | 96.20 | 52.65 (35%) | 29 |
| Spike | 5 | 20.47 | 10.24 | 10.23 (50%) | 10 |
| Other, not security-sensitive | 6 | 12.39 | 10.01 | 2.38 (19%) | 5 |
| Test and flake fixes | 6 | 10.92 | 9.12 | 1.81 (17%) | 5 |
| Docs and specs | 5 | 10.25 | 6.90 | 3.34 (33%) | 4 |

- Security-sensitive builders cost 82% of builder spending. The
  candidates that look safest (docs, tests and small fixes) cost 33.56
  dollars together, 6.6% of the four campaigns.
- The most expensive builder, I728's hand-off sockets, cost 22.57
  dollars over 402 calls and 6 compactions. The cheapest builds were
  0.37 to 1.93 dollars (a fold round, I577, I580, I589, I634, I611).
- Builders compact often: the largest context is near 166k across
  many builders, under the 200k `autoCompactWindow`.

### What goes wrong today

Over the 34 pull requests there were 52 code review rounds and 38
security review rounds, and 35 `re-checked:` comments.

| Review | `must-fix` | Pull requests with one | Fold | Drop |
|---|---|---|---|---|
| Code | 14 | 10 | 95 | 85 |
| Security | 10, and 1 rated in private | 8 | 117 | 23 |

- **Where.** Every `must-fix` is on a pull request that changes the
  daemons, the hand-off path or the guest's admin channel, in its code
  or in a spec page it changed. No pull request for docs, a spike or a flaky test
  got one. The smallest pull requests with one are PR803 (113 lines) and
  PR722 (127).
- **Code `must-fix` kinds**, from the first line of each: concurrency
  and ordering (a lock released before a record, a wait deleted on
  cancel, a check outside its lock, a signal after reaping) 5, spec or
  test-doc text that disagrees with the code 4, protocol behavior
  (HTTP/1.1 framing, a missing FIN, an idle upstream) 3, a counting rule
  1, and a flaky test 1.
- **Overlap.** 3 of the 10 security `must-fix` findings name the same
  file and line as a code `must-fix` on the same pull request (PR799,
  PR804, PR808). The rest the code review didn't rate `must-fix`. I818
  covers the overlap.
- **Reviewer mistakes.** On PR799 a code review finding (`F6`) proposed
  counting an overrun only after a delivered notice. It fails open, and
  the builder skipped it, and the security review agreed (I792
  narrative). On PR804 the two reviews disagreed on which daemon a send
  error is charged to (`F4` and `F9`), and the stricter side was taken.
- **Lead and manager mistakes.** The I720 wave 2 lead first reported
  without security reviews, and added them after the dispatcher asked
  (`720/wave-2.json`). The I720 manager's report page failed the Docs
  check twice, once on the spelling `acks`, which cost a round of checks
  on every open pull request. The headless exits of I609 and I631 were
  harness defects, not the model.

### Earlier results

- R02-builder-effort: high effort didn't lower `must-fix` findings or
  rounds for builders and cost about twice the tokens. A code review at
  medium cost about 50k tokens, and at high 100k to 190k. A second
  independent reviewer found `must-fix` findings the first missed.
- R03-fix-rounds-compaction: a fix round's cost is for the most part the context
  the builder carries, and every `must-fix` round was approved at the
  next review.

## How Claude Code picks a model

Each line says how it's known: documented (with the page), observed in
the transcripts, or inferred.

- **An agent file's `model` and `effort` apply.** Documented
  (https://code.claude.com/docs/en/sub-agents) and observed: builders
  sent `claude-opus-5-5` at `medium`, security reviewers
  `claude-fable-5-2` at `high`, wave leads `claude-opus-5-5` at `high`.
- **Precedence.** Documented (sub-agents): the Agent tool's `model`
  parameter, then the frontmatter, then `CLAUDE_CODE_SUBAGENT_MODEL`,
  then the parent's model. `CLAUDE_CODE_SUBAGENT_MODEL_FORCE=1` (v2.1.257
  and later) overrides the frontmatter for every subagent. A per-spawn
  `effort` parameter needs v2.1.292 and persists on resume. Our leads
  don't pass either (`orchestration.md`, "Effort").
- **A test doesn't need a harness change.** Documented
  (https://code.claude.com/docs/en/cli-reference): `--agents` defines
  agents from JSON, from a file under `--print` since v2.1.281, and
  `--model` and `--effort` set the session's. Inferred: a replay can
  run a variant of an agent file from `.scratch/` and leave
  `.claude/agents/` alone.
- **The dispatcher and manager use the maintainer's default.** Observed:
  `scripts/campaign.mjs` (lines 169-182) passes no `--model` or
  `--effort`, and the project settings and skills set neither. The
  dispatchers sent 216 calls at `medium` and 166 at `high`, and the
  managers 454 and 220, so their effort followed whatever the session
  had (inferred).
- **The `/code-review` fork inherits its parent's model and effort.**
  Documented (sub-agents: a nested subagent "runs on the model of its
  parent" unless its own `model` is set) and observed: every fork sent
  `claude-opus-5-5` at `medium`.
- **The skill's level is a prompt recipe, separate from the API
  effort.** Observed: all 38 code reviewers called `/code-review
  medium`, and every fork's prompt named a "high effort" recipe: "8
  inline angles → dedup (no verify) → ≤10 findings" on v2.1.318 to
  2.1.322 (24 forks), and "4 inline angles (bugs + conventions)" on
  v2.1.330 to 2.1.332 (14 forks). One review outside the campaigns
  passed `low` and got a one-pass recipe at API effort `low`. Documented
  (https://code.claude.com/docs/en/code-review-local): coverage depends
  on "your model and effort level". Inferred: the recipe depends on the
  model and the Claude Code version, so a model change also changes what
  the review checks.
- **The fork is at the nesting limit.** Observed: dispatcher at depth
  0, lead 1, code reviewer 2, fork 3. Documented (sub-agents): nesting
  goes "up to three layers below the main conversation".
- **Sonnet 5.5 takes every effort level, with `high` as its default.**
  Documented (https://platform.claude.com/docs/en/build-with-claude/effort),
  which also advises `medium` "for well-specified tasks" in agentic
  coding. Our files set `effort`, so the default doesn't apply.
- **Changing effort in a running conversation can invalidate its
  cache.** Documented (effort page). Inferred: switching a resumed
  builder's model or effort for a fix round pays its whole context as a
  cache write, the cold round of R03-fix-rounds-compaction.
- **Haiku 5.5 skips steps at low effort in long prompts.** Documented
  (effort page): "more likely to skip a search, stop early, or skip a
  check at `low`."

## The candidates

The saving assumes the same tokens at Sonnet's price. A weaker model
may take more calls, which the tests measure.

| Rank | Move | Share | Saving over the 4 campaigns | Main risk |
|---|---|---|---|---|
| 1 | Builders of docs, tests and small fixes on Sonnet, medium | 6.6% | 16.8 | Little: no `must-fix` on such a pull request so far |
| 2 | Code reviewer and its fork on Sonnet, medium | 11.3% | 29.0 | A missed `must-fix` on a pull request with no security review |
| 3 | Train reporter on Sonnet, or Opus at medium | 4.5% | up to 11.6 | A report that fails Docs and costs a round of checks |
| 4 | Security-sensitive builders on Sonnet, medium | 29.1% | 74.4 | More `must-fix` rounds, and defects the reviews miss |
| 5 | Wave lead at medium, manager and dispatcher pinned | 14.1% | unknown, Sonnet would be 36.1 | A wrong merge or a skipped review |
| 6 | Security reviewer on Opus at high, or Fable at medium | 30.2% | 65.6 for Opus, unknown for medium | A missed vulnerability. This is the control |

- **Rank 1** is safe and small. It's first because the risk is the
  lowest, not because it saves much.
- **Rank 2** has a cheap test and a known reference: the 14 code
  `must-fix` findings. The fork's recipe changes with the model. The
  test measures the model and the recipe together.
- **Rank 4** is the largest saving. It needs the strongest test,
  because the reviews then have to catch more.
- **Rank 6** saves as much as rank 4. A cheaper security reviewer may
  find fewer real problems while the review still approves, and no
  later step catches that. It moves only on a replay that finds
  everything the current reviewer found. Fable at medium keeps the model
  and cuts output and calls, and its saving is unknown until measured.
- The Fable price for cache reads equals Opus's, so moving the security
  reviewer to Opus saves on writes and output only: 0.5 × (45% + 40%)
  of its cost.
- **Spike builders** (4.0%) aren't ranked. A decision depends on a
  spike's result, and five spikes are too few to test.

### A cost model

What one extra round costs, from the role means above: a builder's
resume message 1.33 dollars (70.40 over 53 messages), a code review
round 1.11 (38.45 plus the fork's 19.49, over 52 rounds), and a security
review round 4.06 (154.44 over 38). The lead's share isn't counted.

| Move | Saving | Extra round costs | Rounds to cancel it | Builds |
|---|---|---|---|---|
| Rank 1 builders | 16.8 | 2.44 | 7 | 17 |
| Rank 4 builders | 74.4 | 6.50 | 11 | 23 |

- Rank 1 breaks even at 7 extra rounds over 17 builds, about 0.4 per
  build. These builds needed 14 resume messages in total.
- Rank 4 breaks even at 11 extra rounds over 23 builds, about 0.5 per
  build. They needed 29.
- The model doesn't count the larger cost: a defect that reaches the
  train. One such defect costs a follow-up issue, a build and two
  reviews, about 10 dollars at the medians, and the maintainer's time.
  Rank 4 and rank 6 have to show no more escapes, not only fewer
  dollars.

## Test designs

The budget for the whole plan is under 500 dollars (I816). The
estimates below use this note's medians.

### Builders: rebuild 8 closed issues

Rebuild each from the base commit of its merged pull request (the
parent of its first commit), with the issue body as it was. Each issue gets two arms: Opus at medium (a fresh control, since the harness has
changed since) and Sonnet at medium. A blind judge compares each result
with the merged pull request and its review history.

| Issue | Pull request | Base | Kind | Lines | Why |
|---|---|---|---|---|---|
| I611 | PR801 | `6c07b44e` | docs | +75/-6 | One code review, folds only |
| I580 | PR725 | `a46b50fb` | Swift test | +20/-5 | Flake, code review only |
| I547 | PR726 | `a46b50fb` | Go test | +6/-2 | Flake, the smallest |
| I589 | PR733 | `7e99f35e` | Go test | +76/-17 | Flake whose review found a production gap (I736) |
| I634 | PR734 | `7e99f35e` | Go test | +19/-10 | Flake, two rechecks |
| I629 | PR810 | `0f9b2314` | Swift feature | +494/-98 | Larger, not security-sensitive |
| I569 | PR722 | `a46b50fb` | `wb-netd` | +113/-14 | Code `must-fix`, an ordering race |
| I736 | PR798 | `dc880619` | `wb-netd` | +535/-20 | Security `must-fix` |

- **Measures.** `must-fix` findings at the first review, rounds to
  approve, whether the known `must-fix` recurs, CI, dollars and
  minutes. Each review runs on today's reviewer settings for both arms.
- **Cost.** The originals' first builds cost 12.17 dollars, so about 12
  for the Opus arm and 6 to 12 for Sonnet. Reviews add about 18 dollars
  for 16 code reviews and 32 for 8 security reviews (I589, I634, I569
  and I736 had one), and a judge about 10. About 80 dollars.
- **Decision rule, written before the run.** Move rank 1 when Sonnet's
  six non-security builds need no more rounds than Opus's and have no
  `must-fix`. Rank 4 needs more than two security-sensitive rebuilds:
  if both match, the next step is a campaign with Sonnet builders on
  half its security-sensitive issues, with the ledger recording the
  model.
- The trains' base commits are reachable from `main` through the train
  merges. The judge must not see which arm built which branch.

### Reviewers: replay at fixed heads

Replay each review on the head the original round 1 review saw, against
the reference defect list I818 builds. At most 5 combinations:

| Combination | Role | Why |
|---|---|---|
| Opus, medium | code | Today's setting, rerun because the recipe changed between versions |
| Sonnet, medium | code | Rank 2 |
| Sonnet, high | code | Sonnet's default, and the documented step up |
| Opus, high | security | Rank 6, the cheaper model |
| Fable, medium | security | Rank 6, the cheaper effort |

- **Pull requests.** The 10 with a code `must-fix` (PR722, PR739,
  PR740, PR746, PR747, PR799, PR804, PR808, PR812, PR813), the 3 more
  with only a security `must-fix` (PR798, PR803, PR814), and 4 clean ones
  (PR733, PR735, PR795, PR801). The private finding on PR803 is counted
  only as found or not.
- **Cost.** About 1.10 dollars a code review: about 57 for the three
  code combinations on 17 pull requests. Security reviews cost 4.06 on
  average at Fable high, so about 2 to 4 at the cheaper settings: about
  70 for two combinations on the 11 with a security `must-fix` or a clean
  security review, plus 16 to rerun Fable at high on 4. About 140
  dollars, which with the rebuild and the reporter test stays near 230.
- **Noise.** With about 14 pull requests, a difference of one or two
  findings is noise (I816). The recorded Fable-at-high reviews ran once,
  so a rerun of that setting on 4 pull requests shows the spread.
- Pin the `/code-review` recipe for the replay, or every combination
  also measures a different Claude Code version.

### Leads, re-checks and the train reporter

- **Train reporter: worth a test.** Rewrite the three existing reports
  from their ledgers on Sonnet at medium and Opus at medium, about 5
  dollars each. Compare with the merged pages, and run `prose:spell` and
  `doc:build` on each.
- **Wave lead: no test of its own.** A wave can't be replayed
  without rerunning its builders. Run the next campaign's leads at Opus
  medium, recorded in the ledger, and compare the mistakes listed above.
- **Re-checks** are done by the lead, so they move with it.
- **Dispatcher and manager:** set their model and effort first. They
  run at whatever the maintainer's session has, so a test today would
  measure an unknown setting.

## Limits

- The campaigns ran on one lane (network floor on the Mac). The issues
  are for the most part Go daemon work, so the docs and test groups are small.
- The ledgers don't record the model or effort per agent. This note read them
  from the transcripts.
- The I792 costs are 5% to 13% under the ledger, probably from auto
  mode classifier calls.
- The code `must-fix` kinds come from the first line of each finding,
  sorted by hand.
- Speed wasn't measured. The models page gives only a rating.
- The 720 wave 2 lead's skipped reviews, and the reviewer mistakes, are
  single events.

## Recommendations

Each changes a harness file, so it goes to `main` between campaigns.

- **Record model and effort per agent in the ledger**
  (`scripts/campaign.mjs`, `docs/agents/campaigns.md`). Every later
  comparison needs it, and the transcripts already hold it.
- **Pin the dispatcher's and manager's model and effort**
  (`scripts/campaign.mjs`, `--model` and `--effort`), so a campaign
  doesn't run at the maintainer's last setting.
- **Run the builder rebuild** of the 8 issues above, then move rank 1
  builders to Sonnet at medium if the rebuild meets the rule. That needs a way to
  pick the model per spawn (the Agent tool's `model` parameter in
  `orchestration.md`), or a separate agent file for those issues.
- **Run the reviewer replays** with I818's defect list, and pin the
  review recipe. A review skill of our own gives a fixed recipe (I818).
  Mind the nesting limit: a review with lanes under the fork's depth
  needs depth 4.
- **Test the train reporter** on Sonnet and Opus at medium.
- **Keep the security reviewer on Fable at high** until a replay shows
  a cheaper setting finds every `must-fix` it found. `SEC*` controls
  depend on that review, and nothing here weakens one.

**Status:** Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 34 pull requests). Recommends tests and doesn't decide
