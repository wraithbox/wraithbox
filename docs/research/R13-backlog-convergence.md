# R13 - Backlog convergence

**Purpose:** Why the open issue count keeps growing while the
requirements are unchanged, how much of that growth comes from follow-ups
that builders, reviewers, waves, and campaigns file, and which harness
settings make the backlog converge while the quality and security
invariants hold. Measured on 2026-12-07 at `191b826d` over every issue
and pull request of `wraithbox/wraithbox` (643 issues, 437 pull
requests, 2026-10-03 to 2026-12-07), the eight campaign report pages
of I604 to I1018, 641 rated review findings on the 53 pull requests
of campaigns I849, I954, I991, and I1018, and outside sources on
review triage and backlog policy. Issue I1080.

**Requirements:** none. The note measures the issue tracker and the
harness, not the product. The recommendations leave every `SEC*`
control unchanged, and each keeps the zero-defects treatment of real serious defects.

## In short

- **The open count grew by 110 in the last four full weeks**
  (2026-11-09 to 2026-12-06). 284 issues were opened, and 174 were
  closed.
  All V1 milestones together went from 62 to 180 open.
- **Planned scope, filed and split, makes up most of that growth.**
  Planned issues account for +85 of the +110. The planning cut of
  2026-11-10 filed 68 packages that R09-v1-progress-and-quality
  already counted as unfiled, and on 2026-11-30 the issue size rule
  split 21 packages into 58 children. Follow-ups netted +14.
- **Follow-ups and failures still take most of the capacity.** Of the
  133 issues closed as done in those four weeks, 24 (18%) were planned
  work, 57 (43%) were follow-ups, and 18 (14%) were CI or flaky-test
  failures. Planned V1 work closes at about 6 issues a week, with 102
  planned issues open in V1.
- **Each closed work issue brings about 0.84 new ones.** In the same
  window, 108 follow-ups and failures were filed against 105 work
  issues closed as done. 20 of them were closed again unworked, so the
  effective ratio r is 88 / 105 = 0.84. At a ratio of r, finishing a
  backlog of N takes about N / (1 - r) closes, six times N at 0.84.
  R09-v1-progress-and-quality allowed for a one-off growth of 1.0 to
  1.4 times, about r = 0.3.
- **At today's rates V1's open work takes about 40 weeks**, to
  mid-September 2027, before the VM lane and the attended steps that
  R09-v1-progress-and-quality found on the critical path. With the
  recommendations below, the same arithmetic gives 7 to 13 weeks.
- **About 30% of follow-ups are real defects.** A hand sample of 40
  found 12 defects in written code, 10 speculative or pre-code items, 5
  hardening items, 5 harness items, 4 spec wording items, 3 feature
  extensions, and 1 test gap. Of the 124 follow-ups closed as done, 54
  (44%) were closed by a product `fix` or `feat` change.
- **Security review drives most review follow-ups.** 59 of 83 review
  follow-ups since 2026-11-01 cite a security review. The security
  reviewer rates 79% of its findings low, yet a security finding
  becomes an issue almost twice as often as a code finding (13.5%
  against 7.4%), and security follow-ups are the ones most often
  closed unworked (28%).
- **Follow-ups beget follow-ups.** 25 of 93 review and builder
  follow-ups have a follow-up as parent. The longest chain runs five
  generations (I536, I807, I962, I980, and I1005), and its priority
  rose from low to high on the way. The whole chain is in
  V1-M3-network-floor, which reached 2 open on 2026-11-29 and is back
  at 12.
- **The intake causes it, not the reviewers' accuracy.** The rules
  that file issues are broad and run unattended. Some of the rules that
  hold findings back are in the maintainer's memory only: no reviews of
  unwritten code, and the zero-defects rule with its sense of
  "serious". The harness never prunes. Outside practice agrees. About
  three quarters of review findings concern evolvability, AI reviewers
  raise more, and the teams that converge either fix a finding now or
  drop it.

## Method

The coordinating researcher ran five agents in parallel and combined
their outputs. Raw data and scripts are in the session's scratch
directory, not on a kept branch. The numbers below name their
computation, and each step can be redone from `gh`.

| Agent | Measured | Sources |
|---|---|---|
| Backlog | Weekly flow, origin of every issue, follow-up fate, milestone moves and burn-down, campaign linkage, forecast | `gh api graphql`: every issue with labels, milestone, `parent`, body, and timeline events (milestone added or removed, label added, closed with its closer), and every pull request with base, head, `closingIssuesReferences`, and files |
| Reports | Findings per pull request by rating and reviewer, what became of them, follow-ups per campaign | `docs/campaigns/W*.mdx`, the run issues of the eight campaigns, and the reviews and comments of 53 campaign and 22 other pull requests |
| Harness | The rules that file issues or hold findings back, and their conflicts | `AGENTS.md`, `docs/agents/*.md`, `.claude/agents/*.md`, `.claude/skills/*`, `scripts/campaign*.mjs`, and the maintainer's memory notes |
| Earlier notes | What R02 to R12, B543, and B823 to B826 found, and what was applied | `docs/research/`, `docs/briefs/`, `docs/spikes/X00-index.md`, and `git log` |
| Web | Industry practice and measurements | 33 sources, each marked as fetched or seen only in a search result |

Choices behind the numbers:

- **Weeks** are ISO weeks. "The last four weeks" are the full weeks
  `W46` to `W49`, 2026-11-09 to 2026-12-06.
- **Origin** comes from the body. Every issue except Renovate's comes
  from the `lsimons` account, and 640 of 643 carry an `Assisted-by`
  line, so the author can't tell the maintainer's issues from the
  agents'. The agents write a provenance line first ("From the security
  review of #N, F4", "Package M4.1 of docs/implementation-plan.md",
  "Split from #N"), and ordered regular expressions read it.
- **The classes** are planned work (from the plan, a spike, a planning
  day, or a maintainer split), code review follow-ups, security review
  follow-ups, and other follow-ups (from a builder, a spike result, a
  research note, or a decision). The rest are CI or flaky-test
  failures, run bookkeeping, Renovate, the maintainer's own issues
  from use, harness friction, and unknown. A hand check of 20 random
  issues (seed 20261207) agreed on all 20, two of them debatable.
- **Follow-ups** below means the three follow-up classes, 256 issues.
  **Work issues** adds the failures, the harness friction, the unknown,
  and the planned issues. It leaves out run bookkeeping, Renovate, and
  the maintainer's own.
- **The hand sample** of 40 follow-ups (seed 42) was rated by what the
  issue changes if built. Defects misbehave for a user or break a
  `SEC*` control in written code, and speculative items concern code
  that doesn't exist or isn't reachable.
- **A finding** is an `F<k> · [severity ·] must-fix|fold|drop` line in
  a posted review, counted once per pull request, reviewer, and number,
  with the rating it first had. "Fixed" means a later round says so,
  and a pull request approved in round 1 doesn't record what became of
  its `fold` findings, so the fixed count is a lower bound.
- **Linked follow-ups** of a campaign are issues created after its
  start. Each has one of its issues as parent, or names one of its
  pull requests, the campaign, or the train in its opening lines.

## Results

### Inflow and outflow

Issues opened and closed per week, from the backlog agent's
`weekly.csv`. The last row holds one day.

| Week ends | Opened | Closed: done / not planned / duplicate | Net | Open at end |
|---|---|---|---|---|
| 2026-10-04 | 59 | 6 / 0 / 0 | +53 | 53 |
| 2026-10-11 | 78 | 48 / 1 / 0 | +29 | 82 |
| 2026-10-18 | 84 | 61 / 26 / 0 | -3 | 79 |
| 2026-10-25 | 16 | 22 / 0 / 0 | -6 | 73 |
| 2026-11-01 | 77 | 43 / 0 / 0 | +34 | 107 |
| 2026-11-08 | 40 | 31 / 2 / 0 | +7 | 114 |
| 2026-11-15 | 102 | 31 / 7 / 5 | +59 | 173 |
| 2026-11-22 | 4 | 1 / 0 / 0 | +3 | 176 |
| 2026-11-29 | 48 | 54 / 2 / 0 | -8 | 168 |
| 2026-12-06 | 130 | 47 / 27 / 0 | +56 | 224 |
| 2026-12-07 | 5 | 7 / 0 / 0 | -2 | 222 |

Over the last four weeks the open count grew by 27.5 a week, and over
the last eight by 17.8. The table shows two one-off sweeps. On
2026-10-16 the close of V1-M1-spikes-closed closed 26 follow-ups as
not planned. On 2026-11-30 the 21 parents of the split closed as not
planned while their 58 children opened. Without the split, the last
full week nets about +19 instead of +56.

By origin, over the last four weeks:

| Origin | Opened | Closed done | Closed unworked | Net |
|---|---|---|---|---|
| Planned | 130 | 24 | 21 | +85 |
| Follow-ups (code, security, other) | 88 | 57 | 17 | +14 |
| CI and flaky-test failures | 20 | 18 | 3 | -1 |
| Renovate, the maintainer's own, run bookkeeping, harness friction, unknown | 46 | 34 | 0 | +12 |

The maintainer's impression and the open count measure different
things, and both are right. Follow-ups and failures, 108 in four
weeks, arrive about as fast as work issues close, 105. The open count
grows through planned scope that was already known, then filed and
split into smaller issues. R09-v1-progress-and-quality warned that
splits like these inflate issue counts against work units.

### What the capacity goes to

The 133 issues closed as done in the last four weeks were 24 planned
issues, 31 other follow-ups, 15 code review follow-ups, 11 security
review follow-ups, 18 failures, 11 Renovate updates, 10 of the
maintainer's own, 7 run issues, and 6 others. Campaigns show the
same split. Of the 75 issues the pull requests of I720 to I1018
closed, 32 (43%) were follow-ups, 14 to 17 were failures, and about 15
were planned milestone work (reports agent). In I792, 10 of 12 closed
issues were follow-ups of I720.

The order of work explains part of this. A wave picks the current
milestone first, then by `priority:` label (`docs/agents/planning.md`,
"Where work comes from"), and the zero-defects rule files a defect at
`priority: high` in the current milestone. A defect found while
building V1-M3-network-floor goes to the front of the milestone that
is closest to done.

### The generation ratio

Call r the number of new follow-ups and failures that end up worked
per work issue closed. Over the last four weeks, 108 follow-ups and
failures were filed, 20 were closed unworked, and 105 work issues were
closed as done, so r = 88 / 105 = 0.84. Counting the harness friction
and the unknown issues as well gives 0.91. Leaving out the failures
gives 0.68.

The campaigns give a direct measure. Over the nine campaigns, 90 pull
requests closed 87 issues, and 77 follow-ups linked to them were
filed, 0.89 per issue closed (1.3 counting everything filed in the
campaign windows). The 15 attended runs linked 26 follow-ups to 58
closed issues, 0.45. The campaign report pages agree, at 70 follow-ups
on 88 pull requests (0.80), plus 7 filed in one batch on 2026-12-06
from their unresolved lists (I1041 to I1047).

When each closed issue brings r new ones, a backlog of N takes about
N / (1 - r) closes to empty, and at r ≥ 1 it never empties. At 0.84
that is 6.3 times N. R09-v1-progress-and-quality grew the remaining
work by a factor of 1.0 to 1.4 for follow-ups, and measured "about one
bug or follow-up for every two items closed" over October (B543 says
the same). A ratio of 0.5 doubles the work, and the measured 0.84
multiplies it by six. Here this note disagrees with R09 most. The
growth is a feedback loop on every closed issue, it isn't a one-off
margin on the plan, and the loop has grown since October.

### What follow-ups turn out to be

Of the 256 follow-ups, 124 (48%) are closed as done, 41 (16%) as not
planned, 2 as duplicates, and 89 (35%) are open. Code review
follow-ups were closed as not planned 8 times in 48, security review
follow-ups 18 times in 64 (28%), and other follow-ups 15 times in 144.
The median follow-up closed in 3.9 days, the median open one is 32
days old, and 40 of the 89 open ones have no priority. Agents never
moved one from a V1 milestone to `post-V1`, and 31 moved to a later
V1 milestone. Follow-ups collect in V1-M6-release-gate,
V1-M8-hardening, and V1-M9-harness instead of leaving V1.

A pull request that changed product code closed 56 of the 124 done
follow-ups, and 54 of those were `fix` or `feat` changes. Docs or
specs alone closed 31, the harness alone 19, and tests alone 5. 13
closed without a pull request. For comparison, 78 of 124 done planned
issues closed with a product change.

The hand sample of 40 follow-ups:

| Class | n | Examples |
|---|---|---|
| Defect in written code | 12 | I374 (SEC08-proj-isolation, `core.worktree`), I541 (unbounded audit queue, SEC13-bounded-resources), I577 (a fuzz case wrote outside the project set), I568, I997, I345, I174 |
| Speculative or pre-code design | 10 | I73, I74, I76, I145, I154, I185, I190, I445, I624, I862 |
| Hardening | 5 | I124, I429, I983, I1043, I1075 |
| Harness or process | 5 | I120, I333, I544, I723, I818 |
| Spec or docs wording | 4 | I181, I183, I571, I800 |
| Feature or scope extension | 3 | I131, I213, I863 |
| Test gap | 1 | I548 |

The defects cluster after 2026-11-01, in written code. The speculative
items cluster in the spike weeks of October. The sample has nits and
duplicates at zero, because the existing rules already keep those
out. What gets in is plausible work that a reader agrees with and that
isn't a defect.

### Findings per pull request, and which become issues

On the 53 pull requests of I849, I954, I991, and I1018:

| | Findings | `must-fix` | `fold` | `drop` | Became an issue |
|---|---|---|---|---|---|
| Code review | 367 | 38 | 168 | 161 | 27 (7.4%) |
| Security review | 274 | 38 | 184 | 52 | 37 (13.5%) |
| Both | 641 | 76 (12%) | 352 (55%) | 213 (33%) | 64 (10%) |

That is 12.1 findings per pull request, 1.58 code rounds, and 1.55
security rounds on the 42 pull requests that had a security review.
The security reviewer rated 79% of its findings low, 16% medium, and
1% high. The 64 findings that became issues went into 30 issues. By
rating, 9 of 76 `must-fix`, 50 of 352 `fold`, and 5 of 213 `drop`
findings became issues.

Of the 352 `fold` findings, 130 (37%) were fixed in the pull request,
50 (14%) became issues, 30 (9%) were named only in the pull request
body, and 9 were marked deferred. 133 (38%) have no recorded outcome,
nearly all on pull requests approved in the first round. The campaign
reports' "not resolved" lists hold that last group, and later batches
file from it.

These figures are close to R11-review-overlap's: 12.1 findings per
pull request against its 347 on 25 (13.9), and a `fold` share of 55%
against about 62% in its rating table.

### How follow-ups chain

25 of the 93 review and builder follow-ups have a follow-up as parent.
The chains come from reviewing the fix of a hardening finding, and the
review shows the next case of the same class:

- Stream bounds in `wb-proxyd`: I536, I807, I962, I980, and I1005. The
  priority went low, medium, high, and high. I1005 is open in
  V1-M3-network-floor.
- Audit records that reach only the daemon log: I730, I805, I866,
  I1042, I1075, and I1032. A second chain runs I983, I1015, and I1072.
- Request overrides: I858 led to I876, I877, and I878, and I881
  records that one security review turned one decided refusal into
  three more proposals. The maintainer replaced them with the research
  issue I880, and the three closed as not planned.
- The wildcard budget at the 65,535-name wire limit: I630, I796, I809,
  and I1001, a class the maintainer has called the wrong risk.

PR966 ran out of rounds with 21 `must-fix` findings and filed 6
issues, and PR872 filed 5. Pull requests that only fix tests file
almost none.

At least 11 of the 83 review follow-ups since 2026-11-01 say outright
that the code isn't reachable or written yet ("nothing calls the
policy engine yet", "no caller until" a named issue is built). Among them are I737, I741,
I859, I876 to I878, I990, I1023, I1041, and I1042. The maintainer
asked on I512 not to review unwritten code, and I830, which puts that
in the harness, is still open.

### Milestones

Open issues per V1 milestone at each week's end, replayed from the
milestone events:

| Milestone | 11-01 | 11-08 | 11-15 | 11-22 | 11-29 | 12-06 |
|---|---|---|---|---|---|---|
| V1-M3-network-floor | 24 | 12 | 12 | 12 | 2 | 12 |
| V1-M4-claude-end-to-end | 18 | 17 | 49 | 49 | 46 | 52 |
| V1-M5-approvals | 4 | 4 | 4 | 4 | 4 | 7 |
| V1-M6-release-gate | 23 | 23 | 20 | 20 | 20 | 25 |
| V1-M7-image-build | 9 | 6 | 47 | 47 | 43 | 46 |
| V1-M8-hardening | | | 5 | 5 | 4 | 10 |
| V1-M9-harness | | | | | | 17 |
| V1-M10-named-images | | | | | | 11 |

V1-M3-network-floor has taken 126 issues in all: 47 planned, 47
follow-ups, and 24 failures. It came within 2 of closing on
2026-11-29. Then the split of I512, new follow-ups, and flaky tests put
it back to 12. V1-M4-claude-end-to-end and V1-M7-image-build grew
through the planning cut and the split. V1-M5-approvals,
V1-M6-release-gate, and V1-M8-hardening haven't closed an issue, and
40% or more of their issues are follow-ups. At the last four weeks'
net rates, every V1 milestone keeps growing.

## The harness rules

The harness agent listed each rule that files issues and each rule
that holds findings back. The ones that matter here follow.

**Rules that file:**

- `working.md`, "Follow-ups": a follow-up gets its own issue for a
  contract change, work in another component, a move of where a `SEC*`
  control is enforced, work on a VM or the maintainer's Mac, a
  maintainer decision, or more than about 300 lines. The issue is
  filed `needs-triage` with a parent. It gets neither milestone nor
  gate.
- `builder.md` and `spike-builder.md` file what their list names, and
  `wave-lead.md` step 7 lists each unfixed finding "with the issue you
  filed for it or `left`". `orchestration.md` adds that no follow-up
  may wait in a transcript. These run unattended in campaigns.
- `security-reviewer.md` says "The coordinator files them". The text
  reads as if every security finding is filed, and the code reviewer's
  line "The rest never become issues" has no counterpart there.
- `planning.md`, "Defect or hardening", says "A control the spec names
  but the code doesn't enforce yet counts as a defect, and so does a
  failing or flaky test. Defects stay in the milestone that found
  them."
- The zero-defects rule is in the maintainer's memory only. A serious
  defect in written code gets `priority: high`, the current milestone,
  and `ready-for-agent`, skipping triage. Campaign I991's report cites
  it for I1005.
- `spec-draft` files an issue per open point without a cap. Briefs file
  one per open point after a decision.

**Rules that hold back:**

- Scope (PR845). The builder takes out work beyond the issue as the
  maintainer wrote it and names it, and reviewers skip it.
- Ratings. A finding is `must-fix`, `fold`, or `drop`, and a `fold`
  goes "into the component's next issue". The security reviewer adds a
  severity.
- Rounds. A spec pull request gets one review round, and any pull
  request at most two revision rounds.
- Memory only. Findings about unwritten code are rated `drop`,
  findings in unfinished net code are ordinary findings, and
  wildcard-limit findings go to `post-V1`.
- The code reviewer runs the `code-review` skill at `medium` with the
  default finding cap. The security reviewer has no cap.
- A run picks only issues numbered below its own run issue, so a
  campaign doesn't work on its own follow-ups.

**Where they conflict:**

- The harness never defines "serious", and the "Defect or hardening"
  rule makes a defect of any control the spec names that code doesn't
  enforce yet. With the zero-defects rule, that puts planned, not yet built
  enforcement at `priority: high` in the current milestone.
- A `fold` goes into "the component's next issue", but no step moves
  it there. I1046 says "No such issue came." A `fold` is either lost
  or filed later in a batch.
- The filing criteria fit most security findings in a multi-process
  design. A stream-bound finding in `wb-proxyd`, raised on a `wb-hostd`
  change, both belongs to another component and moves where a `SEC*`
  control is enforced.
- No agent file or step names who triages `needs-triage` issues, or
  when. 19 open issues have the label. No rule closes or ages out an
  issue, and no rule says when one moves to `post-V1`.
- `issue-tracker.md` leaves a `needs-triage` issue to the
  maintainer, where `planning.md` lets agents triage routine
  ones.

## Outside practice

The web agent found 33 sources. Those marked *fetched* were read in
full, the rest only through a search result or a summary.

**What review finds.** About three quarters of code review findings
don't change visible behavior. Mäntylä and Lassenius found 71% to 77%
evolvability findings (IEEE TSE 2009,
<https://aaltodoc.aalto.fi/server/api/core/bitstreams/cab054e8-0c06-47ab-8754-54bb09a0a6d3/content>),
Beller and others found 75% in open source (MSR 2014,
<http://sback.it/publications/msr2014.pdf>), and Bacchelli and Bird
found 14% of 570 comments about defects at Microsoft (ICSE 2013,
<https://www.microsoft.com/en-us/research/wp-content/uploads/2016/02/ICSE202013-codereview.pdf>).
At Google more than 80% of changes need at most one round of comments
(Sadowski and others, ICSE-SEIP 2018,
<https://sback.it/publications/icse2018seip.pdf>). Porter and others
found two inspectors as good as four, and a second inspection session
added time and found no more defects (IEEE TSE 1997,
<https://users.ece.utexas.edu/~perry/education/SE-Intro/porter-tse23.pdf>).
Our measurement fits, with 12% of findings rated `must-fix` and 30% of
the sampled follow-ups defects.

**AI reviewers raise more, and fewer of their comments lead to a
change.** Developers rated 54% of the comments of Google's
AutoCommenter useful, and 66% once it stopped posting one class of
comments that nobody could act on, against a target of 80% (*fetched*,
<https://arxiv.org/html/2405.13565v1>). An industrial LLM review bot
had 21% of its comments marked "won't fix"
(<https://arxiv.org/pdf/2412.18531>). Across 22,000 comments from 16
tools on GitHub, 0.9% to 19% of valid AI comments led to a code change,
against 60% of human ones (<https://arxiv.org/abs/2508.18771>, the
study size *fetched*, the rates from a summary). Two 2026 studies
found that LLM reviewers reject correct code far more often than they
miss a bug (*fetched*, <https://arxiv.org/abs/2603.00539>, and
<https://arxiv.org/pdf/2611.21678>). Cursor reports that raising its
reviewer's effort found 35% more issues at the same resolution rate
(vendor posts, <https://cursor.com/blog/may-2026-bugbot-changes>). More
recall means more findings.

**Agent authors and agent reviewers don't converge on their own.** The
Claude Code team writes that "an agent author and an agent reviewer
can keep each other busy indefinitely", and that about 59% of repeated
flags were on code older than the reviewer's first pass. They cap
review at three rounds and re-review only the new diff after the first
passes. A posted finding is never repeated, each finding is tagged
Important, Nit, or Pre-existing, and an A/B test led them to drop
style-only findings. Passes after one round went from 65% to 78%, and
the mean reviews to pass from 2.08 to 1.32 (*fetched*,
<https://claude.dev/blog/solving-code-review-at-anthropic/>). A team
whose agents filed an issue for anything a pull request didn't fully
address opened 449 issues against 657 merged pull requests in 30 days.
It triaged 300 of them and found "three quarters of what we had filed
wasn't work at all". Its reviewing agent now hands each follow-up to a
subagent that fixes it at once, and the tracker holds only decisions
and research (*fetched*,
<https://allen.hutchison.org/2026/08/25/the-backlog-was-a-coping-mechanism/>).

**Severity labels decide what blocks.** Google's guide marks comments
`Nit:`, `Optional`, and `FYI`, and warns that without labels an author
treats every comment as required (*fetched*,
<https://google.github.io/eng-practices/review/reviewer/comments.html>).
Conventional Comments marks each one blocking or non-blocking
(*fetched*, <https://conventionalcomments.org/>). Microsoft's security
bug bar sets the levels that block a release once, and they are "never
relaxed" (<https://learn.microsoft.com/en-us/security/engineering/security-bug-bar-sample>).

**Fix it or drop it.** Under Linear's policy a bug is fixed within a
deadline or marked won't-fix, and none waits in a backlog
(<https://linear.app/now/zero-bugs-policy>). Spolsky's test asks to fix
bugs before writing new code (*fetched*,
<https://www.joelonsoftware.com/2000/08/09/the-joel-test-12-steps-to-better-code/>).
Shape Up does without a backlog. An idea not chosen is dropped, and
important ideas come back on their own (*fetched*,
<https://basecamp.com/shapeup/2.1-chapter-07>). Closing stale issues
by bot has costs. Projects that adopted a stale bot closed more pull
requests but lost contributors (Khatoonabadi and others, TOSEM 2023,
<https://arxiv.org/abs/2305.18150>), and a bulk close grows back when
intake doesn't change
(<https://www.keypup.io/blog/backlog-bankruptcy-zombie-tickets-jira-backlog-growth/>).
By Little's law, a queue that takes in work faster than it
finishes work grows without bound, which is why Kanban limits work in
progress (<https://getnave.com/blog/kanban-littles-law/>).

The search didn't find a source that uses a "finding budget" per
change.
The closest are the three-round cap above and the SRE error budget,
which stops releases when spent but always lets security fixes through
(<https://sre.google/workbook/implementing-slos/>).

## Causes, ranked by their share of the effect

The effect is the time to finish V1, set by the generation ratio and
the share of capacity it takes. The shares below are estimates from
the numbers above, and they overlap.

1. **The intake files plausible work that isn't a defect, about half
   of r.** 70% of the sampled follow-ups aren't defects, and the
   filing criteria fit most security findings. Without the non-defect
   filings, r falls from 0.84 to about 0.48.
2. **A `fold` has no carrier, about a sixth of r.** 38% of `fold`
   findings have no recorded outcome, and end-of-campaign batches such
   as I1041 to I1047 file what's left of them.
3. **Reviews of fixes chain, about a quarter of the follow-ups.** 25 of
   93 have a follow-up parent, all in classes where a second review
   finds more: bounds, audit coverage, and override forms.
4. **The defect definition and the zero-defects rule pull
   non-defects to the front.** "A control the spec names but the code
   doesn't enforce yet" covers planned work. The zero-defects rule
   isn't written where the agents read it, and each agent judges
   "serious" itself. This doesn't add issues. It gives follow-ups
   priority over planned work, which got 18% of the capacity.
5. **Findings about unwritten or unreachable code, at least 11 of 83
   review follow-ups.** The rule against them lives only in memory and
   in the open I830.
6. **Failures, 20 in four weeks.** These are defects by the harness's
   own rule and should remain defects. Of the 21 failures closed, 3
   were duplicates.
7. **Counting by issue instead of by scope.** The planning cut and the
   split grew the open count by about 85 without new scope. That is
   the largest share of the open count's growth and none of the time
   to V1, but it hides the real trend from the maintainer.

The reviewers' accuracy isn't on the list. R11-review-overlap,
B824-security-review-model, and B825-review-lanes found the two
reviewers' `must-fix` findings right in the large majority, and the
decisions on I824 and I825 keep both reviewers. The trouble is what
happens to everything below `must-fix`.

## How long the open work takes

A simple model has a capacity of W work issues closed a week, an open
V1 backlog of N work issues, and r new ones worked per issue closed.
V1's open work empties after N / (W (1 - r)) weeks.

The assumptions:

- W = 26.25, the last four weeks' 105 work issues closed as done. The
  span held a quiet week (2026-11-16 to 2026-11-22).
- N = 170, the 175 open V1 issues without Renovate's 5.
- The requirements are stable, so planned scope doesn't grow.
- The model leaves out the VM lane and the attended steps, which
  R09-v1-progress-and-quality found on the critical path. Each date is
  the earliest the backlog allows, not a release forecast.
- Planned issues bring more follow-ups than follow-ups do, so r may
  rise as the security code of V1-M5-approvals and V1-M6-release-gate
  is written.

| Scenario | N | W | r | Weeks | Ends about |
|---|---|---|---|---|---|
| Today | 170 | 26.25 | 0.84 | 40 | mid-September 2027 |
| Today, failures left out | 170 | 26.25 | 0.68 | 20 | late April 2027 |
| Intake test (recommendations 1 to 4) | 170 | 26.25 | 0.48 | 12.5 | early March 2027 |
| Intake test and the prune (5) | 130 | 26.25 | 0.48 | 9.5 | mid-February 2027 |
| All recommendations | 130 | 28.9 | 0.35 | 7 | late January 2027 |

The scenarios rest on these estimates:

- **Intake test.** Follow-ups filed drop to about 40% of today's, the
  sampled defects plus decisions and a margin, from 88 to about 35 in
  four weeks. Failures remain at 20, and about 5 issues close
  unworked, so r = (35 + 20 - 5) / 105 = 0.48.
- **The prune.** By the sample's shares, about 68% of the 60 open V1
  follow-ups fail the test, so about 40 close or move to `post-V1`.
- **All recommendations.** Shorter review chains and the rule on
  capacity take r to about 0.35. Fewer rounds give back about 10% of the
  capacity. Fix rounds were 34% of builder cost in
  R03-fix-rounds-compaction, and a later security round came to 2.97
  dollars in R10-campaign-efficiency.

At r = 1 the backlog never empties, and today's r with harness
friction counted is 0.91. Near 0.84, each 0.1 off r saves more than a
third of the remaining time.

## Recommendations

Ranked by their effect on r and on the capacity left for planned work,
then by risk. Each changes a harness file and goes to `main` between
campaigns (`campaigns.md`, "What may ride the train"). None changes a
`SEC*` control, a reviewer's model or effort, or the `must-fix` rule.

### 1. One intake test for a follow-up issue

In `docs/agents/working.md`, "Follow-ups", replace the list of reasons
to file with one test. A follow-up becomes an issue only in these
cases:

- **A defect in written, reachable code**, with a concrete failure
  scenario: an input or a state, and what goes wrong. It gets the
  zero-defects treatment of recommendation 2.
- **A decision the maintainer has to make.** It gets
  `ready-for-human`, as today.
- **Work a merged spec or decision requires that no issue covers.** It
  goes into the milestone whose exit criterion needs it.

The builder fixes anything else in the pull request when the fix is
cheap. Otherwise the finding is dropped and listed in the pull request
body under a "Not filed" heading, and the campaign report collects
those lists. The other reasons on today's list (a contract, another
component, where a `SEC*` control is enforced, a VM, or more than 300
lines) say how to build a change. They don't say whether it's needed,
and they no longer file an issue by themselves. A `fold` doesn't go
into "the component's next issue". The builder fixes it now, or the
finding is dropped.

`code-reviewer.md` and `security-reviewer.md` name, for each `fold`,
whether it passes the test. `wave-lead.md` step 7 and `builder.md`
file only what passes. `security-reviewer.md` gets the code reviewer's
line "The rest never become issues".

- **Expected effect:** follow-ups filed fall to about 40% of today's,
  and r from 0.84 to about 0.48.
- **Risk:** a hardening idea is lost. The "Not filed" lists keep each
  one findable, and recommendation 6 harvests them at milestone close.
  A dropped finding that turns out to be a defect shows up as an
  escaped defect ("What would prove this wrong").
- **`SEC*` invariants:** a weakened `SEC*` control or a check that
  fails open remains `must-fix` in the pull request
  (`security-reviewer.md`), and the test files every defect.
- **Measure:** follow-ups filed per issue closed, per campaign, in the
  report's health line. The target is 0.3 or less, failures not
  counted.

### 2. Write down the zero-defects rule and what "serious" means

Move the zero-defects rule from the maintainer's memory into
`docs/agents/planning.md`, "Defect or hardening", and define its terms
there:

- **A defect** is written, reachable code that breaks its spec, a
  requirement, or a `SEC*` control, or a failing or flaky test.
- **A control the spec names and code doesn't enforce yet is planned
  work.** It belongs to the issue that builds it, and the review of
  that issue checks it. Code that claims to enforce a control and
  doesn't is a defect.
- **A serious defect** is one a reviewer rates `must-fix`: wrong
  behavior, a control that fails open, a broken `SEC*` control, or
  lost data. It gets `priority: high`, the current milestone, and
  `ready-for-agent`, as the rule says today.
- **Other defects** get the milestone that found them and a normal
  priority.

- **Expected effect:** the serious defects are the follow-ups at the
  front of the queue, and planned work gets the rest. The planned
  share of closes should rise from 18% toward half.
- **Risk:** a reviewer rates a serious defect lower. Today's `must-fix`
  definitions remain, and the security reviewer remains on Fable at
  high (B824-security-review-model).
- **`SEC*` invariants:** unchanged. Every serious defect is still fixed
  first.
- **Measure:** the share of done closes that are planned work, per
  campaign. The target is at least 50%.

### 3. A severity floor for filing security findings

In `security-reviewer.md`, a finding rated low becomes a `drop`, or a
`fold` fixed in the pull request, and never an issue of its own, unless
recommendation 2 makes it a defect. A finding about code that doesn't
exist or isn't reachable yet is a `drop`, or a note on the issue that
builds that code. This covers the part of I830 about reviews of
unwritten code.

- **Expected effect:** the security reviewer rates 79% of its findings
  low, and its follow-ups (59 of 83) fall the most.
- **Risk:** low findings add up to a real weakness. The
  security review of `main` at milestone close (recommendation 6) looks
  at the whole.
- **`SEC*` invariants:** a weakened control is `must-fix` whatever its
  severity, so this doesn't touch a control.
- **Measure:** security follow-ups filed per security review, and
  their share closed as not planned, now 28%.

### 4. Reviews converge

In `orchestration.md` and both reviewer files:

- A later round reviews the fix round's diff. It raises a new finding
  on code the first round saw only when the finding is `must-fix`, as
  the Claude Code team does.
- A finding never repeats one already posted on the same pull request.
- A review of a pull request that fixes a follow-up files no follow-up
  of the same class, unless recommendation 2 makes it a defect. This
  ends chains like I536 to I1005. The next case of the same class goes
  on the "Not filed" list.

- **Expected effect:** fewer rounds (1.58 code and 1.55 security
  today), and about a quarter fewer follow-ups, the chained ones.
- **Risk:** a later round misses a defect in old code. The first round
  still reads the whole change, and a defect found anywhere is still
  filed.
- **Measure:** rounds per pull request, and the share of follow-ups
  whose parent is a follow-up, now 25 of 93.

### 5. Prune the open follow-ups once

Triage the 89 open follow-ups against the test of recommendation 1.
Keep defects and decisions. Close the rest as not planned with a
`Triage (YYYY-MM-DD):` comment that names R13-backlog-convergence, or
move them to `post-V1` when the next version may want them. The
maintainer reviews the list before anything closes, because bulk
closes are hard to undo.

- **Expected effect:** about 40 of the 60 open V1 follow-ups leave V1,
  by the sample's shares.
- **Risk:** closing real work. The sample found 30% defects, and those
  remain open. A closed issue can still be found and reopened, and an
  idea that matters comes back (Shape Up).
- **Measure:** the open V1 count and its make-up before the prune and
  after it.

### 6. Harvest hardening at milestone close, with a cap

`orchestration.md`, "Later", already plans a harness review at each
milestone close that files at most five issues. Make it active. Add a
security review of `main` for the milestone's components that reads
the milestone's "Not filed" lists and files at most five hardening
issues into V1-M8-hardening or `post-V1`, each with a reason. Give one
named step at the end of each campaign the triage of `needs-triage`
issues, and make `issue-tracker.md` agree with `planning.md` on who
may triage.

- **Expected effect:** hardening gets a fixed budget instead of an
  open stream, and the `needs-triage` queue (19 now) empties each
  campaign.
- **Risk:** to the controls, none. It adds one review per milestone.
- **Measure:** hardening issues filed per milestone (at most five),
  and `needs-triage` issues older than one campaign (target zero).

### 7. Count V1 by planned scope

Report V1's progress and the backlog in the campaign reports and the
milestone check by planned item, each split counted once, with the
follow-up and failure counts beside it. Repeat this note's measurement
at each milestone close, through I544.

- **Expected effect:** on r, none. The maintainer sees the trend that
  matters instead of one that splits inflate.
- **Measure:** each campaign's report shows r, the planned share of
  closes, and the open planned items.

### Not recommended

- **A hard cap on follow-ups per campaign.** A cap that stops filing
  stops filing defects too, and the zero-defects rule forbids that.
  The target of recommendation 1 is a measure, and filing a defect
  never waits on it.
- **Closing stale issues by bot.** The open follow-ups are a month old
  at the median, and stale bots cost contributors and leave the intake
  unchanged. The prune of recommendation 5 happens once, after review.
- **Fewer reviewers or a cheaper security reviewer.** The decisions on
  I824 and I825 hold. The trouble is filing, and finding works.
- **A lower effort or finding cap for the code reviewer.** The `drop`
  rating already holds back nits. 5 of 213 `drop` findings became
  issues.

## How real defects still get caught

- Both reviewers remain on every pull request that has them today, at
  today's model and effort. `must-fix` blocks the merge as today. In
  the sample, `must-fix` findings were nearly always fixed in the pull
  request (37 of 38 security ones), and 9 of 76 became issues when a
  pull request ran out of rounds or the finding was out of its scope.
- Every defect in written code is still filed, and serious ones go to
  the front at `priority: high`.
- Failing and flaky tests remain defects.
- Fuzz targets, the conformance cases, and the mutation testing of
  V1-M8-hardening are unchanged.
- The milestone-close security review of `main` reads the whole of
  what each pull request's review saw in part.

## What would prove this wrong

- **Escaped defects rise.** An escaped defect is one found later in
  written code that a "Not filed" list had named. More than about 1 in
  10 "Not filed" items turning out to be defects means the test is too
  tight.
- **r remains above 0.5** after two campaigns under the new rules. Then
  the cause is elsewhere, in failures, in builders' finds, or in
  planned work cut too coarse.
- **The planned share of closes remains under 40%.** Then the order of
  work holds planned work back, more than the intake does.
- **The defect share of new follow-ups remains near 30%.** The test
  should raise it to most of them.

## Limits

- Four weeks of flow set r, one of them nearly empty. The campaign
  linkage (0.89 over nine campaigns) agrees, but r can move with the
  kind of work.
- The origin rests on the agents' provenance line. 41 follow-ups have
  only a parent, which is weak evidence.
- A pull request approved in round 1 doesn't record what became of its
  `fold` findings, so "fixed in the pull request" is a lower bound.
- One agent rated the hand sample of 40 issues. The maintainer might
  rate some hardening items as defects.
- The forecast model is linear and leaves out the critical path of
  R09-v1-progress-and-quality, so it compares scenarios without dating
  the release.
- Some outside sources are from 2026 and were read through one
  agent's fetch, without a second check.

## Against earlier notes

- **R09-v1-progress-and-quality.** This note agrees that issue counts
  mislead and that follow-ups are about half the inflow. It disagrees
  on the model. The growth is a ratio on every close, measured at
  0.84, where R09 used a one-off factor of up to 1.4, and R09's "one
  for every two closed" is out of date.
- **R10-campaign-efficiency.** By its cost per pull request, each
  follow-up issue costs at least 8.80 dollars in a campaign. This note
  doesn't revisit its wave recommendations.
- **R11-review-overlap.** This note agrees on the findings per pull
  request and the `fold` share, and on deferred `fold` findings as a
  source of issues. R11's estimate of about 100 missed acted-on
  findings is the pool that further review keeps drawing from. This
  note treats that pool as something to stop filing, not a backlog to
  work off.
- **R12-model-fit-by-role.** Its 10 dollars for a defect that reaches
  the train is the cost the intake test risks. The 8.80 dollars of R10
  for each follow-up filed is the cost it saves.
- **B824-security-review-model and B825-review-lanes.** This note
  agrees that the reviewers remain as they are. B824's cheaper setups
  wrote half as many `fold` findings, a sign that the `fold` volume
  follows the reviewer's thoroughness more than the code's state.

## Proposed issues

All in V1-M9-harness, under I1080, filed once the maintainer agrees.

- `harness: one intake test for follow-up issues, and a fold is fixed
  or dropped` (recommendation 1).
- `harness: write down the zero-defects rule and the defect definition
  in planning.md` (recommendation 2).
- `harness: low security findings aren't filed, and findings on
  unwritten code are dropped` (recommendation 3, with the open part of
  I830).
- `harness: later review rounds read the fix diff, and fix reviews
  don't chain` (recommendation 4).
- `triage: prune the open follow-ups against the intake test`
  (recommendation 5, a list for the maintainer first).
- `harness: the milestone-close review files at most five hardening
  issues, and a campaign ends with triage` (recommendation 6).
- `campaign: report r, the planned share, and the open planned items`
  (recommendation 7).

**Status:** Measured 2026-12-07 over 643 issues, 437 pull requests, and campaigns I604 to I1018, at `191b826d`. Each closed work issue brings about 0.84 new ones, so V1's open work takes about 40 weeks at today's rates. Recommends one intake test for follow-ups, a written zero-defects rule, a severity floor for filing, converging reviews, a one-off prune, and a capped hardening harvest, for 7 to 13 weeks. Development stopped on 2026-12-08 before the recommendations were decided or applied (B1080-backlog-convergence, R14-retrospective).
