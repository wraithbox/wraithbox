# R10 - Campaign efficiency

**Purpose:** Where the dollars, tokens and minutes of a campaign go, why
campaign I792 cost about twice as much per pull request as I720, why
three of I792's five waves picked two issues, and which harness changes
would cut cost or time most at the same quality. Measured over the four
campaigns I604, I622, I720 and I792 (2026-11-08 to 2026-11-29), from
their ledgers, the Claude Code transcripts and GitHub. Issue I817,
under I816. The scripts and the aggregate outputs are on the kept
branch `spike/r10-campaign-efficiency`.

**Requirements:** none. The note measures the agent harness, not the
product. Every `SEC*` control stays as it is under each recommendation.

## In short

- **One pull request costs about 8.80 dollars plus 5.25 per 1,000
  lines of code** (I720 and I792, 26 pull requests, r = 0.82). The fixed
  part is mostly the security review (3.20), the build (1.90), the
  wave's lead and dispatcher (1.50) and the code review (1.20).
- **I792 cost more per pull request because its pull requests were
  bigger.** Its median pull request changed 678 lines of code against
  155 in I720, and 21,410 in total against 4,694. Per 100 lines I792
  was cheaper, 1.12 dollars against 2.70. Bigger builds explain half of
  the difference, and more fix rounds and security review rounds the
  rest.
- **The security review is the largest role, 36% of the cost** of the
  pull requests, and about 3 dollars even on pull requests under 100
  lines (2.40 at the least, on a 29-line change).
- **Five of nine waves ran short, and the pick rule explains two.** In
  I792 waves 1 and 4 the rule skipped issues that shared a `comp:`
  label with one already picked. It fills from the next milestone only
  when fewer than half the places are full, so a wave of two out of four
  stayed at two. For I720 waves 3 and 4 and I792 wave 2, neither the
  ledger nor the dispatcher's transcript gives a reason. Two-issue waves
  made 1.6 pull requests an hour, four-issue waves 2.4.
- **The timing suggests waves run in lock step.** Every lead spawned
  its builders as one foreground batch, and in all nine waves the first
  reviews started within a minute of the batch's last builder handing
  back. Pull requests waited 0 to 33 minutes between opening and their
  first review, 162 minutes over 26 pull requests, most of it in three
  waves with one slow builder.
- **The worktree guard refused 243 commands in the waves of I720 and
  I792**, about 6% of their cost.

## Baseline: cost by role and pull request size

Dollars at list price from the transcripts (see "Method"), for the 26
pull requests that I720's and I792's waves built. "Code lines" leaves
out Markdown, MDX, SVG, the word lists and `github-refs.json`. Medians,
with the range in brackets where it matters.

| Code lines | Pull requests | First build | Fix rounds, per pull request | Code review, round 1 | Security review, round 1 | Total per pull request |
|---|---|---|---|---|---|---|
| under 100 | 8 | 1.08 | 0.27 | 0.71 | 3.18 [2.40 to 4.28] | 5.93 |
| 100 to 499 | 5 | 2.21 | 1.10 | 1.04 | 4.27 | 10.30 |
| 500 to 1,499 | 7 | 3.59 | 1.73 | 1.30 | 4.36 | 12.48 |
| 1,500 and up | 6 | 7.92 | 4.12 | 1.80 | 5.26 | 24.32 [17.61 to 45.24] |
| all | 26 | 3.16 | | 1.06 | 4.29 | 11.22 |

- The code review includes the forked `code-review` skill run.
- One fix round costs 1.15 dollars at the median, a later code review
  round 0.61, and a later security review round 2.97.
- The security review of a pull request that got one cost 5.40 dollars
  at the median over all its rounds [2.40 to 17.67].
- The total includes the pull request's share of its wave's lead and
  dispatcher, split evenly over the wave's pull requests. For PR740 and
  PR747 it also includes the agents the manager spawned for them in
  I720, about 9.40 dollars for a test fix, a rebase and a re-review
  (`perpr.py`, `manager_side`). The manager column under "Totals"
  counts the same dollars.

A linear fit of each part on the code lines, over the same 26 pull
requests (`fit.py`):

| Part | Fixed, dollars | Per 1,000 lines | Sum, dollars |
|---|---|---|---|
| Security review | 3.19 | 1.81 | 130.34 |
| First build | 1.88 | 1.97 | 100.40 |
| Lead and dispatcher | 1.48 | -0.03 | 37.70 |
| Code review | 1.20 | 0.39 | 41.42 |
| Fix rounds | 1.01 | 1.12 | 55.56 |
| **Total** | **8.78** | **5.25** | **365.43** |

The total is a fit of its own, so the parts add up to it only to
rounding.

## Method

- **Ledgers.** `.scratch/campaign/<n>/ledger.json` in the main
  checkout, final for all four campaigns: each wave's start, end,
  issues, result and `total_cost_usd` from `claude -p`
  (`scripts/campaign.mjs`). The ledger doesn't meter the manager's
  interactive session.
- **Transcripts.** Every session under `~/.claude/projects/` for this
  repository between the campaign's start and end: the four manager
  sessions, 14 wave sessions (dispatchers) and their subagents, 178
  agents in all. `extract.py` reads each API call's `usage`,
  deduplicated by message ID, and the agent's type, description and
  parent from its `.meta.json`. A forked `code-review` skill run is a
  `general-purpose` agent whose parent is a `code-reviewer`. The note
  quotes no transcript text except the harness's own refusal messages
  and agent descriptions.
- **Prices.** USD per million tokens, from the pricing page
  (https://platform.claude.com/docs/en/about-claude/pricing, read
  2026-11-29), each call priced by the model it names: Opus 5.5 at 4
  input, 5 for a 5-minute cache write, 8 for a 1-hour write, 0.20 read
  and 20 output, Fable 5.2 at 8, 10, 16, 0.20 and 40, and Fable 5.1 at
  10, 12.50, 20, 0.25 and 50. The security reviewers ran on Fable 5.1
  in I604 and I622 (78 calls) and on Fable 5.2 in I720 and I792 (858
  calls: 818 in the waves and 40 by the manager's own reviewer in
  I720), and every other agent on Opus 5.5. The first version of this
  note priced Fable 5.2 at Fable 5.1's rates, and this one corrects it.
- **Check against the ledger.** Transcript cost over ledger cost, per
  wave (`calib.py`): 1.00 for I604, 0.99 for I622, 0.99 to 1.00 for
  I720's four waves and 0.87 to 0.96 for I792's five. The figures below
  are transcript dollars, so I792's are 4 to 13% below its ledger.
- **Pull requests.** `gh pr view --json` for the 35 pull requests whose
  body names one of the campaigns, with reviews and comments, and
  `gh run list` and `gh run view --json jobs` for their 180 CI runs and
  the trains' runs. A review round is a posted review whose first line
  is `Code review, round <k>` or `Security review, round <k>`: 54 code
  and 41 security reviews. PR626's security round 3 was posted twice
  and counts twice. A finding is a line that opens `F<k>`, with its
  rating. No later round repeats an earlier finding's line, so each
  `must-fix` line is one finding (`mustfix.py`). PR740's code round 3
  was posted as an issue comment, so it isn't a review round here, and
  its `F12`, a `must-fix`, is added by hand.
- **Totals in the sibling notes.** This note's four campaigns cost
  520.48 transcript dollars, 9.83 more than R12-model-fit-by-role's
  510.65, because that note cuts each manager session when the
  campaign's report was written and this one counts the whole session
  (`extract.py`).
- **Counts in the sibling notes.** The review overlap note (I818)
  counts 54 code and 39 security reviews and 8 security `must-fix` in
  I792, because it leaves some security findings out by its task. 
  R12-model-fit-by-role counts 54 code and 39 security reviews and 35
  `re-checked:` comments over 34 pull requests, or 52 and 38 by the
  highest round per pull request. This note counts 9
  security `must-fix` in I792 and 6 code `must-fix` in I720.
- **Agents to pull requests.** By the pull request or issue number in
  the agent's description, and by hand for 10 descriptions that named
  another issue (`perpr.py`, `MANUAL`).
- **Rounds.** An agent's calls split at each message from another
  agent: a builder's first part is its first build, the later ones are
  fix rounds, and a reviewer's part `k` is its round `k`.
- **Cold calls.** A call is cold when it reads less than half of its
  context from the cache, as in R03-fix-rounds-compaction.
- **Time.** Minutes from the wave's start in the ledger. A pull request
  is done when its last agent call or CI run ends (`timeline.py`).
  Every minute in the note is active time inside a wave. The waves of
  I720 and I792 followed each other with 1 or 2 minutes between them.
- **Scripts.** Python 3, run with `python3 -I`, on the kept branch
  `spike/r10-campaign-efficiency` in `research/r10/`. The raw
  transcripts, review texts and CI logs stay on the maintainer's Mac.

## Results

### Totals and what ended each campaign

| Campaign | Waves | Ledger | Manager session | Pull requests | Ledger per pull request | What ended it |
|---|---|---|---|---|---|---|
| I604 | 1 | 11.89 | 50.96 | 5 | | the headless session stopped background tasks after 10 minutes (I609), and the manager finished the wave by hand |
| I622 | 1 | 32.11 | 29.94 | 4 | | the headless session exited on the lead's interim result (I631), and the manager merged by hand |
| I720 | 4 | 118.61 | 27.63 | 12 | 9.88 | the maintainer, after wave 4, with half the budget left |
| I792 | 5 | 254.02 | 11.42 | 14 | 18.14 | a Windows failure on the train after wave 4 (I815), and the manager stopped wave 5 early on budget |

- The manager column is transcript dollars for the manager's session
  and the agents it spawned itself. It holds the train reporter (8.85,
  7.26 and 7.04 dollars in I622, I720 and I792) and hand work outside
  the waves: 34.15 dollars in I604 to finish the wave, 13.78 in I622,
  9.39 in I720 for a test fix on PR740 and a rebase and re-review of
  PR747, and none in I792.
- I720 and I792 ran unattended, and their managers cost 11.42 to 27.63
  dollars. The report's 5% reserve is 12 to 15 dollars. I720's manager
  spent about twice that, a third of it on hand work. That hand work is
  in the per pull request figures too ("Baseline").

### Cost by role

All four campaigns, transcript dollars (`roles.py`). The number of
agents is in brackets. The rows add up to each campaign's transcript
total: 62.88, 61.74, 145.54 and 250.32 dollars. No researcher ran in
these campaigns.

| Role | I604 | I622 | I720 | I792 | All |
|---|---|---|---|---|---|
| Security reviewer | | 8.47 (2) | 45.69 (10) | 80.81 (11) | 134.97 |
| Builder, first build | 6.04 (3) | 10.45 (3) | 24.61 (13) | 71.30 (14) | 112.40 |
| Builder, fix rounds | | 4.11 (3) | 15.62 (10) | 37.20 (13) | 56.92 |
| Code reviewer | | 3.16 (3) | 9.29 (12) | 15.62 (14) | 28.07 |
| `code-review` skill run | | 1.52 (3) | 5.06 (12) | 8.36 (14) | 14.94 |
| Wave lead | 0.31 | 3.29 | 11.27 | 13.88 | 28.76 |
| Dispatcher | 0.46 | 0.80 | 6.35 | 6.19 | 13.80 |
| Spike builder | 5.10 (2) | | | 5.53 (1) | 10.63 |
| Manager, own calls | 16.81 | 7.31 | 10.98 | 4.38 | 39.48 |
| Agents the manager spawned | 34.15 | 22.63 | 16.65 | 7.04 | 80.47 |

- **I604's wave** is the builders, the spike builders, the lead and the
  dispatcher, 11.92 dollars against a ledger of 11.89. The manager
  finished it by hand, with agents of its own (last row).

- **Cache reads** are 97% of a builder's input tokens in its first
  build, 99% in its fix rounds and 94% for a security reviewer.
- **Where a role's dollars go** (I720 and I792 waves, `components.py`):
  the security reviewer spends 45% on cache writes, 40% on output and
  16% on reads, over 818 calls in the waves with 127k tokens of context and 1,535
  output tokens each. A builder spends 34% on writes, 39% on reads and
  28% on output, over 3,105 calls with 95k of context and 663 output
  tokens each.
- **Cold starts** (`cold.py`, I720 and I792). A security reviewer
  resumed for round 2 or 3 after 5 to 25 minutes rewrites its whole
  context: 10 calls, 1.86M tokens (186k each), 18.78 dollars, about
  1.88 dollars a round. Code reviewer resumes: 11 calls, 4.24 dollars. Builders: 22 cold
  calls after a compaction, 5.51 dollars. The builders' one-hour cache
  (R03-fix-rounds-compaction) keeps their resumes warm.
- **Compaction.** Builders compacted 4 times in I720 and 20 times in
  I792, 6 of them in PR804's builder (4,879 lines).
- **What a reviewer reads** (`reads.py`, round 1, by characters of tool
  results). Security reviewer: code 54%, specs and threats 25%, git
  diffs and logs 14%, GitHub 4%, harness pages 2%. Builder: code 57%,
  specs 15%. The harness's own pages aren't where the context goes.

### Why I792 cost twice as much per pull request

| Mean per pull request | I720 | I792 | Difference |
|---|---|---|---|
| First build | 1.99 | 5.47 | +3.48 |
| Fix rounds | 1.51 | 2.68 | +1.17 |
| Code review | 1.45 | 1.71 | +0.26 |
| Security review | 4.13 | 5.77 | +1.64 |
| Lead and dispatcher | 1.47 | 1.43 | -0.04 |
| **Total** | **10.54** | **17.06** | **+6.52** |

- **Size.** The fit predicts 10.8 dollars for I720's mean of 391 code
  lines and 16.8 for I792's mean of 1,529, close to the measured 10.54
  and 17.06. I720 had many small fixes of flaky tests: PR725 and PR726
  cost about 3 dollars each. I792 built features, among them PR804
  (4,879 lines, 45.24 dollars) and PR814 (6,174 lines).
- **Security rounds.** I720's security reviews found one `must-fix`, and
  I792's found nine. I792 had seven second rounds and one third round,
  I720 three second rounds.
- **Not the overhead.** The lead and dispatcher cost about 1.45 dollars
  per pull request in both.
- **Hand work.** I720's mean holds 0.78 dollars of the manager's hand
  work on PR740 and PR747. Without it, I720's mean is 9.76 and the
  difference 7.30.

### Time per wave

From `timeline.py`. Minutes from the wave's start. "Builders back" is
when the last builder of the lead's first batch handed back. "Last
opened" is when the last builder's pull request opened. "To first
review" is the sum, over the wave's pull requests, of the minutes
between each one's opening and its first review. "Waiting" is the sum, over
the wave's pull requests, of the minutes between each one's end and the
slowest one's end.

| Wave | Issues | Length | Builders back | Last opened | To first review | Lead ends | Slowest pull request, and why | Waiting |
|---|---|---|---|---|---|---|---|---|
| I720 w1 | 4 | 76 | 24 | 24 | 24 | 56 | PR722, a fix round and its CI | 57 |
| I720 w2 | 4 | 74 | 12 | 11 | 3 | 63 | PR734, security reviews started at 39 after a prompt error | 89 |
| I720 w3 | 3 | 121 | 17 | 17 | 9 | 96 | PR740, two fix rounds and a failed CI run, not merged | 61 |
| I720 w4 | 2 | 72 | 23 | 23 | 7 | 71 | PR747, CI failed on the train's report page | 7 |
| I792 w1 | 2 | 70 | 14 | 14 | 2 | 50 | PR794, two rounds | 8 |
| I792 w2 | 2 | 93 | 25 | 25 | 14 | 83 | PR799, three code rounds | 28 |
| I792 w3 | 4 | 127 | 42 | 57 | 36 | 114 | PR804, 4,879 lines, three security rounds | 142 |
| I792 w4 | 2 | 68 | 18 | 18 | 5 | 57 | PR808, two rounds | 7 |
| I792 w5 | 4 | 96 | 44 | 44 | 62 | 86 | PR812, 2,722 lines, stopped on budget | 35 |

- **Phases.** A first build took 8 to 42 minutes. A first review round
  took 4 to 15. A fix round with its CI took 10 to 25. CI on a pull
  request took 8.4 minutes at the median in I792 and 9.1 in I720.
  After the lead ended, the dispatcher's merges and the wave's end took
  1 to 25 more minutes, 11 at the median.
- **Reviews wait for the last builder.** Every lead spawned its
  builders in one assistant message as foreground Agent calls, and its
  reviewers the same way (`spawns.py`: 81 of 86 spawns in the waves
  were in the foreground). In all nine waves the first reviews started
  within a minute of the last builder of that batch handing back. In
  I792 wave 5, PR810 opened at minute 17 and PR812 at 28, and both got
  their first review at 45, after PR814's builder handed back at 44.
  The timing suggests a batch that returns to the lead only when its
  last agent does. That is an inference, and no documentation was
  checked for it. Over the 26 pull requests, 162 minutes went between
  opening and the first review, 6 per pull request on average and 33
  at most. I792 wave 5 (62), I792 wave 3 (36) and I720 wave 1 (24),
  each with one slow builder, hold 122 of them.
- **I792 wave 3** is the one wave with background spawns, and they came
  after the foreground batch. Its four builders returned together at
  minute 42 with two pull requests open: PR803's builder had stopped at
  minute 5 and PR804's had reached its turn limit at 36. PR801 waited
  33 minutes, from minute 10 to 43, for that batch. The lead then
  resumed PR803's builder in the background at 48 and spawned the
  reviewers of PR803 and PR804 in the background at 57 and 58, a minute
  after each opened. A minute is also what the last pull request of a
  foreground wave waits, so the wave doesn't compare batch and
  background spawns.
- **Fix rounds wait for the slowest review.** The lead sent the
  findings of a wave in one batch too. The fix round started 1 to 14
  minutes after the pull request's own reviews ended, 127 minutes in
  all, part of which is the lead posting reviews.
- **Effect on the wave.** The slowest pull request sets the length of
  the wave, and it waits little in either batch. So the lock step costs
  the other pull requests time, and the wave only a few minutes. The
  lock step matters for what comes after: no place frees for the next
  issue until the whole wave ends.

### Wave fill

Each wave had 4 places (`fill.py`, ledger results).

| Wave | Picked | Reason given |
|---|---|---|
| I720 w1, w2 | 4, 4 | full. In w2 one issue had no decision and its builder stopped after 2 minutes, 0.76 dollars |
| I720 w3 | 3 | not recorded. The report (W720-network-floor-mac) says w3 picked from a list taken before the manager's changes to I498 and I648 |
| I720 w4 | 2 | not recorded |
| I792 w1 | 2 | the other ready V1-M3 issues shared a component with the two picked |
| I792 w2 | 2 | not recorded |
| I792 w3 | 4 | full |
| I792 w4 | 2 | I498 shared `comp:wb-proxyd` with I536, and M3 filled half the places, so the rule took nothing from M7 |
| I792 w5 | 4 | full |

- The rule is `.claude/skills/wave/SKILL.md`, "Pick", step 4 (skip an
  issue that shares a `comp:` label or a hot file) and its campaign
  exception "Fill the wave" (take from the next milestone only when the
  milestone fills fewer than half the places).
- **The rule is the recorded reason in two of the five short waves**,
  I792 waves 1 and 4. For I720 waves 3 and 4 and I792 wave 2, the
  ledger gives no reason, and the dispatchers' transcripts hold none
  either: their written text starts after the pick (`pickwhy.py`). Why
  those three waves picked fewer isn't known.
- **What a short wave costs.** I792's three two-issue waves made 6 pull
  requests in 231 minutes, 1.6 an hour. The four-issue waves of both
  campaigns made 15 in 373 minutes, 2.4 an hour. The lead and dispatcher
  cost about 4 dollars a wave whatever its size, 2.00 dollars per pull
  request in a two-issue wave and 1.00 in a four-issue one.

### CI

From `ci.py` over 180 runs.

- **Job time,** median minutes: Swift 7.9, Go on `xcode-27` 6.5, Go on
  Windows 5.8, Go on Ubuntu 4.4, fuzz smoke 2.9 to 4.2, Docs 1.4. A
  pull request's run took 8.4 minutes at the median in I792 (11.9 at
  most) and 9.1 in I720 (39.6 at most).
- **Reruns:** one on I720's pull requests, none on I792's, one on
  I792's train (the dispatcher, I797).
- **Failures from outside the pull request.**
  - A word on the train's report page that the spell list didn't have
    turned red the Docs job of every pull request based on the train:
    PR740, PR746 and PR747 in I720, PR798 and PR799 in I792. In
    I720 wave 4 nothing merged, and the manager rebased and re-reviewed
    PR747 by hand for about 6 dollars.
  - Go on Ubuntu failed on all three I720 pull requests open at 18:21.
  - The I792 train: `TestAnswerBlocked` on `xcode-27` (I797) and
    `TestC11StoppedUnexpectedly` on Windows (I815), which ended the
    campaign.
- **Closes and reopens:** 7, all in I720: PR740 three times, PR746 and
  PR747 twice each (`gh api …/issues/<n>/events`). None in I792.

### Reviews

From `reviews.py` and `mustfix.py`. I720's code `must-fix` count
holds PR740's round 3 `F12`, posted as an issue comment ("Method").

| | I720 | I792 |
|---|---|---|
| First code review approves | 7 of 12 | 9 of 14 |
| First security review approves | 9 of 10 | 4 of 11 |
| Code `must-fix` findings | 6 | 8 |
| Security `must-fix` findings | 1 | 9 |
| Pull requests with a second or third security round | 3 | 7 |
| `re-checked:` comments | 10 | 14 |

- **Failed `code-review` skill runs:** none. Every code reviewer in the
  waves of I720 and I792 forked one skill run in its first round, and
  no review was done by hand instead.
- **Turn limits.** The builders of PR804 (I728) and PR814 (I650)
  reached the builder's 200 turns in their first build. The lead
  resumed both, as R03-fix-rounds-compaction recommends. No reviewer or
  lead came near its limit.

### Refused commands

From `refusals.py`, `errors.py` and `iso.py`, over tool results marked
as errors.

- **The worktree guard** refused 299 commands over the four campaigns,
  243 of them in the waves of I720 and I792: 126 from builders, 80 from
  security reviewers, 19 from code reviewers, 13 from leads and 5
  others. 90 agents hit it, one 14 times. The harness's message says
  why, in variants such as "this command is too complex to verify that
  it stays inside the worktree", "changes directory to the shared
  checkout before running git", "points git at a directory computed at
  runtime (-C ..)" and "runs gh with the text … inside a construct too
  complex to verify". All but three were Bash commands.
- **Their cost**, estimated as one call each at the role's mean cost
  per call (0.155 dollars for a security reviewer, 0.048 for a
  builder): about 20 dollars of the 357 in those waves, 6%, or 0.80
  dollars per pull request. The time per refusal isn't measured. This
  note's own scripts hit the guard once, on a path that contains `git`.
- **The permission system** refused 3 commands in the same waves, all
  from builders, and I792's report page (W792-network-floor-mac)
  counts refused probe writes in 7
  security reviews. These are by design.

## How the candidates compare

R12-model-fit-by-role ranks cheaper models per role, with savings of
5.5 to 74 dollars over the four campaigns, 0.16 to 2.20 dollars per
pull request over its 34, each with a quality risk that a test has to
rule out. The review overlap note (I818) asks how much the two reviews
find twice. The candidates here change the order of work and the
harness's rules, not the model or what a review covers. They save less
in dollars and more in minutes. Only the last needs a quality test,
and the fourth needs a trial wave because of a known failure.

| Rank | Candidate | Dollars per pull request | Minutes | Quality risk |
|---|---|---|---|---|
| 1 | Fill from the next milestone whenever a place is empty | about 1.00 in a short wave | about 13 wave minutes per pull request in a short wave | an issue of a later milestone runs early |
| 2 | Check the report page in `campaign.mjs` before it's committed | about 0.23, and no lost wave | 10 to 20 per affected pull request | none |
| 3 | Command forms the worktree guard accepts | about 0.80 | not measured | none |
| 4 | Hand back as each agent finishes | 0 | 6 per pull request on average, a few per wave | an interim notice can end the lead's wait and leave a pull request without a review (I631), and the lead's context grows |
| 5 | Re-check a security round fresh, scoped to the fix | up to 0.58 | none | a re-check that misses context |

The first version of this note also proposed letting two issues with
one `comp:` label into a wave. It is now under "Not recommended".

## Limits

- **The comparison rests on I720 and I792.** I604 and I622 each ran one
  wave and ended early, so their per pull request figures are left out.
- **The fit has 26 points** and one pull request of 6,174 lines. Its
  fixed part is the useful number. The slope above 2,000 lines rests on
  four pull requests.
- **Transcripts and ledger differ by up to 13%.** For I604, I622 and
  I720 they agree within 1%. For I792 the transcripts are 4 to 13%
  below the ledger. Auto mode's classifier calls and other side calls
  don't appear in the transcripts, and I792 wave 1, the lowest at 0.87,
  logged a classifier error. That is the likely cause, but it isn't
  measured. I792's dollars in this note are low by that much.
- **Time per refusal and the manager's active time** aren't measured.
- **Five I792 pull requests are still open** (PR803, PR806, PR812,
  PR813, PR814). Their cost so far is counted, and later rounds aren't.
- **Lead and dispatcher cost** is split evenly over a wave's pull
  requests, not by what the lead did for each.

## Recommendations

Each changes a harness file and goes to `main` between campaigns
(`docs/agents/campaigns.md`, "What may ride the train"). Ranked by
what each saves, wave minutes and lost waves first and dollars second,
and then by risk: a change that needs a trial for a known failure
ranks below the ones that don't.

1. **Fill the wave from the next milestone whenever a place is empty.**
   In `.claude/skills/wave/SKILL.md`, "Fill the wave": take from the
   next milestone whenever the pick leaves a place empty, not only when
   the milestone fills fewer than half, with the same rules. The
   `comp:` and hot-file rule (`docs/agents/orchestration.md`, "A wave",
   step 2, and `docs/agents/planning.md`, "Where work comes from", step
   4) stays as it is. Evidence: five of nine waves ran at two or three
   issues of four, at 1.6 pull requests an hour against 2.4. The half
   rule is the recorded reason in two of them, I792 waves 1 and 4. For
   the other three the reason isn't known, so the change may fill fewer
   waves than five. Saving: about 13 wave minutes and 1.00 dollar per
   pull request that would have run in a short wave. Risk: low, an
   issue of a later milestone runs before its milestone's turn. Trial:
   the next campaign's waves pick 4 of 4 whenever the next milestone
   has ready issues.
2. **Check the report page in `campaign.mjs` before it's committed.**
   In `scripts/campaign.mjs` and `docs/agents/campaigns.md`, "The
   report": run `mise run prose:spell` and `prose:lint` on the rendered
   page and refuse to commit on an error. The train reporter is already
   told to run both (`.claude/agents/train-reporter.md`, "Check before
   you hand back", step 2, since before I720), and the manager has
   checked by hand since I792 wave 1. The page still turned the Docs job
   red on 5 pull requests in I720 and I792 and left I720 wave 4 with
   nothing merged. An instruction wasn't enough. A check in the script that
   commits the page runs every time. Saving: PR747's rebase and re-review by hand cost about
   6 dollars, 0.23 per pull request over the 26, and a lost wave now and
   then. Risk: none. Trial: no Docs failure from the report page in the
   next campaign.
3. **Tell agents the command forms the worktree guard accepts.** In
   `docs/agents/working.md` and the agent files: one git or `gh`
   command per Bash call, run from the worktree, no `cd` before git,
   no `git -C` with a computed path, and a script file instead of a
   loop or a here-document around `gh`. Evidence: 243 refusals in two
   campaigns, about 6% of their cost. Saving: about 0.80 dollars per
   pull request. Risk: none, the guard stays. Trial: refusals per agent
   under one.
4. **Handle each hand-back as it comes.** In `.claude/agents/wave-lead.md`,
   steps 1 and 2, and `docs/agents/orchestration.md`, "A wave": spawn
   each builder and reviewer with `run_in_background`, and spawn a pull
   request's reviewers, or send its findings, the moment its own agent
   hands back. Evidence: 81 of 86 spawns were foreground batches. In
   all nine waves the first reviews started within a minute of the
   batch's last builder handing back, which suggests the batch held
   them. Pull requests waited 162 minutes for their first review, 122
   of them in three waves with one slow builder, and 127 for their fix
   rounds. No wave tried background spawns for its builders, so the
   saving is an estimate. Saving: no dollars, about 6 minutes per pull
   request and a few per wave, because the slowest pull request, which
   sets the wave's length, waits little. It also opens a later step,
   the wave refilling a place when its pull request is done. Risk: the
   known failure of background agents (`docs/agents/orchestration.md`,
   "Working with the platform", "An interim notice is not a
   hand-back"). An agent that ends its turn while its own background
   command runs sends an interim notice, and a lead with nothing of its
   own running is told to report, so a pull request opened later is
   never reviewed. That ended I622 (I631). The lead has to keep its own
   wait running until every agent has handed back (`wave-lead.md`,
   "Waiting"), and more notices fill its context, whose limit is 300
   turns. This is ranked fourth for that risk and the small saving.
   Trial: one wave with background builders, where every pull request
   gets its reviews and the minutes from opening to first review fall
   under 3 at the median.
5. **Re-check a security round with a fresh reviewer scoped to the
   fix.** In `docs/agents/orchestration.md`, "A wave", step 5, and
   `.claude/agents/wave-lead.md`, step 4, which both send a round after
   `needs changes` back to the same reviewer: a fresh
   `security-reviewer` gets the earlier findings, the range diff of the
   fix and the files it touches. Today's resume rewrites the reviewer's
   whole context cold, 186k tokens a call. A one-hour cache isn't the
   answer for this role: Fable's one-hour write costs 1.6 times the
   five-minute one, more than the cold rewrites save. Evidence: I720
   and I792 had 11 later security rounds, 8 of them after `needs
   changes` (the other 3 followed an approve), at 2.97 dollars each at
   the median. 10 later rounds opened with a cold call, 1.88 dollars
   each on average. Saving: at most the cold rewrite of the 8 rounds,
   8 × 1.88 = 15 dollars, or 0.58 per pull request, less what the fresh
   reviewer spends reading the fix. Risk: the re-check misses context
   the first round had, so it needs a replay against the 9 `must-fix`
   findings of I792 first. The review overlap note (I818) should decide
   the form.

Not recommended:

- **Two issues with one `comp:` label in one wave.** The first version
  of this note proposed it, for when the next milestone has nothing
  either. It relaxes `docs/agents/orchestration.md`, "A wave", step 2
  ("Avoid two issues with the same `comp:` label") and
  `docs/agents/planning.md`, "Where work comes from", step 4. The
  second pull request to merge rebases onto changes to the same code,
  and that gets a new review round (`wave-lead.md`, step 4): by the
  medians above 0.61 for code, 2.97 for security and 1.15 for the fix
  round, about 4.73 dollars, more than the 1.00 a fuller wave saves. A
  pull request that conflicts rebases only in the next wave and takes a
  place there. Two pull requests can each pass review and CI alone and
  fail together on the train, and a train failure ended I792 (I815).
  The labels most likely to pair are the security-sensitive processes
  (`comp:wb-netd`, `comp:wb-proxyd`, `comp:wb-guestd`), where each
  reviewer would read a base without the other's change. The rule stays
  as it is.
- **Splitting large issues to save money.** Every pull request pays the
  fixed 8.78 dollars, so two halves cost more than the whole. Split for
  review quality, if at all.
- **Trimming the agent pages.** Harness pages are 2% of what a
  reviewer reads in its first round.

## Proposed issues

All under I816.

- `harness: fill a campaign wave from the next milestone whenever a
  place is empty` (recommendation 1).
- `campaign: check the report page's prose before committing it`
  (recommendation 2).
- `harness: document the command forms the worktree guard accepts`
  (recommendation 3).
- `harness: trial a wave lead that handles each hand-back as it comes`
  (recommendation 4).
- `harness: replay a fresh, scoped security re-check against I792's
  must-fix findings` (recommendation 5, after I818).

**Status:** Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 35 pull requests). A pull request costs about 8.80 dollars plus 5.25 per 1,000 code lines, and I792's larger pull requests explain its higher cost per pull request. Recommends five harness changes, ranked by wave minutes and lost waves saved, then dollars, then risk, and keeps the `comp:` rule.
