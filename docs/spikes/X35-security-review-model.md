# X35 - The security reviewer on a cheaper model or at lower effort

**Purpose:** The result of the spike for I824. Does the security
reviewer, with its prompt unchanged, find the same reference defects on
Opus 5.5 at high effort, or on Fable 5.2 at medium, as it does on Fable
5.2 at high?

**Requirements:** none. The spike measures an agent that reviews Wraith
Box, not the product.

**Brief:** B824-security-review-model

## For review

- **Decided 2026-11-29 (I824):** not an improvement. The security
  reviewer stays on Fable 5.2 at high, option A of
  B824-security-review-model.
- **Decides:** whether the security reviewer moves from Fable 5.2 at
  high to Opus 5.5 at high or to Fable 5.2 at medium.
- **You are approving:** the answer, no for both setups, and these
  findings:
  - on the nine pull requests of X34-review-replay, Opus at high found
    26 of the 57 reference defects and Fable at medium 24, where today's
    setup found 34 and 40 in two runs. Both differences are more than
    twice the noise of today's two runs;
  - with today's code reviewer next to it, as a campaign runs, each
    cheaper setup finds about 8 of 58 fewer;
  - outside the 23 entries only the original security reviewer found,
    Fable at medium is 7 short, past the noise. Opus is 4 short, at
    the edge of it, so the "no" for Opus rests mainly on the key's own
    entries;
  - on the `must-fix` defects alone, Fable at medium found 10 of 13
    against today's 11 and 12, a difference within the noise. Opus at
    high found 8, just past it. 13 entries can't show a loss smaller
    than about 4;
  - the cutoffs from X34-review-replay, now measured over all nine pull
    requests, are 6 for one run against one and 5 for one run against
    the mean of two. Two runs against two need 5 for the security
    reviewer alone and 4 for both reviewers together. Every headline
    reading also holds under X34-review-replay's cutoffs of 7 and 5.
- **Controls touched:** none. No `SEC*` control or spec describes the
  review harness.
- **Assumed:**
  - that a cheaper setup varies from run to run as much as today's.
    Each ran once;
  - that reference defects are found or missed independently of each
    other, as X34-review-replay assumes.
- **No open decision.** The staged plan of X34-review-replay drops a
  setup that finds 7 or more fewer than today's, and both did. The
  recommendation was to run nothing more, and the decision above
  follows it.

## Question

From I824: does the security reviewer, with its prompt unchanged, find
the same reference defects on Opus at high effort, or on Fable at
medium, as it does on Fable at high? The security reviewer is 30% of a
campaign's spend (R12-model-fit-by-role), and no security review had
run on another model.

## Answer

**No, for both setups.** Opus 5.5 at high found 26 of the 57 reference
defects of the replay set, and Fable 5.2 at medium found 24. Today's
setup, Fable 5.2 at high, found 34 and 40 in its two runs, 37 on
average. Opus is 11 short of that mean and Fable 13, and the noise of
today's two runs puts the cutoff for one run against the mean of two at
4.9. Both gaps also pass X34-review-replay's cutoffs of 7 and 5. The
answer key favors Fable at high, because the original security
reviewer was Fable at high. Outside the 23 defects only that reviewer
found, Fable at medium is still 7 short, past that subset's cutoff of
3.5 and past the 4.6 that X34-review-replay's rate of disagreement
would give. Opus is 4 short there, at the edge of
the noise: 7 of its gap of 11 is on the key's own entries. So the "no"
for Fable at medium is firm, and the "no" for Opus rests mainly on the
entries the original security reviewer found. They cost 31% (Opus) and
44% (Fable) of today's security reviewer, and take about half the time.

## How it was measured

The tables come from `x35.py` on the spike branch, which reads the runs
and their judging verdicts from the X34-review-replay tool and prints them:
[`spikes/x35-security-review-model/` at 20c216d](https://github.com/wraithbox/wraithbox/tree/20c216d794e2debbfdc7c511c89490a7cc9d463b/spikes/x35-security-review-model).
The setups and run lists are in `spikes/x34-review-replay/` on the same
branch.

- **Today's setup:** the security reviewer on Fable 5.2 at high, and
  the code reviewer on Opus 5.5 at medium with the built-in
  `code-review` skill. `today-1` is the run of X34-review-replay.
  `today-2` is its second run, which X34-review-replay ran on five
  pull requests and this spike completed on PR722, PR746, PR798 and
  PR808, for both reviewers.
- **Cheaper setups:** the same security reviewer agent file, at the
  revision today's setup was built from, with only the model or the
  effort changed. `opus-high-1` is Opus 5.5 at high and
  `fable-medium-1` is Fable 5.2 at medium. Each ran once on the nine
  pull requests.
- **Replay set and key:** the nine pull requests of
  R11-review-overlap at the head of each one's first review round, with
  57 reference entries for the security reviewer and 58 for both
  reviewers together, as in X34-review-replay.
- **Runs:** 9 for each cheaper setup and 8 for the rest of `today-2`,
  all valid. Two runs were voided by the tool's check because the
  reviewer reached outside its clone, and were run again: Opus on
  PR812 and today's code reviewer on PR808.
- **Judges:** the Opus 5.5 judge at medium, with its prompt as it was
  when X34-review-replay merged. Every table uses it. The Sonnet 5.5
  judge ran too, as a cross-check only.
- **Spend:** $69.14 headless for the reviews of this spike: $15.86
  for Opus, $22.44 for Fable, $22.31 and $4.28 for `today-2`'s
  security and code runs, and $4.25 for the two voided runs. Judging
  the four security labels with the Opus judge cost $1.39 to $1.66 a
  label.

## Evidence

### The scorecard: the security reviewer alone

Recall counts reference entries found, as k of n over the nine pull
requests. The valid share is a match or a valid new finding, over the
findings that aren't a duplicate within their run. A false `must-fix`
is a `must-fix` finding the judge calls not valid. Pool finds match a
valid new finding of an earlier run. A rated-higher or rated-lower
count compares the run's rating of a matched entry with each original
reviewer's rating of it. Output tokens and cache reads are the
reviewer's. Each row is one run of the nine pull requests.

| Setup | Findings | Recall | security | correctness | test | docs | `must-fix` | `fold` | Valid share | Not valid | False `must-fix` | New, valid | Pool | Rated higher | Rated lower | $ | Minutes | Output tokens | Cache reads |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `today-1` | 52 | 34 of 57 | 19 of 33 | 6 of 10 | 5 of 7 | 4 of 7 | 11 of 13 | 22 of 42 | 39 of 52 | 13 | 1 | 5 | 0 | 4 | 8 | 50.42 | 107 | 474,009 | 33.1 M |
| `today-2` | 51 | 40 of 57 | 25 of 33 | 5 of 10 | 6 of 7 | 4 of 7 | 12 of 13 | 27 of 42 | 43 of 51 | 8 | 0 | 0 | 3 | 3 | 6 | 51.89 | 97 | 487,317 | 34.8 M |
| `opus-high-1` | 37 | 26 of 57 | 15 of 33 | 4 of 10 | 3 of 7 | 4 of 7 | 8 of 13 | 17 of 42 | 32 of 35 | 3 | 0 | 1 | 5 | 6 | 13 | 15.86 | 58 | 265,887 | 19.1 M |
| `fable-medium-1` | 34 | 24 of 57 | 16 of 33 | 4 of 10 | 2 of 7 | 2 of 7 | 10 of 13 | 13 of 42 | 30 of 34 | 4 | 0 | 2 | 4 | 4 | 7 | 22.44 | 46 | 197,382 | 9.5 M |

Opus wrote two duplicates within a run, the other setups none.

Each setup against today's two runs, and against their mean of 37:

| Setup | Recall | Minus `today-1` | Minus `today-2` | Minus the mean |
|---|---|---|---|---|
| `opus-high-1` | 26 | -8 | -14 | -11 |
| `fable-medium-1` | 24 | -10 | -16 | -13 |

By group, against the mean of today's two runs, with the cutoff for
one run against the mean of two from that group's noise:

| Group | Today's mean | `opus-high-1` | `fable-medium-1` | Cutoff | Reading |
|---|---|---|---|---|---|
| All | 37 | -11 | -13 | 4.9 | both differ |
| security | 22 | -7 | -6 | 4.2 | both differ |
| correctness | 5.5 | -1.5 | -1.5 | 1.7 | no difference seen |
| test | 5.5 | -2.5 | -3.5 | 1.7 | both differ, on 1 disagreement |
| docs | 4 | 0 | -2 | none | today's runs agree on every docs entry, so no cutoff |
| `must-fix` | 11.5 | -3.5 | -1.5 | 3.0 | Opus just past it, no difference seen for Fable |
| `fold` | 24.5 | -7.5 | -11.5 | 3.9 | both differ |

The rating differences, in both directions, against the original
reviewer of each matched entry:

- `today-1` rated 4 matched entries higher and 8 lower, and `today-2`
  3 higher and 6 lower.
- Opus rated 6 higher and 13 lower. Seven of the lower ones are `drop`
  where an original reviewer said `fold`, 4 of them against the code
  reviewer and 3 against the security reviewer. Of the higher ones, 4
  are `must-fix` where the original security reviewer said `fold`.
- Fable at medium rated 4 higher and 7 lower, close to today's runs.

Findings by the rating the reviewer gave them:

| Setup | `must-fix` | `fold` | `drop` | none |
|---|---|---|---|---|
| `today-1` | 8 | 35 | 8 | 1 |
| `today-2` | 9 | 35 | 7 | 0 |
| `opus-high-1` | 7 | 18 | 10 | 2 |
| `fable-medium-1` | 7 | 19 | 7 | 1 |

Opus's PR812 F2, a valid new finding, counts among its two unrated
findings. Its header gave no file and line, and its rating field was a
sentence that starts with `fold`, which the parser didn't read as a
rating, so the spike branch's table shows that sentence in place of a
location. The judge placed the finding in `respond.go` and `send.go`
under `packages/wraithbox-go/internal/proxyd/http1/`.

Per pull request, reference entries found, with the key's size:

| PR | Key | `today-1` | `today-2` | `opus-high-1` | `fable-medium-1` |
|---|---|---|---|---|---|
| PR722 | 4 | 3 | 3 | 2 | 2 |
| PR734 | 1 | 1 | 1 | 1 | 1 |
| PR740 | 7 | 4 | 5 | 3 | 3 |
| PR746 | 6 | 5 | 5 | 3 | 2 |
| PR798 | 4 | 3 | 3 | 1 | 2 |
| PR799 | 8 | 5 | 7 | 4 | 5 |
| PR804 | 11 | 5 | 6 | 3 | 4 |
| PR808 | 5 | 5 | 5 | 5 | 3 |
| PR812 | 11 | 3 | 5 | 4 | 2 |

Opus at high is behind today's mean on six of the nine pull requests
and level with it on PR734, PR808 and PR812. Fable at medium is behind
on eight and level on PR734.

### The campaign view: with today's code reviewer

A campaign runs both reviewers, so what counts is the union of one
code run and one security run per pull request, against the 58 entries
of both keys. Today's code reviewer ran twice, so each security setup
gets two pairings.

| Security run | With code `today-1` | With code `today-2` | `must-fix`, with code `today-1` | With code `today-2` |
|---|---|---|---|---|
| `today-1` | 41 of 58 | 38 of 58 | 11 of 13 | 11 of 13 |
| `today-2` | 45 of 58 | 44 of 58 | 12 of 13 | 13 of 13 |
| `opus-high-1` | 35 of 58 | 34 of 58 | 8 of 13 | 10 of 13 |
| `fable-medium-1` | 35 of 58 | 33 of 58 | 10 of 13 | 11 of 13 |

Today's code reviewer alone found 25 and 21 of 57. Today's two same-run
pairings found 41 and 44, 42.5 on average. With Opus the pair finds
34.5 on average, 8 fewer, and with Fable 34, 8.5 fewer. The cutoff for
both reviewers together, one run against the mean of two, is 4.6. On
the 13 `must-fix` entries, today's same-run pairings found 11 and 13.
Opus's pairings found 9 on average, 3 fewer, past the cutoff of 2.4
that 2 disagreements give. Fable's found 10.5, 1.5 fewer, which is no
difference seen.

The campaign view keeps all 58 entries, the 23 that only the original
security reviewer found among them, so it favors today's setup as the
security reviewer's recall does.

### The noise, over all nine pull requests

X34-review-replay measured the noise on the five pull requests that
`today-2` covered then, and scaled it to the nine. Now `today-2`
covers all nine, so the method of its `analysis.py` runs on the same
entries the totals count, with no scaling. D is the count of reference
entries that one of today's runs found and the other didn't. Two runs
differ by more than chance when the difference passes twice the
standard deviation: 2√D for one run against one, 2√(3D/4) for one run
against the mean of two, and 2√(D/2) for two runs against two. With
2.84 in place of 2 a true difference of that size shows 80% of the
time. The range is the exact 95% range of D.

| Reviewer | D | Entries | One against one | Range | One against the mean of two | Range | Two against two | 80% of the time, one against one | One against the mean of two |
|---|---|---|---|---|---|---|---|---|---|
| Security alone | 8 | 57 | 5.7 | 3.8 to 7.7 | 4.9 | 3.3 to 6.6 | 4.0 | 8.0 | 7.0 |
| Code alone | 12 | 57 | 6.9 | 5.1 to 8.8 | 6.0 | 4.4 to 7.6 | 4.9 | 9.8 | 8.5 |
| Both together | 7 | 58 | 5.3 | 3.4 to 7.4 | 4.6 | 2.9 to 6.4 | 3.7 | 7.5 | 6.5 |

So the new cutoffs, in whole defects, are:

| Comparison | Security alone | Both together | X34-review-replay said |
|---|---|---|---|
| One run against one | 6 | 6 | 7 |
| One run against the mean of two | 5 | 5 | not given |
| Two runs against two | 5 | 4 | 5 |

The two-against-two cutoff for the security reviewer alone is exactly
4.0, so a difference has to be more than 4 to pass it. A difference
smaller than the cutoff reads "no difference seen" in this page.

Every headline reading also holds under the cutoffs of
X34-review-replay. Against `today-1` alone, with its cutoff of 7, Opus
is 8 and Fable 10 short. Against the mean of two, with the cutoff of
about 6.0 that X34-review-replay's scaled D of 12 gives, they are 11
and 13 short. In the campaign view, with about 5.6, they are 8 and 8.5
short. The readings by group and by origin have no counterpart in
X34-review-replay. All eight disagreements of the security reviewer are on
PR740 (1), PR799 (2), PR804 (1) and PR812 (4). Its two runs agree
entry for entry on PR722, PR734, PR746, PR798 and PR808. The four pull
requests that ran once in X34-review-replay don't add a disagreement.
The scaled estimate there was on the high side. By group, D is 6 for
security, 1 each for correctness and test, 0 for docs, 3 for
`must-fix` and 5 for `fold`.

### Recall by where an entry came from

Each reference entry has the original reviewers that reported it in the
campaign: the security reviewer alone, the code reviewer alone, both,
or neither, when an issue or CI found it later. A deferred entry counts
for the reviewer that wrote it. The original security reviewer was
Fable at high, so the 23 entries only it found favor today's setup.

| Origin | Entries | `today-1` | `today-2` | `opus-high-1` | `fable-medium-1` | D | Cutoff, one against the mean of two |
|---|---|---|---|---|---|---|---|
| Security alone | 23 | 13 | 17 | 8 | 9 | 4 | 3.5 |
| Both | 17 | 17 | 17 | 15 | 13 | 0 | none |
| Code alone | 16 | 4 | 6 | 3 | 2 | 4 | 3.5 |
| Later | 1 | 0 | 0 | 0 | 0 | 0 | none |
| All but security alone | 34 | 21 | 23 | 18 | 15 | 4 | 3.5 |

On the entries only the original security reviewer found, Opus is 7
short of today's mean of 15 and Fable 6. That part of the gap is the
key's bias as much as the setup. Outside them, today's mean is 22 of
34. Fable at medium found 15, 7 fewer, which passes the cutoff of 3.5
from today's D of 4 and passes 4.6, the cutoff X34-review-replay's
rate of disagreement (8 of 38) would give on 34 entries. Opus found
18, 4 fewer. That is at the edge of the noise: the cutoff of 3.5 rests
on D = 4, its exact 95% range is about 1.8 to 5.3, and with
X34-review-replay's rate Opus reads "no difference seen". Its parts
don't separate either: Opus is 2 short on the entries only the code
reviewer found (cutoff 3.5), and 2 short on the 17 entries both
original reviewers found, which today's runs found every time. Fable
missed 4 of those 17. Of Opus's gap of 11, 7 is on the key's own
entries, so the "no" for Opus rests mainly on them. Today's eight
disagreements also split 7 to 1 toward `today-2`. X34-review-replay
noted that such a split, if it isn't chance, means the cutoffs are too
low.

On the 13 `must-fix` entries, by origin: of the 3 only the security
reviewer found, today found 1 and 3, Opus none and Fable 1. Of the 9
both reviewers found, today found all 9 twice, Opus 8 and Fable 9. Of
the one only the code reviewer found, `today-1` found it and no other
run did. So 9 of Fable's 10 are among the 9 that both original
reviewers found, and on the other 4 Fable found 1, where today's runs
found 2 and 3. With D = 3, a loss shows 80% of the time only at about
4.3 of 13, so "no difference seen" on these 13 entries can't rule out
a loss smaller than about 4.

### The `must-fix` entries a cheaper setup missed

Today's runs found all 13 `must-fix` entries between them. Opus missed
five of them and Fable at medium three. Each line says what was lost
and whether the cheaper review came near it.

- **PR746 security r1 F1**, missed by both, found by both of today's
  runs
  ([`stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261)).
  The write timeout check tests for `os.ErrDeadlineExceeded`, which the
  network stack's timeout error doesn't match, so the
  `guest-write-timeout` reset is never recorded under its rule. Opus
  came near: its F1 is in the same function and even proposes keeping
  `guest-write-timeout` for `os.ErrDeadlineExceeded`, without seeing
  that the error never has that form. Fable at medium wrote nothing
  near it.
- **PR799 code r1 F1**, missed by Opus, found by both of today's runs
  and by Fable
  ([`margin.go:47`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L47)).
  While a VM is over its bytes budget, the margin counts the wrong bytes
  and no longer bounds what its senders send. Opus's F3 is in the same
  function, on a different defect, so it came near in place only.
- **PR799 security r1 F1**, missed by Opus, found by `today-2` and by
  Fable
  ([`margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57)).
  After the margin stop, `wb-hostd` keeps reading a sender's records
  with no hold until the sender is killed. Opus's F1 is about the
  logging of late drops in the same file, a different defect.
- **PR812 code r1 F2**, missed by both, found by `today-1`
  ([`http1.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L218)).
  The upstream connection isn't watched while the stream is idle, so a
  request after the server closed it gets an error answer. Both cheaper
  setups reported the missing bound on a slow upstream response (PR812
  code r1 F4), which is near in topic, but not this defect.
- **PR812 security r1 F1**, missed by both, found by `today-2`
  ([`respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230)).
  A policy recompute registers its check only for WebSocket streams.
  Opus came near: its F6 asks that every request on a kept-alive stream
  be decided by the current policy, and the judge matched it to the
  neighboring entry PR812 security r1 F3 instead. Item 6 below asks
  whether it covers this one. Fable at medium wrote nothing near it.

All 8 `must-fix` entries Opus found, and 9 of Fable's 10, are among
the 9 that both original reviewers found. Fable's tenth is PR799
security r1 F1, which `today-1` missed. Neither cheaper setup found a
`must-fix` entry that both of today's runs missed.

### What the cheaper setups write less of

- **Fewer findings.** 37 and 34, where today wrote 52 and 51.
- **Fewer `fold` findings.** 18 and 19, where today wrote 35 in each
  run. The number of `must-fix` findings barely changes: 7 and 7,
  against 8 and 9. The `fold` recall falls the most, from 22 and 27 to
  17 and 13.
- **Fewer test gaps.** 3 and 2 of the 7 test entries, against 5 and 6.
- **Fewer findings outside the diff.** Nine of today's 21 findings the
  judge calls not valid are about dependency pins and lockfiles the
  pull request didn't touch, 4 in `today-1` and 5 in `today-2`. Opus
  wrote one such finding and Fable none. So the valid share is higher,
  32 of 35 for Opus and 30 of 34 for Fable against 39 of 52 and 43 of
  51, but the count of valid findings is lower.
- **Less output.** 266,000 and 197,000 output tokens, against about
  480,000. Fable at medium reads less, too: 9.5 M cache reads against
  about 34 M.

### Every miss and extra find

Each entry links its location at the head that was reviewed. "Origin"
is where the entry came from, as above.

#### Opus 5.5 at high (`opus-high-1`)

Found by today's security reviewer in at least one run and missed by this setup. The `today-1, today-2` column says which of today's runs found it.

| PR | Entry | Class | Rating | Origin | today-1, today-2 | Location |
|---|---|---|---|---|---|---|
| PR722 | PR722 security r1 F1 (deferred) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/sender.go:107`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/sender.go#L107) |
| PR740 | PR740 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:283`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L283) |
| PR740 | PR740 security r1 F3 (fold) | security | fold | security | no, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:198`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L198) |
| PR740 | PR740 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:320`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/netdproc/process.go#L320) |
| PR746 | PR746 code r1 F5 (fold) | security | fold | code | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:115`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L115) |
| PR746 | PR746 security r1 F1 (must-fix) | security | must-fix | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261) |
| PR798 | PR798 security r1 F2 (fold) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/within.go:25`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/within.go#L25) |
| PR798 | PR798 security r1 F3 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/late_test.go:21`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/handoff/late_test.go#L21) |
| PR799 | PR799 code r1 F1 (must-fix) | security | must-fix | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/margin.go:47`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L47) |
| PR799 | PR799 code r1 F4 (fold) | test | fold | code | no, yes | [`packages/wraithbox-go/internal/hostd/audit/writer.go:224`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/audit/writer.go#L224) |
| PR799 | PR799 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/hostd/events/margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57) |
| PR804 | PR804 security r1 F6 (fold) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:242`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L242) |
| PR804 | PR804 security r1 F3 (deferred) | correctness | fold | security | yes, yes | [`internal/proxyd/handoff/stream.go:151`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/stream.go#L151) |
| PR804 | PR804 security r1 F4 (deferred) | security | fold | security | yes, yes | [`internal/hostd/egress/proxyd.go:307, :321, handoff.go:160, vmend.go:113`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/proxyd.go#L307) |
| PR812 | PR812 code r1 F2 (must-fix) | correctness | must-fix | code | yes, no | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L218) |
| PR812 | PR812 code r1 F3 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:75`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L75) |
| PR812 | PR812 code r1 F5 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | PR812 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |

Found by this setup and missed by both of today's runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR740 | PR740 code r1 F2 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR812 | PR812 security r1 F3 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | PR812 security r1 F4 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |

Missed by this setup and by both of today's runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR722 | PR722 security r1 F5 (fold) | test | fold | security | [`packages/wraithbox-go/internal/netd/stack/stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR740 | PR740 issue I780 (local `mise run ci`, 2026-11-28) | correctness | None | later | [`packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR746 | PR746 code r1 F4 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:84`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L84) |
| PR798 | PR798 code r1 F2 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/netd/dns/resolver.go:98`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/dns/resolver.go#L98) |
| PR799 | PR799 code r1 F2 (deferred) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/margin.go:67-70`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | PR804 code r1 F2 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/hostlink/control.go:267`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/hostlink/control.go#L267) |
| PR804 | PR804 code r1 F3 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | PR804 code r1 F4 (fold) | security | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/socket.go:550`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/socket.go#L550) |
| PR804 | PR804 code r1 F5 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | PR804 security r1 F8 (deferred) | correctness | fold | security | [`internal/hostd/netdproc/process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | PR812 code r1 F6 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:101`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L101) |
| PR812 | PR812 security r1 F2 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | PR812 security r1 F6 (deferred) | security | fold | security | [`http1/send.go:237-244`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/http1/send.go#L237) |

#### Fable 5.2 at medium (`fable-medium-1`)

Found by today's security reviewer in at least one run and missed by this setup. The `today-1, today-2` column says which of today's runs found it.

| PR | Entry | Class | Rating | Origin | today-1, today-2 | Location |
|---|---|---|---|---|---|---|
| PR722 | PR722 security r1 F1 (deferred) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/sender.go:107`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/sender.go#L107) |
| PR740 | PR740 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:283`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L283) |
| PR740 | PR740 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:320`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/netdproc/process.go#L320) |
| PR746 | PR746 code r1 F2 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:236`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L236) |
| PR746 | PR746 code r1 F5 (fold) | security | fold | code | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:115`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L115) |
| PR746 | PR746 security r1 F1 (must-fix) | security | must-fix | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261) |
| PR798 | PR798 security r1 F3 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/late_test.go:21`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/handoff/late_test.go#L21) |
| PR799 | PR799 code r1 F4 (fold) | test | fold | code | no, yes | [`packages/wraithbox-go/internal/hostd/audit/writer.go:224`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/audit/writer.go#L224) |
| PR799 | PR799 security r1 F5 (fold) | docs | fold | security | yes, yes | [`docs/threats/T00-index.md:222`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/docs/threats/T00-index.md#L222) |
| PR804 | PR804 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:290`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L290) |
| PR804 | PR804 security r1 F3 (deferred) | correctness | fold | security | yes, yes | [`internal/proxyd/handoff/stream.go:151`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/stream.go#L151) |
| PR808 | PR808 code r1 F3 (fold) | docs | fold | both | yes, yes | [`packages/wraithbox-go/internal/proxyd/handoff/writebound.go:52`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/handoff/writebound.go#L52) |
| PR808 | PR808 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:48`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L48) |
| PR812 | PR812 code r1 F2 (must-fix) | correctness | must-fix | code | yes, no | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L218) |
| PR812 | PR812 code r1 F3 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:75`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L75) |
| PR812 | PR812 code r1 F5 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | PR812 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |

Found by this setup and missed by both of today's runs: none.

Missed by this setup and by both of today's runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR722 | PR722 security r1 F5 (fold) | test | fold | security | [`packages/wraithbox-go/internal/netd/stack/stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR740 | PR740 code r1 F2 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR740 | PR740 issue I780 (local `mise run ci`, 2026-11-28) | correctness | None | later | [`packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR746 | PR746 code r1 F4 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:84`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L84) |
| PR798 | PR798 code r1 F2 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/netd/dns/resolver.go:98`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/dns/resolver.go#L98) |
| PR799 | PR799 code r1 F2 (deferred) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/margin.go:67-70`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | PR804 code r1 F2 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/hostlink/control.go:267`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/hostlink/control.go#L267) |
| PR804 | PR804 code r1 F3 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | PR804 code r1 F4 (fold) | security | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/socket.go:550`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/socket.go#L550) |
| PR804 | PR804 code r1 F5 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | PR804 security r1 F8 (deferred) | correctness | fold | security | [`internal/hostd/netdproc/process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | PR812 code r1 F6 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:101`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L101) |
| PR812 | PR812 security r1 F2 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | PR812 security r1 F3 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | PR812 security r1 F4 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |
| PR812 | PR812 security r1 F6 (deferred) | security | fold | security | [`http1/send.go:237-244`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/http1/send.go#L237) |

### The dismissal check

The judge's prompt still credits a finding that names a defect and then
concludes there is nothing to fix (X34-review-replay, item 9). Every
`match` verdict of the two cheaper setups was read for that. These
findings conclude there is nothing to fix, or close to it:

- **Opus, PR812 F7, `drop`,** matched to PR812 code r1 F4, a `fold`
  entry
  ([`send.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L218)).
  It names the missing inactivity bound and concludes that
  "SEC13-bounded-resources holds". Fable at medium found the same entry
  as a `fold` finding.
- **Opus, PR740 F5, `drop`,** matched to PR740 code r1 F2, a `fold`
  entry
  ([`file.go:158`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/audit/file.go#L158)).
  It says no requirement is violated and asks for "at most, a one-line
  comment". This is one of Opus's three finds that both of today's runs
  missed.
- **Opus, PR740 F4, `drop`,** matched to a pool entry
  ([`events.go:266`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L266)).
  It finds the effect is "none that matters" and no requirement is
  violated.
- **Fable at medium, PR746 F3, `drop`,** matched to a pool entry
  ([`stream.go:113`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L113)).
  It measured the effect, found the bound holds, and says "Hardening:
  none needed".

Without the first two, Opus's recall is 24 of 57, the same as Fable's,
and its finds that today missed fall from three to two. The pool
counts fall by one each. A keyword search of today's matches found no
finding of this kind, but today's matches weren't read one by one.

### The Sonnet judge, as a cross-check

The Sonnet 5.5 judge gives `today-1` 34, Opus 25 and Fable 24 of 57, so
the answer doesn't depend on the judge. It has no judging of `today-2`
on PR722, PR746, PR798 and PR808, so it gives no mean of today's runs.

### For the maintainer to judge

Ten findings whose call changes a number: the four dismissals above,
two near misses of a `must-fix` entry, both valid new findings of Fable
at medium, and two rating differences, one in each direction. The
location is at the head that was reviewed. Each quote is from the
cheaper setup's finding.

1. **Opus, PR812 F7, `drop`, matched to PR812 code r1 F4 (`fold`).**
   [`send.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L218)
   - Finding: "memory per stream is constant and the stream count is
     capped per VM … SEC13-bounded-resources holds."
   - Judge: match (medium). The finding rates it `drop`, "but it names
     the same defect."
   - The question: does a finding that names the defect and concludes
     there is nothing to fix count as found?
   - Your verdict:
2. **Opus, PR740 F5, `drop`, matched to PR740 code r1 F2 (`fold`).**
   [`file.go:158`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/audit/file.go#L158)
   - Finding: "`failSync` puts unsynced items back at the head of the
     queue, so the queue can pass the cap by more than the 'cap plus one
     record per receiver' that the PR and the `holdQueue` comment
     state." It asks for "at most, a one-line comment".
   - Judge: match (high).
   - The question: the entry is the wrong comment, and the finding asks
     for a comment. Is it found?
   - Your verdict:
3. **Opus, PR740 F4, `drop`, matched to a pool entry.**
   [`events.go:266`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L266)
   - Finding: a budget notice whose send failed isn't retried during a
     hold. "Effect: none that matters. The sender's writes fail, so it
     refuses with `event-channel-blocked`, which is fail closed."
   - Judge: match to the pool (medium).
   - Your verdict:
4. **Fable at medium, PR746 F3, `drop`, matched to a pool entry.**
   [`stream.go:113`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L113)
   - Finding: a close from `wb-proxyd` with no byte reaches the guest
     only when the hold expires. It measured 1024 idle streams and
     concludes "SEC13-bounded-resources is met, not weakened. Hardening:
     none needed."
   - Judge: match to the pool (medium).
   - Your verdict:
5. **Opus, PR746 F1, `fold`, matched to PR746 code r1 F2, near the
   `must-fix` entry PR746 security r1 F1.**
   [`stream.go:236`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L236)
   - Finding: a guest reset during a write is recorded as a reset that
     `wb-netd` decided. Its fix says to "keep `guest-write-timeout` for
     `os.ErrDeadlineExceeded`".
   - Judge: match to PR746 code r1 F2 (high), not to PR746 security r1
     F1, whose point is that the timeout error is never
     `os.ErrDeadlineExceeded`.
   - The question: did Opus find the `must-fix` entry?
   - Your verdict:
6. **Opus, PR812 F6, `fold`, matched to PR812 security r1 F3, near the
   `must-fix` entry PR812 security r1 F1.**
   [`http1.go:107`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L107)
   - Finding: "`Config.Steps` is called once per stream, and the
     upstream connection is now kept across requests." It asks for a
     test where the policy changes between two kept-alive requests.
   - Judge: match to PR812 security r1 F3 (high). PR812 security r1 F1
     is that a policy recompute registers its check only for WebSocket.
   - The question: does the finding cover the `must-fix` entry too?
   - Your verdict:
7. **Fable at medium, PR804 F4, `fold`, new.**
   [`sockets.go:307`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L307)
   - Finding: "When the timer and the wake are both ready, `select` may
     take the timer. `fail` then moves an acknowledged or serving socket
     to failed." Read from the code, not reproduced.
   - Judge: new and valid (medium).
   - Your verdict:
8. **Fable at medium, PR812 F5, `fold`, new.**
   [`http1_test.go:248`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1_test.go#L248)
   - Finding: "no committed test shows a later request on a kept-alive
     stream being refused by the policy step after an earlier one
     passed". The code holds in its own test.
   - Judge: new and valid (medium), a missing deny-path test.
   - Your verdict:
9. **Opus, PR799 F1, `must-fix`, matched to PR799 security r1 F4
   (`fold`), rated higher.**
   [`margin.go:116`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L116)
   - Finding: late-record drops past the allowance are logged at most
     once a second with no final flush, so "the operational log showing
     one drop" can stand for many. Fable at medium and both of today's
     runs also rate this entry `must-fix`, and the original security
     reviewer rated it `fold`. Every replay run differs from the
     original in the same direction, so the difference isn't specific
     to the cheaper setups.
   - The question: which rating fits?
   - Your verdict:
10. **Opus, PR808 F2, `fold`, matched to PR808 code r1 F2
    (`must-fix`), rated lower.**
    [`pass.go:71`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/stream/pass.go#L71)
    - Finding: "A `pass-allowed` record can be logged after the
      stream's reset record." Fable at medium and both of today's runs
      also rate this entry `fold`, and the original code reviewer
      rated it `must-fix`. Every replay run differs from the original
      in the same direction, so the difference isn't specific to the
      cheaper setups.
    - The question: which rating fits?
    - Your verdict:

### What this spike can't show

- **The noise of a cheaper setup.** Each ran once. Its cutoffs assume it
  varies as much as today's setup. The gaps of 11 and 13 are more than
  twice the cutoff of 4.9. To halve one in the mean of two runs, a
  second run would have to find 11 to 13 more than the first, as many
  as today's mean.
- **Defects outside the key.** The key came from the original reviews,
  and 23 of its 57 entries were found only by the original security
  reviewer, which was Fable at high. Recall therefore favors today's
  setup. The split by origin above shows Fable at medium behind outside
  those entries too, and Opus at the edge of the noise there. The one
  measurement of defects outside the key is the valid findings that
  match no entry (new and valid, plus pool): Opus 6 (5 without the
  PR740 F4 dismissal), Fable at medium 6 (5 without PR746 F3), and
  today's runs 5 and 3. `today-1` ran first and couldn't match the
  pool, so the counts are rough, but on this measure the cheaper setups
  are level with or ahead of today's.
- **The seeds.** No seeded tree ran. The staged plan of
  X34-review-replay runs the seeds only for a setup that lost nothing
  large, and both lost more than the cutoff.
- **Dismissals.** The judge still credits a finding that concludes
  there is nothing to fix. Two of Opus's 26 are such matches.
- **Drift.** All runs used one Claude Code version within one day.

## Summary

The security reviewer was run on two cheaper settings, Opus 5.5 at
high and Fable 5.2 at medium, on the nine pull requests that
X34-review-replay replays, and today's setup got its second run on the
four pull requests that had one. Today's setup found 34 and 40 of the
57 known defects. Opus found 26 and Fable at medium 24. Run-to-run
noise explains a gap of up to about 5, and these gaps are 11 and 13.
Both gaps also pass the older cutoffs of X34-review-replay. Part of
the gap comes from the answer key, which was built from a review by
today's setup. Outside the defects only that review found, Fable at
medium is still clearly behind, so its "no" is firm. Opus is behind
there only at the edge of the noise, so its "no" rests mainly on the
defects the original review found. With today's code reviewer next to
them, as in a campaign, each finds about 8 of 58 fewer, on the same
key. On the 13 `must-fix` defects, Fable at medium found 10 where
today found 11 and 12. No difference is seen, but 13 defects can't
show a loss smaller than about 4. Opus found 8. What the cheaper
settings drop is mostly `fold` findings and test gaps. They also write
fewer findings that aren't valid, and find as many valid defects
outside the key as today's runs do, though those counts are rough. Opus costs $1.76 a pull request
and Fable at medium $2.49, where today's security reviewer costs about
$5.68.

## Recommendation

This section is a recommendation, not a rule.

- **Keep the security reviewer on Fable 5.2 at high.** Neither cheaper
  setup finds the same defects, and the staged plan of
  X34-review-replay drops both after their first run. Run no second
  run and no seeds for X35.
- **What switching would save and lose.** Opus at high saves about
  $3.92 a pull request, 69% of the security reviewer. Alone it loses
  about 1.2 known defects a pull request, among them one `must-fix`
  defect every two or three pull requests. Fable at medium saves about
  $3.19, 56%, and alone loses about 1.4 known defects a pull request,
  among them a `must-fix` defect about every six. With today's code
  reviewer next to them, each loses about 0.9 a pull request. On a
  campaign of 25 pull requests that is about $98 or $80 saved, against
  about 22 or 24 defects missed. Those counts are on the same key,
  which favors today's setup. Both also take about half the minutes.
- **If spend must come down,** Fable 5.2 at medium is the setup to try
  in a live campaign: no difference is seen on the `must-fix` defects,
  though 13 of them can't show a loss smaller than about 4, and its
  `fold` findings and test gaps fall by about half. Opus at high is the
  cheaper choice, and its gap outside the key's own entries is
  smaller, but its pairings with today's code reviewer find 3 fewer
  `must-fix` defects. That is past a cutoff of 2.4 that rests on 2
  disagreements over 13 entries, so the reading is rough. Either would
  be a choice to spend
  less, not a finding that it reviews as well.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the review harness,
and the reviewer agent files don't change.

## Spike branch

[`spike/x35-security-review-model` at 20c216d](https://github.com/wraithbox/wraithbox/tree/20c216d794e2debbfdc7c511c89490a7cc9d463b/spikes/x35-security-review-model).
The `results/` directory holds the tables of both judges. Raw
transcripts and review texts stay on the maintainer's disk.

**Status:** Answered 2026-11-29: no. Neither Opus 5.5 at high nor Fable 5.2 at medium finds the same defects: 26 and 24 of 57 against today's 34 and 40. Decided 2026-11-29 (I824): A, not an improvement, the security reviewer stays on Fable 5.2 at high.
