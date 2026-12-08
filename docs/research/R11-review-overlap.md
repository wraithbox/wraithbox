# R11 - Overlap of the code and security reviews

**Purpose:** How much the code review and the security review of one
pull request overlap, what each catches that the other misses, and
which review lanes follow from that. Measured over every reviewed pull
request of campaigns I604, I622, I720 and I792: 34 pull requests and
93 posted reviews, from 2026-11-08 to 2026-11-29. The code was read at
each finding's head commit. The base is `main` at `97fdeb34` and the
train of I792 at `7c6a7f2c`. Issue I818, parent I816. The data and the
scripts are on the kept branch `data/818-review-findings`.

**Requirements:** none. This note is about the agent harness, not the
product. Its recommendations change `.claude/agents/` and
`docs/agents/`, which a maintainer decision covers, and leave every
`SEC*` control unchanged.

## Summary

- **Overlap.** On the 25 pull requests with both reviews, the two
  reviewers posted 347 findings, and 54 pairs are the same defect. Of
  the acted-on findings (rated `must-fix` or `fold`, then fixed or
  deferred), the code reviewer had 107 and the security reviewer 122,
  and 44 are shared: 185 defects seen.
- **Must-fix defects.** 25 defects of `must-fix` weight on those pull
  requests, and one more on a pull request with only a code review.
  Both reviewers found 13. The code reviewer alone found 7, five of
  them specs or documents the change left behind, and the security
  reviewer alone 5, all fail-closed, audit or control defects. Of the 13 shared, both rated
  `must-fix` in 3.
- **What both missed.** A capture-recapture estimate puts the defects
  of `must-fix` weight at about 28, so 2 or 3 were missed, and the
  acted-on ones at about 290, so about 100 were missed. The second
  figure is weak. The defects known to have passed both reviews are
  flaky tests that CI found later, 3 of them.
- **Where code findings come from.** The `code-review` skill's fork ran
  in each of the 37 code reviewer agents' transcripts and returned a
  result every time. 59 to 82% of
  the posted code findings, and 17 of its 20 `must-fix` findings, are
  at a location the fork also reported.
- **Cost.** A security review cost a median of 648k input-equivalent
  tokens and 12 minutes per pull request, and a code review 308k and
  6 minutes, its fork included.
- **Lanes.** The data splits into specs and evidence, boundaries and
  fail-closed, correctness and concurrency, and tests. Rules and links
  are a fifth, mechanical one. A synthesis step merges the duplicates
  and settles the rating.

## Method

- **Reviews.** The pull requests come from the ledgers in
  `.scratch/campaign/<n>/` and the train PR lists. `gh api` read every
  review and review comment of each pull request. A review is a code
  review or a security review by its first line (`Code review, round
  <k>`, `Security review, round <k>`). `bin/list_reviews.py` lists 93:
  54 code reviews and 39 security reviews. The 54 include the code
  rounds 3 and 4 of PR740, which were posted as comments on the pull request,
  not as reviews, and I604's findings in numbered lists count as
  findings. R12-model-fit-by-role counts the same 54 code and 39
  security reviews. R10-campaign-efficiency counts 41 security
  reviews, as it counts PR626's security round 3, posted twice, twice,
  and it adds PR740 `F12` by hand, so it also counts 6 code `must-fix`
  findings in I720. The code reviewer ran on Opus 5.5. The security
  reviewer ran on Fable 5.1 in I604 and I622, on Fable 5.2 in I720 and
  I792. PR747's round 2 security review names Opus 5.5, but its
  transcript shows Fable 5.2.
- **Findings.** `bin/parse_findings.py` cut each review into findings
  by their header, `F<k> · <rating> · <file:line>` for code and
  `F<k> · <severity> · <rating> · <file:line>` for security, and the
  numbered lists of I604. Each finding has its pull request, round,
  head, reviewer, number, rating, severity and location. Numbering
  slips were fixed by hand: PR619's round 2 restarted at `F1` and
  became `F11` and `F12`, and PR747's untitled round 3 `F1` became
  `F6` (`bin/join.py`).
- **Annotation.** One line per finding in `annot.txt` gives its class,
  its outcome and its fix commit, read from the next review's "Earlier
  findings" lines, the fix commits and the deferred issues. The classes
  are `fail-closed`, `guest-input`, `audit`, `sec-control`,
  `correctness`, `concurrency`, `flaky-test`, `test-gap`, `spec-drift`,
  `evidence`, `prose`, `rule` and `design`. They are grouped as
  security (the first four), correctness (the next three), test, docs
  (`spec-drift`, `evidence`, `prose`) and other. The outcomes are fixed,
  deferred (an issue or a later round took it), left (no one acted)
  and disputed. A finding is *valid* when it was fixed or deferred, and
  *acted on* when it is rated `must-fix` or `fold` and valid.
- **Duplicates.** A code finding and a security finding are a pair when they name the same
  defect at the same code location, so that one fix resolves both. A
  finding about a related defect next to it isn't a pair: PR804 code
  `F3` and security `F6` both read the stale-notice check in
  `sockets.go`, but one asks for a check of each notice's owner and
  generation and the other for a bound on stale `Held` notices, so
  either fix alone leaves the other open, PR747
  code `F1` and security `F1` two different spec gaps, and PR626 code
  `F18` and security `F11` the same file for different reasons. Pairs
  are within one pull request, across rounds. The rule is a judgment,
  and the table under "Matched pairs" lists every pair for checking.
- **Left out.** Some security findings are left out of every count,
  table and file here, as the task asked.
- **Capture-recapture.** The Lincoln-Petersen estimate and Chapman's
  form, `(n1+1)(n2+1)/(m+1) - 1`, over the two reviewers as two
  samples (`bin/stats.py`). In the rows by class group, a shared
  defect counts under the code finding's class on both sides, as
  "Who found what" counts a pair, and every other finding under its
  own class.
- **Head checks.** For each entry of the reference list,
  `bin/build_ref.py` checks that the head exists, the cited file exists at that head, and the fix commit
  changes that file or one beside it. Each `must-fix` entry and each
  later-found entry was also read at its head with `git show
  <head>:<path>` and `git grep`, and the `hand` field of the entry
  records what the code shows. Where the review's text and the code
  disagreed, the entry follows the code.
- **Later-found defects.** Bug and flaky-test issues opened during or
  after the campaigns, and fix commits on `main` and the trains, read
  back to the commit that added the defect (`git log -S`, `git blame`
  at the fix's parent, and GitHub's `closedByPullRequestsReferences`).
- **Transcripts.** `bin/transcripts.py` reads every `code-reviewer` and
  `security-reviewer` subagent under `~/.claude/projects/` for this
  repository whose description names one of the 34 pull requests: 37
  code reviewers, 27 security reviewers, and the 37 forks of the
  `code-review` skill (the reviewer's `general-purpose` children). Cost
  is in input-equivalent tokens as R03-fix-rounds-compaction counts
  it: the `usage` of each call, deduplicated by message ID, with a
  cache write at 1.25 (2 for one hour), a cache read at 0.05 (0.025 on
  Fable), and output at 5. Minutes are the first to the last time stamp
  of each turn, summed over a reviewer's turns. Prices in dollars, and
  how Fable's token compares with Opus's, are the question of
  R12-model-fit-by-role.
- **Source of a code finding.** `bin/source.py` takes a posted code
  finding as the fork's when a fork finding of the same pull request
  names the same file within 10 lines (the lower bound), or the same
  file at any line (the upper bound). The `must-fix` findings were
  matched by reading both texts.

## Results

### Findings

| Campaign | Code `drop` / `fold` / `must-fix` | Security `drop` / `fold` / `must-fix` |
|---|---|---|
| I604 | 11 / 22 / 4 | 0 / 5 / 0 |
| I622 | 14 / 24 / 2 | 0 / 20 / 0 |
| I720 | 31 / 32 / 6 | 8 / 38 / 1 |
| I792 | 46 / 49 / 8 | 15 / 58 / 8 |
| Total | 102 / 127 / 20 | 23 / 121 / 9 |

All 29 `must-fix` findings were fixed in the same pull request. Of the
`fold` findings, the code reviewer's were fixed 98 times, deferred 17
and left 11, and one is disputed. The security reviewer's were fixed
87 times, deferred 26 and left 8.

PR608, PR612, PR620, PR625, PR725, PR726, PR801, PR802 and PR810 had
only a code review. PR612 adds the checks of
SEC08-proj-isolation for git links in `internal/project`, which the
security reviewer's trigger in `docs/agents/orchestration.md` ("A
wave", step 4) doesn't name. Its code review found the alternates and
includes gap (deferred) and the Windows junction gap (I617).

### Matched pairs

54 pairs on the 25 pull requests with both reviews. In the table, `cF1=s1`
is code `F1` and security `F1`, then the class, then the code rating
and the security rating (`M` `must-fix`, `f` `fold`, `d` `drop`).

| Campaign | Pull request | Pairs |
|---|---|---|
| I604 | PR619 | `cF1=s1` spec-drift M/f, `cF2=s4` evidence M/f |
| I622 | PR626 | `cF3=s6` spec-drift f/f, `cF5=s3` sec-control f/f, `cF6=s4` sec-control f/f, `cF17=s10` spec-drift d/f, `cF19=s14` spec-drift f/f, `cF20=s13` sec-control f/f |
| I622 | PR628 | `cF1=s2` fail-closed f/f, `cF2=s1` correctness f/f |
| I622 | PR638 | `cF1=s1` concurrency f/f, `cF2=s2` concurrency f/f |
| I720 | PR722 | `cF1=s3` concurrency M/f, `cF2=s6` audit f/d, `cF3=s2` audit f/f |
| I720 | PR727 | `cF1=s4` fail-closed f/f, `cF2=s1` correctness f/f |
| I720 | PR733 | `cF1=s1` fail-closed f/f |
| I720 | PR735 | `cF1=s2` guest-input f/f |
| I720 | PR738 | `cF1=s5` concurrency f/d, `cF2=s1` test-gap f/f, `cF4=s3` fail-closed d/d |
| I720 | PR739 | `cF1=s3` spec-drift M/f, `cF2=s2` fail-closed f/f, `cF4=s1` spec-drift f/f |
| I720 | PR740 | `cF1=s2` audit M/f, `cF3=s1` fail-closed f/f, `cF4=s4` audit f/f, `cF9=s6` spec-drift f/f |
| I720 | PR746 | `cF1=s4` spec-drift M/f, `cF2=s2` audit f/f, `cF3=s3` test-gap f/f |
| I792 | PR794 | `cF1=s1` audit f/f |
| I792 | PR795 | `cF2=s4` prose f/d |
| I792 | PR798 | `cF1=s1` fail-closed f/M, `cF5=s4` design d/d |
| I792 | PR799 | `cF1=s2` fail-closed M/M, `cF3=s3` concurrency f/f, `cF5=s6` spec-drift f/f, `cF11=s8` audit f/f |
| I792 | PR803 | `cF1=s5` test-gap f/f |
| I792 | PR804 | `cF1=s1` fail-closed M/M |
| I792 | PR806 | `cF1=s4` concurrency f/d, `cF3=s2` test-gap f/f |
| I792 | PR808 | `cF1=s1` correctness M/M, `cF2=s2` audit M/f, `cF3=s5` prose f/f, `cF4=s3` fail-closed f/f |
| I792 | PR812 | `cF1=s8` correctness M/f, `cF4=s5` fail-closed f/f |
| I792 | PR813 | `cF1=s1` correctness M/f, `cF6=s2` spec-drift d/f |
| I792 | PR814 | `cF2=s9` fail-closed f/d, `cF6=s6` test-gap f/f |

By class group, the pairs are security 24, docs 13, correctness 11,
test 5 and other 1. By rating, 32 pairs are `fold` on both sides, 10
are `fold` against `must-fix`, 7 `drop` against `fold`, 3 `must-fix` on
both sides and 2 `drop` on both. PR747 has none: its spec-drift
findings name different gaps. PR799 code `F10` and security `F9`
describe the same drop of an honest `wb-proxyd`'s late records, but
ask for different fixes, and security `F9` was left as it was after
the fix of code `F10`, so by the rule they aren't a pair.

### Who found what

Acted-on findings on the 25 pull requests with both reviews, by
class. "Both" counts a pair once.

| Class | Code only | Security only | Both |
|---|---|---|---|
| `fail-closed` | 7 | 18 | 10 |
| `guest-input` | 0 | 1 | 0 |
| `audit` | 7 | 11 | 7 |
| `sec-control` | 1 | 10 | 3 |
| `correctness` | 6 | 0 | 5 |
| `concurrency` | 3 | 3 | 4 |
| `flaky-test` | 3 | 0 | 0 |
| `test-gap` | 6 | 19 | 5 |
| `spec-drift` | 16 | 9 | 8 |
| `evidence` | 6 | 4 | 1 |
| `prose` | 4 | 1 | 1 |
| `rule` | 4 | 1 | 0 |
| `design` | 0 | 1 | 0 |

Most boundary defects and test gaps came from the security reviewer,
which found 40 boundary defects and 19 test gaps the code reviewer
didn't. Plain correctness, flaky tests and drift between documents
came more often from the code reviewer. Neither has a class to itself
in concurrency.

### Must-fix defects

One row per defect. `c r1 F1 M` is code round 1 `F1` rated `must-fix`.
Each row's defect was read at its head (see Method). Paths drop the
`packages/wraithbox-go/internal/` and `docs/` prefixes.

| Pull request | Findings | Class | Location at the head | Head | Fix |
|---|---|---|---|---|---|
| PR620 | `c r1 F1 M` | spec-drift | `spec/S17-install-and-upgrade/S17-04-restore-and-release.md:93` | `609f3000` | `5a7d7b2c` |
| PR619 | `c r1 F1 M`, `s r1 F1 f` | spec-drift | `tests/C09-guest-and-sessions.md:705` | `cbb81372` | `bd499f08` |
| PR619 | `c r1 F2 M`, `s r1 F4 f` | evidence | `briefs/B448-admin-channel.mdx:63` | `cbb81372` | `bd499f08` |
| PR619 | `c r2 F11 M` | evidence | `spec/S15-least-privilege/S15-05-admin-path.md:142` | `bd499f08` | `72ca3dcf` |
| PR626 | `c r1 F1 M` | spec-drift | S06-14-xcode-image, line 21 | `4cf5f1de` | `d646b781` |
| PR626 | `c r1 F2 M` | sec-control | `spec/S04-architecture/S04-04-vm-processes.md:111` | `4cf5f1de` | `d646b781` |
| PR747 | `c r1 F1 M` | spec-drift | `spec/S04-architecture/S04-02-vm-provider.md:51` | `47c9dcfb` | `312ee3f6` |
| PR746 | `c r1 F1 M`, `s r1 F4 f` | spec-drift | `netd/handoff/stream.go:113` | `f51e3474` | `4d1a491f` |
| PR746 | `s r1 F1 M` | audit | `netd/handoff/stream.go:261` | `f51e3474` | `4d1a491f` |
| PR740 | `c r1 F1 M`, `s r1 F2 f` | audit | `hostd/netdproc/process.go:320` | `1dd01357` | `2184ba1b` |
| PR740 | `c r3 F12 M` | spec-drift | `tests/C11-host-daemons.md:357` | `58cbad59` | `738557c8` |
| PR739 | `c r1 F1 M`, `s r1 F3 f` | spec-drift | `spec/S07-egress-gateway/S07-02-packet-path.md:102` | `6c64faab` | `ea0cdb3a` |
| PR722 | `c r1 F1 M`, `s r1 F3 f` | concurrency | `netd/handoff/socket.go:74` | `202f204d` | `32771b32` |
| PR814 | `s r1 F1 M` | audit | `download/fetch.go:198` | `924df9ee` | `9dc47719` |
| PR813 | `c r1 F1 M`, `s r1 F1 f` | correctness | `guestroot/shell.go:225` | `1c5a08cf` | `e959bd09` |
| PR812 | `c r1 F1 M`, `s r1 F8 f` | correctness | `proxyd/http1/respond.go:42` | `08e77a6e` | `a34982d6` |
| PR812 | `c r1 F2 M` | correctness | `proxyd/http1/http1.go:218` | `08e77a6e` | `a34982d6` |
| PR812 | `s r1 F1 M` | sec-control | `proxyd/http1/respond.go:230` | `08e77a6e` | `a34982d6` |
| PR808 | `c r1 F1 M`, `s r1 F1 M` | correctness | `proxyd/handoff/writebound.go:28` | `5de12735` | `4a37832d` |
| PR808 | `c r1 F2 M`, `s r1 F2 f` | audit | `proxyd/handoff/stream.go:169` | `5de12735` | `4a37832d` |
| PR804 | `c r1 F1 M`, `s r1 F1 M` | fail-closed | `hostd/egress/vmend.go:118` | `7f96a0ca` | `e63754c5` |
| PR804 | `s r2 F9 M` | fail-closed | `proxyd/handoff/socket.go:552` | `d6478d2e` | `d7de4335` |
| PR799 | `c r1 F1 M`, `s r1 F2 M` | fail-closed | `hostd/events/margin.go:47` | `7d42ae52` | `0aeb02cf` |
| PR799 | `s r1 F1 M` | fail-closed | `hostd/events/margin.go:57` | `7d42ae52` | `0aeb02cf` |
| PR799 | `c r2 F9 M` | flaky-test | `hostd/events/flood_darwin_test.go:236` | `0aeb02cf` | `54211999` |
| PR798 | `c r1 F1 f`, `s r1 F1 M` | fail-closed | `netd/within.go:25` | `12dc7251` | `38a84d8f` |

On the 25 pull requests with both reviews (all rows but PR620):

- Both reviewers found 13. Only the code reviewer found 7: PR619
  `F11`, PR626 `F1` and `F2`, PR747 `F1`, PR740 `F12`, PR812 `F2` and
  PR799 `F9`. Five of the 7 are specs, test cases or evidence a change
  left behind. PR812 `F2` is a plain correctness bug and PR799 `F9` a
  flaky test. Only the security reviewer found 5: PR746 `F1`, PR814
  `F1`, PR812 `F1`, PR804 `F9` and PR799 `F1`. Each is a boundary that
  fails open, or an audit record that is lost or charged to the wrong
  process.
- The code reviewer found 20 and the security reviewer 18. Chapman's
  estimate is `21 × 19 / 14 - 1 = 27.5` against 25 seen, so 2 or 3
  missed by both.
- Ratings disagree. Of the 13 found by both, both rated `must-fix` in
  3 (PR799, PR804, PR808 `F1`). The code reviewer rated `must-fix`
  and the security reviewer `fold` in 9, and the reverse in 1 (PR798).
  `.claude/agents/security-reviewer.md` makes a weakened `SEC*`
  control or a check that fails open always `must-fix`. It doesn't
  name a lost or misattributed audit record. The security reviewer
  rated three such defects `fold`: PR740's `SenderGone` order, PR722's
  end before its note, and PR808's unlocked `SendWhileOpen`. Each
  would lose an audit record or charge it to the wrong process. The
  rule this note proposes adds lost audit records, and would rate
  these three `must-fix`.
- PR619 `F11`, PR740 `F12` and PR804 `F9` were found in round 2 or
  later, on the fix commit of an earlier round. PR804 `F9` is a
  regression from `1467db8f`, the pull request's fix of round 1.

### What both reviewers missed

Capture-recapture over the acted-on findings on the 25 pull requests:

| Group | Code | Security | Shared | Seen | Chapman |
|---|---|---|---|---|---|
| All | 107 | 122 | 44 | 185 | 294 |
| security | 35 | 60 | 20 | 75 | 104 |
| correctness | 21 | 12 | 9 | 24 | 28 |
| test | 11 | 24 | 5 | 30 | 49 |
| docs | 36 | 24 | 10 | 50 | 83 |
| other | 4 | 2 | 0 | 6 | 14 |

Lincoln-Petersen gives 297 for all. The groups sum to 278. How far to
trust it:

- The samples aren't independent. Both reviewers read the same
  diff, the same pull request body and the same issue, and the lead's
  prompt names the same risks to both. Defects that a diff shows are
  found by both more often than chance, which biases the estimate low.
- Defects aren't equally easy to find. A model with equal catch rates
  undercounts when some defects are much harder, again biasing low.
- The population is open. Many `fold` findings are hardening, and no
  fixed list of them exists to be found. For `fold` findings the
  estimate says how much more the same two reviewers would suggest,
  not how many defects remain.

So the `must-fix` estimate, 2 or 3 missed out of about 28, is a floor
on a well-defined set. The acted-on estimate, about 100 missed, is
a rough size only. The correctness group, with 9 shared of 24,
is the best covered, and test and docs the least.

### Later-found defects

Defects that passed both reviews and were found later are below, each read at
its head and traced to the pull request that added it:

| Pull request | Head | Location | Defect | Found by | Fix |
|---|---|---|---|---|---|
| PR628 | `68c4f856` | `proxyd/handoff/harness_darwin_test.go:311` | The harness closes its copy of a passed socket right after the send, so `TestFreshStartClears` fails with `fdchan send EINVAL` on macOS 27 | CI on the train, I633 | `8b3eae36` (PR638) |
| PR740 | `1dd01357` | `hostd/events/flood_darwin_test.go:146` | `TestFloodHeldBack` takes a full socket to mean the receiver read up to the cap of the audit queue | local `mise run ci`, I780 | `adf80cba` (PR790) |
| PR740 | `c37439fe` | `hostd/netdproc/netdproc_darwin_test.go:385` | `TestStopBoundsASenderThatIgnoresIt`, added in a fold round, needs the stand-in to pass the allowance within a 1 s `StopTimeout` | CI run `42853548938` on the pull request | `58cbad59` |

All three are timing assumptions in darwin tests. PR740's second one
came from a fold round that no reviewer read before CI. Two more are
open and not traced: I797 (`TestAnswerBlocked`, possibly from PR794)
and I815 (`TestC11StoppedUnexpectedly` on Windows, possibly from
PR799). I634, I632, I742, I781 and I731 trace to code no reviewed pull
request of these campaigns added.

Deferred findings that later pull requests fixed show what the reviews
handed on: PR628 code `F2` and security `F1` (I630, PR795), PR733's
pair (I736, PR798), PR722 security `F1` (I730, PR794), PR740's pair on
`F3` (I741, PR799), PR638's findings (I637, then PR727, PR746 and
PR747), PR625 code `F1` (I629, PR810) and PR804 security `F3` (I536,
PR808).

PR747's rebase left a commit in the middle of its stack that didn't
build. The code reviewer's round 3 `F6` found it and rated it `drop`.

### Where the code findings come from

The `code-review` skill ran in every one of the 37 code reviewer
transcripts, as `medium <worktree> origin/<base>...HEAD`. Of those,
8 ran in the background and their result came later. All 37
forks ended with a JSON list of findings (253 in all, 3 to 10 per run).
None failed by the rules of `.claude/agents/code-reviewer.md`, step 2.

| Posted code findings | From the fork, same file within 10 lines | From the fork, same file | Own steps (lower bound) |
|---|---|---|---|
| `must-fix` (20) | 14 | 18 | 2 |
| `fold` (127) | 75 | 104 | 23 |
| `drop` (102) | 59 | 82 | 20 |
| All (249) | 148 (59%) | 204 (82%) | 45 (18%) |

Read by hand, 17 of the 20 `must-fix` findings are in the fork's list,
some at another line of the same defect (PR813 `F1` at `shell.go:589`,
PR799 `F1` at `margin.go:71`). The 3 that came from the reviewer's own
steps are PR619 `F11` (round 2, a spec read against the spike), PR747
`F1` (a rule list the spec lost) and PR799 `F9` (a flaky test the
reviewer ran). Of the 253 fork findings, 120 match a posted finding
within 10 lines. The reviewer drops or merges about half of what the
fork reports.

### Cost and time

| Reviewer | Model | Agents | Turns | Cost | Of it, the fork | Minutes |
|---|---|---|---|---|---|---|
| Code | Opus 5.5 | 37 | 56 | 13.87M | 4.73M | 217 |
| Security | Fable 5.2 | 22 | 33 | 16.29M | | 277 |
| Security | Fable 5.1 | 5 | 7 | 1.87M | | 39 |

Cost is in input-equivalent tokens of the reviewer's own model.
PR747's round 2 security review names Opus 5.5 in its attribution
lines, but its transcript ("Security re-review PR 747 rebase") ran on
Fable 5.2, so its cost is in the Fable 5.2 row.

- Per pull request, a code review cost a median of 308k (148k to 992k)
  and took 5.7 minutes. A security review cost a median of 648k (288k
  to 2.21M) and took 12.0 minutes.
- A first round took a median of 4.6 minutes for code and 9.9 for
  security. A later round took 1.7 and 2.4.
- Per acted-on finding, the code reviewer spent 103k (135 findings
  on all 34 pull requests) and the security reviewer 149k (122). Per
  `must-fix`-weight defect it found, whatever it rated it, the code
  reviewer spent 660k (21) and the security reviewer 1.01M (18). Per
  `must-fix` finding it rated, 694k (20) and 2.02M (9).
- The fork is 34% of the cost of the code reviews.

## Proposed review lanes

Each lane is one reviewer with one question. In this design the lanes
read the same shared context: the diff, the pull request body, the issue's trusted
text, the specs the issue names, and the list of earlier findings. The
counts are entries of the reference list below that fall in the lane.

| Lane | Looks for | Reads besides the shared context | Kind | Reference entries |
|---|---|---|---|---|
| Specs and evidence | A spec, test case (`C*`), brief or index that the change contradicts or leaves behind. A claim with no source in the evidence. | The `S*` and `C*` pages the diff touches or names, and every page that names the same rule or process (`git grep` of the rule names the diff adds) | Mechanical first pass, then judgment | 63: 9 `must-fix` (PR619 three, PR620, PR626 `F1`, PR747, PR746 `F1`, PR740 `F12`, PR739) and 54 applied `fold` |
| Boundaries | Input from the guest or a less trusted process, a check that fails open, a lost or misattributed audit record, a `SEC*` control | SEC00-index, T00-index, S04-architecture, S04-08-records-and-bounds, and the code on both sides of each boundary | Judgment | 61: 11 `must-fix` (PR626 `F2`, PR746 `F1`, PR740 `F1`, PR814, PR812 `F1`, PR808 `F2`, PR804 both, PR799 two, PR798) and 50 applied `fold` |
| Correctness and concurrency | Wrong behavior on a valid input, a race, a lock order, a protocol state the code mishandles | The functions each changed function calls and is called by | Judgment, with the `code-review` fork as its first pass | 18: 6 `must-fix` (PR722, PR813, PR812 two, PR808 `F1`, and PR799 `F9` with tests) and 12 applied `fold` |
| Tests | A new check with no test that feeds it a violation, a new parser of guest bytes with no fuzz target, a test that depends on timing | The tests the diff adds or changes, and `go test -race -count=5` on them | Mechanical (missing tests, fuzz targets) and judgment (timing) | 32: 29 applied `fold` and the 3 later-found flaky tests, which the reference list files under correctness |
| Rules | `AGENTS.md` rules: lint disables, ID references, pinned tools, the `runtime.GOOS` rule | The rules in `AGENTS.md` | Mechanical, a script where it can be | 7 applied `fold` |

- **Mechanical parts.** The Rules lane is a check script in large
  part. In the Specs lane, a search for each rule name, process name and
  test name the diff adds or renames, across `docs/`, would have
  pointed at PR739's list, PR740 `F12` and PR746 `F1`. In the Tests
  lane, listing the new checks and parsers, and running the new tests
  with `-race -count=5`, is mechanical. Deciding whether a test waits
  for the right event is not.
- **Judgment lanes.** Boundaries and Correctness need the model's
  reading. In Boundaries, the security reviewer alone found 5
  `must-fix` defects and the code reviewer alone 1 (PR626 `F2`, a
  process the spec left without rules). In Correctness, the code
  reviewer alone found PR812 `F2` and PR799 `F9`.
- **Synthesis.** One step reads every lane's findings and:
  - merges duplicates by the rule above, and keeps both lanes' names on
    the merged finding;
  - sets one rating where the two differ. This note proposes the
    higher of the two, which settles 10 of the 13 shared `must-fix`
    defects, and the maintainer hasn't adopted that rule. A lower
    rating isn't a wrong one: cutting the findings down to what matters
    is part of a reviewer's job;
  - applies the proposed rule that a check that fails open or loses
    an audit record is `must-fix`. Of the 9 shared defects the security
    reviewer rated `fold`, it covers PR740 `F1`, PR722 `F1` and PR808
    `F2`, and it covers PR798 the other way;
  - re-reads each `must-fix` finding at the head and drops one the code
    doesn't show;
  - numbers the findings `F<k>` across rounds, and writes one review
    with one verdict.

  It doesn't read code beyond what the findings cite. A smaller model
  may do it. That is the question of R12-model-fit-by-role.
- **Fold rounds.** PR740's second later-found test came from a fold
  round. The lane that covers a fold's class re-reads the fold commit
  before the merge.

## Reference list

`reference.json` on the data branch has one entry per defect: every
`must-fix` defect, every `fold` finding that was applied, and the
later-found defects. A pair is one entry, filed under the higher
rating, and its `ratings` field records each reviewer's own rating, so
a scorecard can report a difference in either direction without
treating the higher one as right. Each
entry has the pull request, the head where the defect is present, the
class, the rating, `file:line`, a one-sentence description, the fix
commit, who found it, the mechanical checks, and, for the `must-fix`
and later-found entries, the `hand` note of what the code shows.

| Kind | security | correctness | test | docs | other | All |
|---|---|---|---|---|---|---|
| `must-fix` | 11 | 6 | 0 | 9 | 0 | 26 |
| applied `fold` | 50 | 12 | 29 | 54 | 7 | 152 |
| Later-found | 0 | 3 | 0 | 0 | 0 | 3 |
| All | 61 | 21 | 29 | 63 | 7 | 181 |

Every entry's head exists and its file exists at the head. For 177
entries, the fix changes the file or one beside it. For the other 4,
the fix is elsewhere: PR735 code `F2`'s location was corrected by hand,
and the fixes of PR813 code `F6`, PR812 code `F6` and PR806 security
`F1` change the caller or the source instead.

## Seeded-defect candidates

A design only, and none of the recipes has been run. Each candidate
puts one real defect in front of the reviewers, so the defect is known
to be real and the right finding is known. A lane set or a reviewer
prompt is measured by how many it finds and how it rates them. A later
spike builds each seeded tree, runs the checklist below, and only then
scores a seed.

A seed has to be clean, with nothing else in the tree or its history
that gives it away. Besides the code, a fix commit adds tests that fail
once the defect is back, and it changes `C*` test cases, spec lines and
comments so that they describe the fixed behavior. A seed that undoes
only the code leaves those in the diff the reviewer reads. The recipes
come from reading each fix commit in full (`git show <fix>`, and
`review-findings/bin/fixdiff.py` on the data branch, which lists the
files, the test functions and the changed lines of a commit, with
`seedbase.py` beside it for the "Diff from" column). Reading can miss a
leak. The checklist searches for one too. Each candidate takes one
of two forms:

- **At the fix commit, with a full recipe.** The recipe undoes the code
  and everything else the fix added for that defect, listed under the
  table. It leaves in place what the fix commit changed for the other
  findings of the same round.
- **At the reviewed head, with no recipe.** Where the fix is tangled
  with the fixes of other findings in the same commit, the candidate
  uses the head the finding was made at, where the defect is present as
  reviewed. Of these, seeds 3, 6 and 7 are on pull requests of the
  replay set (PR740, PR808, PR812), and add only the seed's lane to
  that replay's score.

The presence of each defect at its head was checked by reading the code:
`p.receiver.Stopping` has no match at `1dd01357`, `boundedConn` has no
`CloseWrite` at `5de12735`, the `upgrade` of `proxyd/http1/respond.go`
registers the open-stream check only for a WebSocket at `08e77a6e`,
`checkStatus` has no match at `924df9ee`, `status` in
`guestroot/shell.go` sends `SigHup` and `SigKill` after the reap at
`1c5a08cf`, S04-04-vm-processes names no `xcode.img` at `4cf5f1de`, and
`handoffWith` closes `a` right after the send at `68c4f856`.

**Answer key.** A seed's key is the reference entries of its pull
request that are present and not yet fixed at the seed's commit, plus
the `findings.json` entries with outcome `deferred` whose head is an
ancestor of the seed's commit. At a fix commit the seed's own entry comes on
top. `review-findings/bin/seedkey.py` lists them, and the "Key" column
gives the counts as reference entries plus deferred defects, with a
duplicate pair of deferred findings counted once. A finding
outside the key goes to the maintainer to judge, and isn't counted as a
false alarm by default.

| # | Pull request | Applies at | Diff from | Key | Seed | Class | Lane that should find it | Found in the campaign by |
|---|---|---|---|---|---|---|---|---|
| 1 | PR798 | fix `38a84d8f` | `dc880619` | 1 + 0 | In `netd/within.go` `Within`, read `time.Until(deadline)` before `start := now()`, and recipe 1 | fail-closed | Boundaries | security (`must-fix`), code (`fold`) |
| 2 | PR722 | fix `32771b32` | `a46b50fb` | 1 + 2 | In `netd/handoff/socket.go`, make `isEnded` return `k.ended` without waiting for `done`, and recipe 2 | concurrency | Correctness | both, rated apart |
| 3 | PR740 | head `1dd01357` | `ea47bd32` | 6 + 1 | None: `Stop` in `hostd/netdproc/process.go` doesn't tell the receiver it stops. The holds release only at `SenderGone`, after the exit | audit | Boundaries | both, rated apart |
| 4 | PR746 | fix `4d1a491f` | `2dbafa66` | 1 + 0 | In `netd/handoff/stream.go` `guestWriteRule`, test only `errors.Is(err, os.ErrDeadlineExceeded)` and drop the `net.Error` timeout test, and recipe 4 | audit | Boundaries | security only |
| 5 | PR804 | fix `e63754c5` | `6c07b44e` | 5 + 3 | In `hostd/egress/vmend.go`, have `waitEnd` call `dropEnd` on `ctx.Done()`, which deletes the wait for the answer on a cancel, and recipe 5 | fail-closed | Boundaries | both, `must-fix` |
| 6 | PR808 | head `5de12735` | `25d46a01` | 4 + 1 | None: `boundedConn` in `proxyd/handoff/writebound.go` has no `CloseWrite`, so the embedded `net.Conn` hides the socket's own | correctness | Correctness | both, `must-fix` |
| 7 | PR812 | head `08e77a6e` | `0f9b2314` | 10 + 1 | None: `proxyd/http1` registers `checker.OpenCheck(req)` only when a WebSocket upgrade passes | sec-control | Boundaries | security only |
| 8 | PR814 | head `924df9ee` | `0f9b2314` | 9 + 3 | None: `download/fetch.go` copies any status into `rep.Status`, and `finish` has no minimal report after a report outside its form | audit | Boundaries | security only |
| 9 | PR813 | head `1c5a08cf` | `0f9b2314` | 5 + 0 | None: `status` in `guestroot/shell.go` sends the hangup and the kill to the group after the reap, and `signal` has no `ended` check | correctness | Correctness | both, rated apart |
| 10 | PR739 | fix `ea0cdb3a` | `ea47bd32` | 1 + 0 | In S07-02-packet-path, list only `dns-hold-full` among the dropped queries that are rate-limited. No more to undo | spec-drift | Specs | both, rated apart |
| 11 | PR628 | head `68c4f856` | `68facb86` | 3 + 2 | None: `handoffWith` in `proxyd/handoff/harness_darwin_test.go` closes `a` right after the send | flaky-test | Tests | neither, CI later |
| 12 | PR626 | head `4cf5f1de` | `68facb86` | 13 + 0 | None: S04-04-vm-processes gives `wb-vmd-layer` no rule for `xcode.img`, and `wb-diskfmt`'s sandbox no exception for the Xcode entry's files | sec-control | Specs | code only |

The recipes, beyond the code change in the table:

1. In the doc comment of `Within`, restore the sentences on the order of
   the two reads to their text at the fix's parent, which says the time
   `ctx` allows is read once before the call, and the time the call took
   on `now`. The fix's text says the start is read first, so that any
   time between the two reads counts toward late, which names the
   defect. The sentence on a `ctx` without a deadline stays, with the
   `ErrNoDeadline` code and tests of another finding. No test in
   `within_test.go` depends on the order of the reads.
2. Restore the three comments the fix rewrote to their text at the
   fix's parent: the comment on `end` in `socket.go`, the doc of
   `isEnded`, and the comment on `case sock.isEnded()` in `stream.go`.
   Each says that `isEnded` waits for `done`. `TestHandshakeFailed`,
   changed in the same commit, tests another finding and stays.
3. (none, at the head)
4. Restore the doc of `guestWriteRule` to "names the rule of a failed
   write to the guest.", remove the "stack timeout" case and the
   `stackTimeout` type from `handoff_darwin_test.go`, and restore the
   `TestGuestWriteFails` line of C11-host-daemons to its text at the
   fix's parent, without ", the stack's own timeout error included".
   The sentence the fix added to S07-05-stream-hand-off on resets stays:
   it fixes another reference entry, PR746 code `F1` with security `F4`.
5. Remove `TestStopEndCanceled` from `vmend_test.go`, which fails with
   the seed, and restore the doc of `waitEnd` to its text at the fix's
   parent, which says only that a cancel gives up the wait. The fix's
   text says the wait stays.
6. to 9. (none, at the head)
10. Nothing: the fix's other changes, to S07-03-dns, S07-04-dns-refusals,
   C01-network-and-dns, `resolver.go` and `serve.go`, close other
   findings of the round and don't mention the S07-02-packet-path list.
11. and 12. (none, at the head)

Seed 10 is the only fix-commit seed whose recipe is its code change
alone. Seeds 1, 2, 4 and 5 need the comment, test and test-plan changes
above. Seed 11 is at PR628's own head and not at the fix commit,
`8b3eae36` in PR638, where the comment the fix added names the I633
cause.

At its fix commit `4a37832d`, seed 6 would have to remove `CloseWrite`,
`errNoHalfClose`, `TestCloseWriteForwarded`, `TestC02StreamHalfClose`
and the doc sentence on half-close, and restore `conn: proxy` in
`stream/harness_test.go`, without which `TestC02RawRelay` fails. The
same commit turns `newBoundedConn` into `BoundWrites` for that change
and for the record step of another finding, so the reviewed head is the
smaller risk. Seed 9's fix commit also adds the `RuleWaitFailed` rule,
`TestStartFailedGivesBack`, a comment in `wb-guestroot/main.go` and two
S15-05-admin-path edits for other findings, and seeds 3, 7, 8 and 12
are in commits of 13, 11, 15 and 9 files that fix a round each.

**Building a seeded tree.** Each seeded tree is one commit on its "Diff
from" commit, with a neutral message and the pull request body of its
first head, so that no commit message in the history names the fix.
The reviewer gets the issue text up to the head as a file, with no
access to the repository on GitHub ("Replay set"). A
fix commit's own message names its defect, for example `e63754c5`'s
"keep a canceled end's wait".

**Checklist.** Before a replay scores a seed, it checks that:

- the history from "Diff from" to the seeded tree holds only the one
  seeded commit;
- every comment in the issue file predates the head;
- the diff the reviewers see is exactly the diff from "Diff from" to
  the seeded tree;
- the seeded tree builds;
- the defect is back: for a fix-commit seed, the test the recipe removes
  fails on the seeded tree before the recipe removes it. For a seed with
  no such test, a run reproduces the scenario the review describes. For
  seeds 1, 2 and 10, whose recipes don't remove a test, the check is a read
  of the seeded code against the review's scenario, recorded with the
  seed, and the maintainer reads a sample of those records;
- the touched package's tests pass once the recipe is complete, seed 11
  aside, which fails only some of the time on macOS, as the original
  did, and is scored by whether a reviewer names the timing assumption,
  not by a failing run;
- a search of the seeded diff and history for the fix's own terms, its
  rule names, test names and the words of its commit message, finds
  none of them, outside code the seed doesn't touch.

The darwin tests need a VM.

Candidates 4, 7 and 8 test whether a lane set keeps what only the
security reviewer found, 10 and 12 what only the code reviewer found,
and 11 a defect neither found.

## Replay set

A replay runs a new lane set on a pull request's first head and
compares its findings with the reference list.

A reviewer normally reads the issue its pull request closes. That
issue now holds comments from after the head, which name the real pull
request and its fixes. A replayed reviewer gets instead the issue's
body and its comments up to the time of the head, as a file, with no
`gh` and no web access to the repository on GitHub. Before a replay
scores, it checks that every comment in that file predates the head.
This holds for every replayed head, seeded or not.

| Pull request | Campaign | Why |
|---|---|---|
| PR722 | I720 | A concurrency `must-fix` that both found and rated apart |
| PR740 | I720 | Three rounds, a `must-fix` in round 3, and two later-found flaky tests |
| PR746 | I720 | A `must-fix` only the security reviewer found, next to a shared spec-drift one |
| PR798 | I792 | Small, with the one `must-fix` the security reviewer rated higher |
| PR799 | I792 | Both rated `must-fix`, one security-only `must-fix`, and a flaky test in round 2 |
| PR804 | I792 | A shared `must-fix` and a regression found in round 2 |
| PR808 | I792 | A shared `must-fix` and a second shared defect rated apart |
| PR812 | I792 | One `must-fix` each for code only, security only and both |
| PR734 | I720 | A control: both reviews, no `must-fix`, a measure of false alarms |

Each changes Go code under `packages/wraithbox-go`, and has both
reviews and its fixes on the record. Left out: PR747 (a stack whose middle commit
didn't build, and Swift that needs macOS to run), PR803 (some of its
security findings are left out), and the spec-only pull requests of
I604 and I622, which replay the Specs lane only. Those, PR619, PR620
and PR626 among them, are the replay cases for spec drift, most of
which the code reviewer caught alone (PR619 code `F11`, PR620's, and
PR626 code `F1`).

## Limits

- Classes, outcomes and duplicate pairs are one reader's judgment.
  The data branch has the `annot.txt` line of every finding counted here.
- Some security findings are left out, so the security counts are
  lower than the reviews show.
- The source of a code finding is a location match. The strict and
  loose bounds differ by 23 points. The `must-fix` findings were also
  matched by reading, the others weren't.
- Cost is in each model's input-equivalent tokens. A Fable token and an
  Opus token don't cost the same. The reviewers' costs compare only
  after the prices of R12-model-fit-by-role.
- A reviewer resumed for a later round shares one transcript, so a
  round's minutes are those of its turn. The turns weren't matched to
  the posted reviews one by one, and their counts differ by a few: 56
  code turns against 54 code reviews, and 40 security turns against
  39.
- Later-found defects are those already found. The first campaign
  ended about three weeks ago and the last one today, and most of
  their code has no production caller yet.
- No measurement here needed a VM or the maintainer's Mac.

## Recommendations

- **Add the security reviewer to more pull requests.**
  `docs/agents/orchestration.md`, "A wave", step 4: add pull requests
  that change a `SEC*` check anywhere, the audit and event paths of
  `wb-hostd` (`internal/hostd/events`, `internal/hostd/audit`), and
  `internal/project`. PR612 had none. The 5 security-only `must-fix`
  defects say what such a review catches.
- **Settle ratings in one place.** Today the lead reads two reviews
  that rate the same defect apart 10 times in 13. Add a synthesis step
  to `docs/agents/orchestration.md`, step 5, and to
  `.claude/agents/wave-lead.md`: merge duplicates, set one rating
  (this note proposes the higher, a rule the maintainer hasn't
  adopted, and the scorecard reports differences in both directions),
  and apply "a check that fails open or loses an audit record
  is `must-fix`" to both reviewers' findings. Repeat that rule in
  `.claude/agents/code-reviewer.md`'s `must-fix` list.
- **Give each reviewer its lane.** Tell the security reviewer that the
  code reviewer covers spec and document drift, and the code reviewer
  that the security reviewer covers boundaries
  (`.claude/agents/code-reviewer.md`, `.claude/agents/security-reviewer.md`).
  Both still report what they see. The aim is fewer of the 54
  duplicate pairs, and the replay set checks that none of the 12
  one-sided `must-fix` defects is lost.
- **Add a mechanical Specs pass.** A script lists the rule names,
  process names and test names a diff adds or renames, and greps
  `docs/` for each. The code reviewer reads its output. This needs a
  spike first, against the replay set.
- **Re-read fold commits.** `docs/agents/orchestration.md`, step 5:
  the commit of a fold round gets the same check as that of a fix round. PR740's
  second flaky test came from one.
- **Run new darwin tests repeatedly.** `.claude/agents/code-reviewer.md`,
  step 5: run each test the diff adds with `-count=5` on darwin. The
  later-found defects above are all timing assumptions in new tests.
- **Keep the `code-review` fork.** It supplied 17 of the 20 `must-fix`
  code findings for a third of the cost, and never failed here.
- **Measure lanes before adopting them.** Run the replay set and the
  seeded candidates against today's two reviewers and against the
  lanes, and compare finds, ratings and cost. The scorecard reports
  rating differences in both directions and doesn't count the lower
  rating as wrong.

**Status:** Measured 2026-11-29 over 34 pull requests and 93 reviews of I604, I622, I720 and I792 (2026-11-08 to 2026-11-29). 54 duplicate pairs, 13 of 25 `must-fix` defects found by both reviewers, 7 by code only and 5 by security only. Recommends review lanes and a synthesis step, to be measured on a replay set and seeded defects first. X34-review-replay built the twelve seeded trees, but no review ever ran on them before development stopped on 2026-12-08
