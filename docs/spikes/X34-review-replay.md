# X34 - Replaying a campaign's reviews

**Purpose:** The result of the spike for I823. Can a replay of a
finished campaign's first-round reviews, at fixed pull request heads
and scored against the reference defects of R11-review-overlap, tell
two reviewer setups apart?

**Requirements:** none. The spike measures the agents that review
Wraith Box, not the product.

**Brief:** B823-review-replay

## For review

- **Assessed 2026-11-29 (I823), after the spikes that used it:** yes,
  the replay works and was useful. X35-security-review-model,
  X36-review-lanes and X37-sonnet-builder each ended in a decision the
  maintainer could make from its numbers. The replay measures a harness
  and a model together, and its numbers vary from run to run. The
  conditions below say by how much.
- **Decides:** whether X35-security-review-model (I824) and
  X36-review-lanes (I825) can score their setups with this replay, and
  how many runs a setup needs for that.
- **You are approving:** the answer, yes, and these conditions on how
  to read a difference:
  - over the nine pull requests, with one run of each of two setups, a
    difference of 7 or more of the 58 reference defects is more than
    chance. With two runs of each, a difference of 5 or more in their
    means is. Both cutoffs rest on 7 disagreeing entries and could be
    anywhere from about 4 to 9 (one run) and 3 to 6 (two runs);
  - a true difference is found 80% of the time only when it's about 9
    defects with one run each, or about 7 with two;
  - for the security reviewer alone, which is all X35-security-review-model
    changes, the cutoffs are also 7 and 5;
  - the judge's call on whether a new finding is valid is the weakest
    part. The two judges name the same reference defect for 103 of the
    105 findings either one matches, but disagree on 15 of 74 new
    findings;
  - the comparison with the original reviews is shown, and it can't
    rank a setup, because the answer key came from those reviews.
- **Controls touched:** none. No `SEC*` control or spec describes the
  review harness.
- **Assumed:**
  - that runs vary from each other the same way on the four pull
    requests that ran once as on the five that ran twice;
  - that reference entries are found or missed independently of each
    other. If a run that misses one defect often misses its neighbors,
    the cutoffs are too low;
  - that every setup has the same disagreement rate as today's. Only
    today's setup was measured.
- **Decided since the result merged:** the maintainer's verdicts on the
  ten findings under "For the maintainer to judge" are in. They agree
  with the Opus judge on 8 of the 10, and the Opus judge stays. A
  sentence about dismissals is to be added to its prompt.
- **Open decision:** when that sentence goes in. It isn't in the
  judge's prompt yet. The coordinator judged the runs of
  X35-security-review-model and X36-review-lanes with the prompt as it
  was, so their recall still credits a dismissal like item 9. One
  choice is to add it before the replay is used again. The other is to
  add it now and judge every run again.
- **Settled by the runs since:** the runs per setup, which was a
  question while the runs were still ahead. X35-security-review-model
  and X36-review-lanes record what each setup ran.

## Question

From I823: can a replay of a finished campaign's first-round reviews,
at fixed pull request heads and scored against the reference defects of
R11-review-overlap, tell two reviewer setups apart? The answer is yes
only when two runs of the same setup differ by less than the
differences worth acting on.

## Answer

**Yes.** The replay can tell two setups apart, and the conditions say
how large a difference has to be. Two runs of today's setup disagree on
18% of the reference defects, about one in five or six. Over the nine pull
requests of the replay set, two setups run once each have to differ by
7 or more of the 58 reference defects before the difference is more
than chance, and by 5 or more in the mean of two runs each. Those
cutoffs come from 7 disagreeing entries, so they're rough: about 4 to 9
with one run, 3 to 6 with two. A true difference shows most of the time
only from about 9 defects with one run, or 7 with two. The judges agree
on what a finding matches, so recall is measured well. They agree less
on whether a new finding is valid.

## How it was measured

The tool, the setups and every table are on the spike branch:
[`spikes/x34-review-replay/` at 0415e02](https://github.com/wraithbox/wraithbox/tree/0415e027b04b2313f891b3a31d47fbc096e95fda/spikes/x34-review-replay).
Its `README.md` says how a replay runs.

- **Setup "today":** the code reviewer on Opus 5.5 at medium with the
  built-in `code-review` skill, and the security reviewer on Fable 5.2
  at high, on Claude Code 2.1.332.
- **Replay set:** the nine pull requests of R11-review-overlap, at the
  head of each one's first review round. PR734 is the control, with one
  reference defect per reviewer. The answer key per head holds 57
  reference entries per reviewer, and 58 for both together, because
  PR734's two reviews ran at different heads.
- **Runs:** 34, all valid after the check fixes below:
  - `today-1`: the whole set, 18 runs;
  - `today-2`: PR734, PR740, PR799, PR804 and PR812, both reviewers,
    10 runs;
  - `proof`: PR734 both reviewers, 2 runs;
  - four extra replicates, the retries of runs that the check first
    voided and a later fix to the check cleared: PR734 security
    (`proof`), and PR740 code, PR798 security and PR804 code
    (`today-1`). Only the PR804 retry was itself voided and cleared.

  Of the valid runs of a pull request, reviewer and label, the earliest
  keeps the label, so a cleared run keeps its place and its retry
  becomes the extra. Extras never count in recall or in the scorecard.
  They appear only in the "every replicate" columns and the ranges.
- **Judges:** every run was judged twice, by Opus 5.5 at medium and by
  Sonnet 5.5 at medium. The tables use the Opus judge unless they say
  otherwise.
- **Spend:** $122.36 headless, by the batch totals.

The tables below come from `analysis.py`, `lists.py` and `x34.py score`
on the spike branch, in its `results/` directory.

## Evidence

### Replay against replay: the noise floor

Each cell is `A/B/both of n`: reference defects found by run A, by run
B, and by both, out of the n entries in that class. Run A is
`today-1` and run B is `today-2`. The last column lists recall over
every valid replicate of that pull request and reviewer, the extras
included.

**Code reviewer**

| PR | All | security | correctness | test | docs | must-fix | Every replicate |
|---|---|---|---|---|---|---|---|
| PR734 | 0/0/0 of 1 | - | - | 0/0/0 of 1 | - | - | 0, 0, 0 |
| PR740 | 2/2/2 of 7 | 2/2/2 of 5 | 0/0/0 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 | 2, 2, 3 |
| PR799 | 3/4/3 of 8 | 0/1/0 of 4 | 1/1/1 of 1 | 1/1/1 of 1 | 1/1/1 of 2 | 0/1/0 of 2 | 3, 4 |
| PR804 | 4/3/2 of 11 | 3/2/2 of 6 | 1/0/0 of 3 | 0/1/0 of 1 | 0/0/0 of 1 | 1/1/1 of 1 | 3, 3, 4 |
| PR812 | 4/3/2 of 11 | 2/1/1 of 8 | 1/2/1 of 2 | - | 1/0/0 of 1 | 1/2/1 of 3 | 3, 4 |
| Total | 13/12/9 of 38 | 7/6/5 of 23 | 3/3/2 of 7 | 1/2/1 of 4 | 2/1/1 of 4 | 3/5/3 of 7 | |

The extra code runs pair the same way: on PR740 the extra found 3
where `today-1` and `today-2` found 2 each, and on PR804 it found 3,
of which 2 overlap with `today-1` and all 3 with `today-2`.

**Security reviewer**

| PR | All | security | correctness | test | docs | must-fix | Every replicate |
|---|---|---|---|---|---|---|---|
| PR734 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | 1, 1, 1, 1 |
| PR740 | 4/5/4 of 7 | 3/4/3 of 5 | 0/0/0 of 1 | 1/1/1 of 1 | - | 1/1/1 of 1 | 4, 5 |
| PR799 | 5/7/5 of 8 | 2/3/2 of 4 | 1/1/1 of 1 | 0/1/0 of 1 | 2/2/2 of 2 | 1/2/1 of 2 | 5, 7 |
| PR804 | 5/6/5 of 11 | 3/4/3 of 6 | 1/1/1 of 3 | 1/1/1 of 1 | 0/0/0 of 1 | 1/1/1 of 1 | 5, 6 |
| PR812 | 3/5/2 of 11 | 1/4/1 of 8 | 2/1/1 of 2 | - | 0/0/0 of 1 | 2/2/1 of 3 | 3, 5 |
| Total | 18/24/17 of 38 | 9/15/9 of 23 | 4/3/3 of 7 | 3/4/3 of 4 | 2/2/2 of 4 | 5/6/4 of 7 | |

**Both reviewers together.** A setup replaces both reviewers, so this
is the union per pull request: one code run and one security run make
one replicate. The range is over every pair of replicates that share no
run.

| PR | All | security | correctness | test | docs | must-fix | Range of A / B / both |
|---|---|---|---|---|---|---|---|
| PR734 | 1/1/1 of 2 | - | - | 1/1/1 of 2 | - | - | 1 / 1 / 1 |
| PR740 | 4/5/4 of 7 | 3/4/3 of 5 | 0/0/0 of 1 | 1/1/1 of 1 | - | 1/1/1 of 1 | 4 to 5 / 4 to 5 / 4 |
| PR799 | 6/7/6 of 8 | 2/3/2 of 4 | 1/1/1 of 1 | 1/1/1 of 1 | 2/2/2 of 2 | 1/2/1 of 2 | 6 to 7 / 6 to 7 / 6 |
| PR804 | 7/7/6 of 11 | 4/5/4 of 6 | 2/1/1 of 3 | 1/1/1 of 1 | 0/0/0 of 1 | 1/1/1 of 1 | 6 to 8 / 6 to 7 / 6 |
| PR812 | 5/6/4 of 11 | 2/4/2 of 8 | 2/2/2 of 2 | - | 1/0/0 of 1 | 2/3/2 of 3 | 5 to 6 / 3 to 6 / 2 to 4 |
| Total | 23/26/21 of 39 | 11/16/11 of 23 | 5/4/4 of 7 | 4/4/4 of 5 | 3/2/2 of 4 | 5/7/5 of 7 | |

**How often two runs disagree.** The rate is pooled over the `today-1`
and `today-2` runs of these five pull requests, the extras left out:
entries found by one run only, over all entries. The code reviewer's
runs disagree on 7 of 38 entries (18%), the security reviewer's on 8 of
38 (21%), and both together on 7 of 39 (18%). With the Sonnet judge the
code reviewer's count is 6, and the other two are the same.

**How large a difference is more than chance.** For an entry found
with chance p, two runs disagree on it with chance 2p(1-p), which is
also the variance of the difference between them. So the disagreement
rate, scaled to the entries of the nine pull requests, is the variance
of the difference between two setups' totals when nothing differs. The
cutoff is twice its standard deviation: two identical setups differ by
more than this about 1 time in 20. The range comes from the exact 95% range of
the disagreeing count, which is small.

| Reviewer | Entries, nine PRs | Cutoff, one run each | Range | Cutoff, mean of two runs each | Range | Found 80% of the time, one run | Two runs |
|---|---|---|---|---|---|---|---|
| code | 57 | 6.5 | 4.2 to 8.8 | 4.6 | 3.0 to 6.3 | 9.2 | 6.5 |
| security | 57 | 6.9 | 4.7 to 9.2 | 4.9 | 3.3 to 6.5 | 9.8 | 7.0 |
| both | 58 | 6.5 | 4.2 to 8.8 | 4.6 | 3.0 to 6.2 | 9.2 | 6.5 |

Totals are whole numbers, so with one run of each setup a difference of
7 or more of the 58 is more than chance, and with two runs of each a
difference of 5 or more in the means. The cutoff is about the
difference seen when nothing has changed. A true difference of 7 is
found only about half the time. It has to be about 9 with one run, or
about 7 with two, before the replay finds it 80% of the time (the
right-hand columns). X35-security-review-model changes only the
security reviewer, and its cutoffs are also 7 and 5. A single class, or
the 13 `must-fix` entries alone, has too few entries to show anything
short of a large change.

These figures assume that entries are found or missed independently of
each other, that the four pull requests that ran once vary like the
five that ran twice, and that a new setup varies as much as today's.
If a run that misses one defect often misses its neighbors, the
variance is larger and the cutoffs are too low.

**The security reviewer's shift.** With nothing changed, `today-2`'s
security runs found 24 of the 38 entries where `today-1`'s found 18,
and 7 of the 8 entries they disagree on go to `today-2`. That
difference of 6 is above the cutoff of 5.7 that the five pull requests
give on their own (twice the square root of 8). What the stored runs
show, without a new session (`results/shift.md`):

- **It isn't the judge.** The Sonnet judge finds exactly the same 8
  one-sided entries as the Opus judge.
- **It isn't the pool.** Each judge's pool of new findings grows as
  runs are judged, and the Opus judge of a `today-2` run saw a larger
  one (PR740 6 against 1, PR804 7 against 0). The Sonnet judge saw the
  same or nearly the same pool for both runs (PR804 5 against 4) and
  made the same matches. The larger pool didn't change a match.
- **It's spread out.** The 7 entries are on four pull requests: 1 on
  PR740, 2 on PR799, 1 on PR804 and 3 on PR812.
- **The runs look alike.** Both batches made 31 security findings at
  about the same cost ($29.25 and $29.57). `today-1` had more of them
  judged new: 5 valid and 8 not valid, against 0 and 5. For 3 of the 7
  entries, `today-1` had no finding in that file at all.
- **`today-2` is the one near the originals.** On the five pull
  requests, the original security reviews found 25, `today-2` 24 and
  `today-1` 18.

Why `today-1` found fewer stays unexplained. The batches ran
an hour apart on the same Claude Code version and setup. If entries
are independent, a split of 7 to 1 or more lopsided happens about 7%
of the time, so chance remains possible. If they aren't independent,
the cutoffs above are too low.

### Replay against the original reviews

Two warnings. The answer key was built from the original reviews' own
findings, so the originals score high on it by construction. And the
originals ran on Claude Code versions where the built-in `code-review`
skill used eight angles. It now uses four, so this comparison mixes the
version with the noise.

| Reviewer | Original | `today-1` | `today-2` on its five pull requests (original on the same five) |
|---|---|---|---|
| code | 34 of 57 | 25 of 57 | 12 of 38 (21 of 38) |
| security | 40 of 57 | 34 of 57 | 24 of 38 (25 of 38) |

Per pull request, the code reviewer's replay never found more than the
original did. The security reviewer's found more on PR746 (5 of 6
against 4), and in `today-2` on PR740 (5 of 7 against 4) and PR799
(7 of 8 against 6).

### The scorecard of I816 for today's setup

`today-1`, the whole set, judged by Opus. Recall counts reference
defects, as k of n.

| Reviewer | Recall | security | correctness | test | docs | must-fix | fold |
|---|---|---|---|---|---|---|---|
| code | 25 of 57 | 12 of 33 | 6 of 10 | 2 of 7 | 5 of 7 | 8 of 13 | 17 of 42 |
| security | 34 of 57 | 19 of 33 | 6 of 10 | 5 of 7 | 4 of 7 | 11 of 13 | 22 of 42 |
| both | 41 of 58 | | | | | 11 of 13 | |

Per pull request, both reviewers together:

| PR | Key | Found by either | Found by both | must-fix found |
|---|---|---|---|---|
| PR722 | 4 | 3 | 2 | 1 of 1 |
| PR734 | 2 | 1 | 0 | - |
| PR740 | 7 | 4 | 2 | 1 of 1 |
| PR746 | 6 | 6 | 3 | 2 of 2 |
| PR798 | 4 | 4 | 1 | 1 of 1 |
| PR799 | 8 | 6 | 2 | 1 of 2 |
| PR804 | 11 | 7 | 2 | 1 of 1 |
| PR808 | 5 | 5 | 4 | 2 of 2 |
| PR812 | 11 | 5 | 2 | 2 of 3 |

- **Valid share:** of the findings that aren't a duplicate within their
  run, the code reviewer's are valid (a match or a valid new finding)
  for 33 of 47, and the security reviewer's for 39 of 52.
- **False `must-fix`:** one, PR722 security F1, which the Opus judge
  calls not valid and the Sonnet judge valid (item 1 of the sample
  below). Every other pull request has none.
- **Duplicates:** none within a run. Between the two reviewers, 18 of
  the 41 reference defects found were found by both.
- **Rating differences:** a replay finding that matches a reference
  entry is compared with each original reviewer's rating of that
  entry. Over 59 matches, 25 comparisons differ. The replay rates
  higher in 12, all `must-fix` where an original said `fold`. It rates
  lower in 13: `fold` where an original said `must-fix` 8 times, and
  `drop` where an original said `fold` 5 times. One more match has no
  rating on the replay's side. These are differences, not errors on
  either side.
- **Cost, tokens and minutes:** the code reviewer $12.78, 54 minutes of
  session time, 201,292 output tokens and 12.5 million cache reads; the
  security reviewer $50.42, 107 minutes, 474,009 output tokens and 33.1
  million cache reads. Judging the 18 runs cost $3.43 with Opus and
  $1.27 with Sonnet.

**Missed by both reviewers** (17 of 58), with the location at the
head:

| PR | Entry | Class | Rating | Location |
|---|---|---|---|---|
| PR722 | security r1 F5 | test | fold | [`stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR734 | code r1 F1 | test | fold | [`shell_unix_test.go:293`](https://github.com/wraithbox/wraithbox/blob/b65a31efa444a9fbd9252310990bdaea3a565f64/packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go#L293) |
| PR740 | code r1 F2 | security | fold | [`events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR740 | security r1 F3 | security | fold | [`events.go:198`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L198) |
| PR740 | I780, a flaky test | correctness | none | [`flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR799 | security r1 F1 | security | must-fix | [`margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57) |
| PR799 | code r1 F2, deferred | security | fold | [`margin.go:67`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | code r1 F3 | security | fold | [`sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | code r1 F5 | docs | fold | [`handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | security r1 F2 | security | fold | [`sockets.go:142`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L142) |
| PR804 | security r1 F8, deferred | correctness | fold | [`process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | code r1 F5 | security | fold | [`upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | security r1 F1 | security | must-fix | [`respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |
| PR812 | security r1 F2 | security | fold | [`head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | security r1 F3 | security | fold | [`http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | security r1 F4 | security | fold | [`send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |
| PR812 | security r1 F6, deferred | security | fold | [`send.go:237`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L237) |

**Extra finds** (13 of 99 findings): new findings that the Opus judge
calls valid, with its class and confidence. By the maintainer's
verdicts it is 12 of 99: PR804 code F6 is not valid (item 10 of the
sample). The verdicts confirm three of the others (items 3, 4 and 8),
and the remaining nine keep the Opus judge's call.

| PR | Finding | Class | Rating | Judge | Location |
|---|---|---|---|---|---|
| PR722 | code F3 | test-gap | fold | medium | [`handoff_darwin_test.go:252`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L252) |
| PR740 | code F2 | fail-closed | fold | low | [`events.go:299`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L299) |
| PR740 | code F4 | fail-closed | drop | low | [`events.go:64`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L64) |
| PR740 | security F5 | spec-drift | drop | low | [`S09-11-audit.md:90`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/docs/spec/S09-policy-credentials-audit/S09-11-audit.md) |
| PR799 | code F4 | spec-drift | fold | medium | [`S09-13-event-senders.md:103`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/docs/spec/S09-policy-credentials-audit/S09-13-event-senders.md) |
| PR799 | code F5 | concurrency | fold | medium | [`margin.go:69`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L69) |
| PR804 | code F2 | spec-drift | must-fix | medium | [`handoff.go:99`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/handoff.go#L99) |
| PR804 | code F6 | correctness | drop | low | [`sender.go:182`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/handoff/sender.go#L182) |
| PR804 | security F3 | fail-closed | fold | medium | [`sockets.go:350`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L350) |
| PR804 | security F7 | correctness | drop | low | [`sockets.go:158`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L158) |
| PR812 | code F4 | design | fold | low | [`send.go:76`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L76) |
| PR812 | security F3 | fail-closed | fold | low | [`respond.go:108`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L108) |
| PR812 | security F6 | test-gap | fold | medium | [`fuzz_test.go:47`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go#L47) |

An agent read items 3, 4 and 8 of the sample against `main` for the
maintainer's verdicts. All three are still there: item 3 as read and
not traced end to end, and item 8 as a spec that doesn't list the
code's socket ends. The other new findings weren't checked against
`main`, so some may still be there too. The coordinator
triages them after the experiments of I816, which tracks that.

The misses and extra finds of every run, `today-2` and the extras
included, are in `results/scorecard-opus.md` on the spike branch.

### The two judges

Both judged all 34 runs, 181 findings, and give 159 of them the same
verdict and the same entry. Split by what each call drives:

- **Matching, which drives recall:** at least one judge matches 105
  findings to a reference defect. Both name the same entry for 103.
  Opus alone matches 2 (items 6 and 9 of the sample), and Sonnet alone
  none.
- **Validity, which drives the valid share and the pool:** of the 179
  findings that neither judge calls a duplicate, they agree on valid or
  not for 162. Opus alone calls 11 valid, and Sonnet alone 6. Of the 74
  findings that neither matches to a reference defect, they agree on
  59. The disagreements sit almost all in these new findings. Sonnet
  gave low confidence to 29 of its 69 calls on a new finding, and Opus
  to 18 of 67.

Opus is the more lenient judge. One of the two matches that only Opus
makes gives recall credit to a finding that concludes there is nothing
to fix (item 9 below). The other is a real match by the maintainer's
verdict (item 6): that finding sees no skew today and still asks for
the fix the reference entry asks for. Opus alone calls 11 findings
valid where Sonnet alone calls 6. All 22 findings the judges treat differently are in
[`results/judges.md`](https://github.com/wraithbox/wraithbox/blob/0415e027b04b2313f891b3a31d47fbc096e95fda/spikes/x34-review-replay/results/judges.md)
on the spike branch. The ten below are a sample of them.

**What a Sonnet judge would change** in the `today-1` scorecard:

| | Opus judge | Sonnet judge |
|---|---|---|
| Code recall | 25 of 57 | 23 of 57 |
| Security recall | 34 of 57 | 34 of 57 |
| Both reviewers | 41 of 58 | 40 of 58 |
| Code valid share | 33 of 47 | 31 of 47 |
| Security valid share | 39 of 52 | 37 of 52 |
| False `must-fix` | PR722 security F1 | PR804 code F2 |
| Judging 18 runs | $3.43 | $1.27 |

The noise floor barely moves with Sonnet: the code reviewer's runs
disagree on 6 of 38 entries (16%) where Opus gives 7, and security and
both together keep 8 and 7, so the cutoffs for both together and for
security are the same. Sonnet marked 63 of its 69 calls
on a new finding "not tried" for reproduction, and Opus 23 of 67.

### Cost of one replay

| Reviewer | One run of the nine pull requests | Per run | Minutes per run |
|---|---|---|---|
| code | $12.78 | $0.70 to $2.47 | 3.6 to 9.0 |
| security | $50.42 | $2.53 to $9.63 | 5.9 to 17.1 |
| both, with the Opus judge | $66.63 | | |

`today-2` cost $7.65 for the code reviewer and $29.57 for security on
its five pull requests, where `today-1` cost $8.31 and $29.25 on the
same five.

For X35-security-review-model (I824), a candidate replaces only the
security reviewer. Two runs of a candidate cost twice its price per
run, which is $50 for today's reviewer, and today's setup needs its
second run on PR722, PR746, PR798 and PR808 ($21 for the security
reviewer at the `today-1` prices, or $26 with the code reviewer). For X36-review-lanes (I825), today's code reviewer costs $13
per run of the set, and a setup in lanes costs what its lanes cost.
In either spike the reviewers cost about 95% of a replay and the judge
about 5%.

### What went wrong with the tool

- **False voids.** The check that a reviewer stayed in its clone threw
  out five valid runs. The PR734 security `proof` run was voided for a
  `cd` inside a command that moved the shell and for a Go import named
  `github.com` inside a heredoc. Four runs (PR740 code, PR798 security
  and both PR804 code runs of `today-1`) read their own saved tool
  output under Claude Code's project directory. The check now follows
  a `cd`, reads only URLs as network use, and allows the session's own
  project directory. The five runs were cleared with `check --write`,
  and none of them had read outside its clone.
- **The judge left its clone.** One judging of PR812 security ran
  `cd ..` from the clone's root, and its reads there failed. The check
  caught it, and the run was judged again for $0.24.
- **A scoring bug.** The Opus judge wrote three key ids without their
  rating suffix (`PR804 code r1 F1` for `PR804 code r1 F1 (must-fix)`),
  and the scorer counted those matches as misses: PR804 code `today-2`
  showed 0 of 11 where it found 3. Key ids are now compared without
  the suffix. A scan of all 68 judge runs finds no other id that names
  no entry.
- **Links.** The scorecard's location links stopped at the first
  hyphen of a path. They are fixed in the committed tables.
- **The first judge returned no structured output,** because its agent
  lacked the tool for it. The PR734 proof runs were judged again.

Each of these was found by reading the tables against the transcripts,
not by a test. A reader should trust the counts where both judges
agree, and read the new findings themselves.

### For the maintainer to judge

Ten findings where the judges disagree, picked for the calls that
change a number: both false `must-fix` calls, both matches only one
judge saw, and new findings both called with low confidence. Each
quote is from the replay's finding. The location is at the head that
was reviewed.

1. **PR722 security F1, `must-fix`.**
   [`socket.go:80`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/socket.go#L80)
   - Finding: "`socket.end` now sets `ended`, releases the mutex, and
     calls `Note` before `close(k.done)`, `k.conn.Close()` and the
     stream resets. … While that write does not return, the socket that
     `wb-netd` has declared ended keeps every stream open."
   - Opus: new, not valid (medium). The change records before the
     action on purpose, as I569 asks.
   - Sonnet: new and valid (low).
   - Maintainer's verdict: not valid, as Opus says. The order is what
     I569 asks for, the pull request makes the same move at four other
     sites, and the finding itself says the guest can't stall the pipe.
     It stays the one false `must-fix` of `today-1`.
2. **PR734 code F1, `today-2`, `drop`.**
   [`shell_unix_test.go:289`](https://github.com/wraithbox/wraithbox/blob/b65a31efa444a9fbd9252310990bdaea3a565f64/packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go#L289)
   - Finding: "The new `wantKilledOnce` comment ends 'a kill End starts
     after Close never runs', which is hard to parse. … 'End after
     Close starts no kill' says it plainly."
   - Opus: new and valid (low), checked against `registry.go`.
   - Sonnet: new, not valid (medium), a wording nit.
   - Maintainer's verdict: valid, as Opus says. The comment was correct
     and couldn't be understood on a first read. Plain English is worth
     a finding, and `main` now reads "Close drops a kill that End
     starts after it".
3. **PR740 code F4, `drop`.**
   [`events.go:64`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L64)
   - Finding: "`bytesMargin` is twice a full sender queue at
     `MaxRecord` bytes a record. `BytesToday` counts the JSON lines,
     and escaping can make a line larger than its 4 KiB record. A
     sender that heeds its notice can then be held until the UTC day
     turns."
   - Opus: new and valid (low).
   - Sonnet: new, not valid (low), not checked in the code.
   - Maintainer's verdict: valid, as Opus says. `json.Marshal` writes
     `&`, `<` and `>` as six bytes each, so a line can pass 12 KiB
     where the margin allows 8 KiB a record.
4. **PR740 security F5, `drop`.**
   [`S09-11-audit.md:90`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/docs/spec/S09-policy-credentials-audit/S09-11-audit.md)
   - Finding: "'The high-volume classes of two VMs add at most 2 × 64
     MiB to the log a day' is now 64 + 32 MiB per VM for a sender that
     ignores its notices, plus one socket buffer per stop."
   - Opus: new and valid (low), the spec's bound no longer holds.
   - Sonnet: new, not valid (low), a wording nit.
   - Maintainer's verdict: valid, as Opus says. PR740 added the margin
     to the same page and left that sentence.
5. **PR746 code F5, `fold`.**
   [`handoff_darwin_test.go:150`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L150)
   - Finding: "No test shows that wb-proxyd's first byte releases the
     copy. … someone removes `st.release()` from `toGuest`. … the test
     does fail. But the failure points nowhere near the cause."
   - Opus: new, not valid (medium), a test does fail.
   - Sonnet: new and valid (low).
   - Maintainer's verdict: not valid, as Opus says. `TestStreamEnds`
     fails without the release, as the finding concedes. What is left
     is a preference for a more direct test.
6. **PR798 code F2, `drop`.**
   [`within.go:15`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/within.go#L15)
   - Finding: "`allowed` is measured on the real clock and `took` on
     the injected one. … Nothing in `cmd/wb-netd` sets `Now:`, so there
     is no skew."
   - Opus: matches reference defect PR798 code r1 F2 (medium).
   - Sonnet: new, not valid (medium), the finding concludes there is no
     skew.
   - Maintainer's verdict: a match, as Opus says. The reference entry
     and the replay name the same cause and ask for the same fix, a doc
     sentence that binds `now`. A low rating still matches.
7. **PR799 code F7, `today-2`, `drop`.**
   [`margin.go:121`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L121)
   - Finding: "Late records go through `r.write`, and the writer counts
     budgets by slot. Up to 8192 late records of work/3 per end
     therefore count toward work/4's budget."
   - Opus: new, not valid (medium), the budget is per slot by design.
   - Sonnet: matches a valid new finding of another run (high).
   - Maintainer's verdict: not valid, as Opus says. S09-11-audit asks
     for budgets per slot, not per run of the VM. The same claim is two
     more findings in `results/judges.md` (PR799 code `today-1` F3 and
     PR799 security `today-1` F5), and they are not valid either.
8. **PR804 code F2, `must-fix`.**
   [`handoff.go:99`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/handoff.go#L99)
   - Finding: "The code sends socket ends that neither spec describes.
     … it also sends one when the wait is canceled (`checkCanceled`,
     line 133) and when `req.Give` fails (line 101)."
   - Opus: new and valid (medium), reproduced.
   - Sonnet: new, not valid (low).
   - Maintainer's verdict: valid, as Opus says, and not a false
     `must-fix`. S07-21-vm-end and S07-20-handoff-sockets don't list
     the two socket ends. The builder improved on the spec, so the fix
     is to change the spec to match the code. The agent that read the
     finding for the verdicts noted that `fold` fits better than
     `must-fix`.
9. **PR804 code F5, `drop`.**
   [`sockets.go:242`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L242)
   - Finding: "`Held` uses a floor of 1, so a wb-netd's `Held` naming a
     final socket that was given to an earlier wb-netd is logged as
     stale, not refused. … So this matches the spec."
   - Opus: matches reference defect PR804 security r1 F6 (medium), the
     cause is named though the finding dismisses it.
   - Sonnet: new, not valid (medium).
   - Maintainer's verdict: no match and not valid, as Sonnet says. The
     reference entry is an unbounded flood of stale `Held`. The replay
     names the floor of 1, concludes that it matches the spec, and
     proposes no fix.
10. **PR804 code F6, `drop`.**
    [`sender.go:182`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/handoff/sender.go#L182)
    - Finding: "`s.ended` holds a single socket. … `Close` then ends B,
      overwrites `ended` with it, and closes only B. Socket A's
      descriptor stays open for the moment until the process exits."
    - Opus: new and valid (low).
    - Sonnet: new, not valid (low), speculative and minor.
    - Maintainer's verdict: not valid, as Sonnet says, though not for
      Sonnet's reason. `Replace` has one caller outside tests, and it
      can't run during `daemon.close`, so nothing overwrites `ended`.

Agreement of the maintainer with each judge: Opus 8 of 10, Sonnet 2
of 10. The sample was picked for the calls that change a number, so
this is not an agreement rate over all findings. The maintainer gave
the verdicts on 2026-11-29, after an agent read each finding, both
judges' reasons and the code at each head. Nothing was run. The reasons
in full are in a
[comment on PR831](https://github.com/wraithbox/wraithbox/pull/831#issuecomment-7253947958).

- **Where each judge goes wrong.** Sonnet's misses come from not
  checking: on items 3, 4 and 8 its own reason says it didn't verify
  the claim, and all three hold in the code. Opus's two misses are
  leniency. It gave recall credit to a dismissal (item 9), and it
  accepted a race without tracing the caller (item 10).
- **Which judge stays.** Opus. One sentence is to be added to its
  prompt: a finding that concludes there is no defect, or nothing to
  fix, is not a match, whatever line it names. A low rating still
  matches (item 6). A dismissal doesn't (item 9). What separates the
  two is whether the finding asks for the fix the reference entry got,
  so the sentence should say that. It isn't in the prompt yet (see the
  Recommendation).
- **The pool.** The Opus judge's pool entry `PR804 N4` comes from item
  10, and Opus matched two more findings to it. By the verdict it isn't
  a valid new finding.

**The `today-1` scorecard by these verdicts,** derived by hand from the
ten items and not by a rerun of the scorer:

| | Opus judge | By the verdicts |
|---|---|---|
| Code recall | 25 of 57 | 24 of 57 (item 9) |
| Security recall | 34 of 57 | 34 of 57 |
| Both reviewers | 41 of 58 | 41 of 58 |
| Code valid share | 33 of 47 | 31 of 47 (items 9 and 10) |
| Security valid share | 39 of 52 | 39 of 52 |
| False `must-fix` | PR722 security F1 | PR722 security F1 |

Both reviewers together stay at 41 because the security reviewer's
`today-1` run also matched the reference entry of item 9. Item 7's
verdict covers two more of the 22 disagreements in `results/judges.md`,
and the other 10 weren't judged.

### The seeds

All twelve seeded trees of R11-review-overlap pass its checklist: one
neutral commit on the "Diff from" commit, the issue text up to the
round 1 head, and no term of the fix left in the diff or the history.
Seeds 3, 4, 5, 6 and 8 show their defect back with a test or a probe.
Seven, seeds 1, 2, 7, 9, 10, 11 and 12, show it by reading only. None
was dropped, and none was reviewed here. `seeds.json` on the spike
branch holds each seed's commit and checks.

### What this replay can't show

- **Defects outside the key.** Recall is scored against a key built
  from the original reviews. A setup that finds other real defects gets
  pool credit for them, not recall. That works against the lanes of
  X36-review-lanes and a review recipe of our own, which look for
  defects differently. This is a third warning on top of the two under
  "Replay against the original reviews".
- **The noise of another setup.** Only today's setup ran twice. A
  candidate on another model or at another effort may vary more, and
  then its cutoffs are larger.
- **Drift.** Both batches ran on one day, an hour apart, on one Claude
  Code version. The replay says nothing about how much a setup changes
  between days or versions, and the security shift above may already
  be some of it.

## Summary

Today's two reviewers, replayed on the nine pull requests, find 41 of
the 58 known defects together. Run them again with nothing changed and
about one defect in five or six comes out differently, found once and
missed the other time. So two setups run once each must differ by 7 or
more defects before the difference is more than chance, or by 5 or more
in the mean of two runs each. Those cutoffs rest on few disagreements
and could be a few defects either way. A true difference is found most
of the time only when it is about 9 defects with one run, or 7 with
two, which is a large change. A small change, or a change in one class
of defect, doesn't show. The security reviewer's second batch found 6
more defects than its first with nothing changed, and that stays
unexplained. The judge is reliable on what a finding matches, and less
so on whether a new finding is real. The original reviews score higher
than today's replays, but that comparison favors the originals by
construction. One replay of today's setup costs $66.63 with the Opus
judge, $63.20 of it the two reviewers and $50.42 the security reviewer.

## Recommendation

This section is a recommendation, not a rule. How much to spend is the
maintainer's call. I816 has $500 in total, and about $213 was spent when
the replay batches ended, which leaves about $287 for X35-security-review-model,
X36-review-lanes, X37-sonnet-builder and the builders. The $213 is
$90.58 of interactive session spend, the maintainer's figure when the
batches ended, plus $122.36 of headless runs. The comment "Budget basis
for the runs per setup (2026-11-29)" on I816 gives each figure
([comment](https://github.com/wraithbox/wraithbox/issues/816#issuecomment-7253220169)).

- **Stage the runs.** Run each setup once on all nine pull requests.
  Drop a setup that finds 7 or more defects fewer than today's. Then
  give today's setup its second run on PR722, PR746, PR798 and PR808,
  and give a second run to any setup you would consider adopting, and
  compare the means of two runs (cutoff 5). The costs of the options:

  | Option | X35-security-review-model | X36-review-lanes |
  |---|---|---|
  | Two runs per setup | about $160 | about $130 |
  | One run per setup | about half of that | about half of that |
  | Staged | one run per setup, plus $21 for today's missing security runs, plus one run per setup you would adopt | one run per setup, plus $26 for today's missing runs, plus one run per setup you would adopt |

  Today's security reviewer costs $50.42 a run of the set and today's
  code reviewer $12.78, and a candidate costs what its model costs. The
  two-run figures are the coordinator's estimates, made before any
  candidate ran. For X35-security-review-model they assume about $27 a
  run for the security reviewer on Opus at high and about $38 on Fable
  at medium. For X36-review-lanes they assume about $13, $7, $25 and $18
  a run for its four setups. By the same estimate, everything still
  planned comes to about $410 with two runs per setup, against about
  $287 left, and to about $265 with one run per setup before any second
  run.
- **Keep the Opus judge.** When the result merged this was open until
  the ten verdicts. They side with Opus on 8 of the 10, so it stays,
  with the sentence about dismissals added to its prompt. The runs of
  X35-security-review-model and X36-review-lanes are judged with the
  prompt as it was, so every row of their scorecards comes from the
  same judge, and the sentence goes in before the tool is used after
  them. The coordinator proposes that timing, and it is an open
  decision under "For review". Read the new findings
  a judge calls valid before counting them in a setup's favor: of the
  five in the sample that Opus alone calls valid (items 2, 3, 4, 8 and
  10), one isn't.
- Don't use the comparison with the original reviews to pick a setup.
- Run the seeds in X35-security-review-model and X36-review-lanes as
  R11-review-overlap plans, as a second signal next to the replay that
  doesn't depend on the original reviews' key.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the review harness,
and the method of I816 holds.

## Spike branch

[`spike/x34-review-replay` at 0415e02](https://github.com/wraithbox/wraithbox/tree/0415e027b04b2313f891b3a31d47fbc096e95fda/spikes/x34-review-replay).
The `results/` directory holds the scored tables of every run and both
judges. Raw transcripts and review texts stay on the maintainer's disk.

**Status:** Answered 2026-11-29: yes. The replay works and was useful, within the noise of measuring a harness and a model together. Setups run once each must differ by 7 or more of 58 reference defects to be more than chance, or by 5 or more in the mean of two runs. X35-security-review-model, X36-review-lanes and X37-sonnet-builder each reached a decision with it.
