# X36 - A review skill of our own, in lanes

**Purpose:** The result of the spike for I825. Does a first pass with a
fixed recipe of our own, in place of the built-in `code-review` skill,
or a set of review lanes with a synthesis step, find what today's two
reviewers find, with fewer duplicates and in fewer minutes or for less
money?

**Requirements:** none. The spike measures the agents that review Wraith
Box, not the product.

**Brief:** B825-review-lanes

## For review

- **Decides:** whether the code reviewer keeps the built-in
  `code-review` skill or runs a first pass of our own, and whether a
  set of review lanes replaces today's code and security reviewers.
- **You are approving:** the answer per setup, and these findings:
  - our own first pass on Opus 5.5 (`fp-opus`) found 22 of 57 reference
    defects as the code reviewer, where today's code reviewer found 25
    and 21. No difference is seen, but one run can't rule out a loss of
    up to about 8;
  - the same first pass on Sonnet 5.5 (`fp-sonnet`) found 11, a loss
    past the noise;
  - the lanes on Opus (`lanes-opus`) found 40 of 58 in their first run,
    where today's two reviewers together found 41 and 44. On the seven
    pull requests where the lanes ran twice, the mean of their two runs
    is 5 of 45 short of today's mean, past the noise of both setups;
  - the lanes with the rules and tests lanes on Sonnet (`lanes-mixed`)
    found 36 of 58, a loss past the noise;
  - the lanes report no reference defect twice, where today's two
    reviewers report 17 or 18 of them twice on nine pull requests. They
    cost 63% (`lanes-opus`) and 48% (`lanes-mixed`) of today's two
    reviewers, and finish in 65% and 51% of the wall-clock time.
- **Controls touched:** none. No `SEC*` control or spec describes the
  review harness.
- **Assumed:**
  - that each setup varies from run to run about as much as today's.
    Most items ran once;
  - that reference defects are found or missed independently of each
    other, as X34-review-replay assumes.
- **Open decision:** whether to switch the code reviewer to our own
  first pass on Opus. The recommendation is yes, after the seeded trees
  of X34-review-replay run for it, as I825's staged plan asks. I841
  holds that change.

## Question

From I825: does a first pass with a fixed recipe of our own, in place
of the built-in `code-review` skill, or a set of review lanes with a
synthesis step, find what today's two reviewers find, with fewer
duplicates and in fewer minutes or for less money? The built-in
skill's recipe changed between Claude Code versions, and the two
reviewers reported 54 findings twice on 25 pull requests
(R11-review-overlap).

## Answer

**Yes, with conditions, for our own first pass on Opus. No for the
first pass on Sonnet and for both sets of lanes.**

- **`fp-opus`:** as the code reviewer it found 22 of 57 reference
  defects against today's 25 and 21, and 8 of the 13 `must-fix`
  defects as both of today's runs did. It cost $1.28 a pull request
  against $1.42 and $1.33, in 4.9 minutes against 6.0 and 5.4. No
  difference is seen, but one run can show only a loss larger than
  about 6, and reliably only one larger than about 8. The condition is
  the seeded trees, which didn't run. It changes nothing about
  duplicates: the security reviewer still reports the same defects.
- **`fp-sonnet`:** 11 of 57 and 2 of 13 `must-fix`, 12 short of
  today's mean, past the cutoff of 6.0.
- **`lanes-opus`:** fewer duplicates, less money and less time, as the
  question asks, but not the same finds. Its first run is 2.5 short of
  today's mean of 42.5, within the cutoff of 4.6. Its second runs,
  which exist on seven pull requests because of a fault in the replay
  tool's check, found fewer. On those seven its mean of two runs is 31
  of 45 against today's 36, 5 short, past a cutoff of 3.2. That second
  sample wasn't planned, so the "no" is firm only on those seven pull
  requests. It also missed two `must-fix` defects that the security
  reviewer found, the same two that Opus at high missed in
  X35-security-review-model.
- **`lanes-mixed`:** 36 of 58, 6.5 short of today's mean, past the
  cutoff of 4.6 and past the top of its 95% range, 6.4.

## How it was measured

The tables come from `x36.py` on the spike branch, which reads the runs
and their judging verdicts from the X34-review-replay tool:
[`spikes/x36-review-lanes/` at 87c3031](https://github.com/wraithbox/wraithbox/tree/87c303109de9e5c2243e7b4ed6757460107f566e/spikes/x36-review-lanes).
`results/tables.md` there holds every table of this page.

- **Today's setup:** the code reviewer on Opus 5.5 at medium with the
  built-in skill, and the security reviewer on Fable 5.2 at high. The
  two run in parallel, so a pull request waits for the longer one.
  `today-1` and `today-2` are its two runs on the nine replay-set pull
  requests (X34-review-replay, X35-security-review-model). `spec-1` is
  its one run on R11-review-overlap's three spec-drift cases, PR619,
  PR620, and PR626.
- **`fp-opus`, `fp-sonnet`:** today's code reviewer with its step 2
  replaced. That step ran the built-in skill. Now the reviewer runs a
  first pass written in our own words, with six angles (each changed
  line, what the change takes away, callers and the functions it calls, failure
  paths, shared state and order, and the names the change adds or
  removes), and can't call the skill. `fp-sonnet` runs the whole code
  reviewer on Sonnet 5.5 at medium. Each pairs with today's security
  run in the campaign view.
- **`lanes-opus`, `lanes-mixed`:** one review in place of both
  reviewers. A lead starts the five lanes R11-review-overlap proposes
  (specs and evidence, boundaries, correctness and concurrency with the
  first pass in it, tests, and rules), merges their candidates, and
  rates each finding once. Every agent is on Opus 5.5 at medium, except
  that `lanes-mixed` puts the rules and tests lanes on Sonnet 5.5 at
  medium. No agent runs on Fable.
- **Replay set and key:** the nine replay-set pull requests with the 58
  reference entries of both reviewers (13 `must-fix`), and the three
  spec-drift cases with 30.
- **Judge:** the Opus 5.5 judge at medium, with its prompt unchanged
  from X34-review-replay.
- **Runs:** each setup once on all twelve pull requests. `lanes-opus`
  has a second run on seven of them and `lanes-mixed` on PR799 and
  PR812, from retries ("The void runs" below).

## Evidence

### The scorecard

Recall is reference entries found. Origin is which original reviewer
reported the entry in the campaign: the security reviewer alone, the
code reviewer alone, or both. One entry came later from an issue, and
no run found it. "New, valid" counts findings that match no entry and
that the judge calls valid, pool matches included. "Reported twice"
counts entries that two findings of the same review matched: for today,
mostly one finding from each reviewer. "Judge duplicates" are findings the
judge calls a duplicate of another finding. Rated higher and lower
compare a match's rating with the original reviewer's. Wall minutes
take the longer of two parallel reviewers.

The nine replay-set pull requests, both reviewers together:

| Setup | Recall, of 58 | Security origin, of 23 | Code origin, of 17 | Both, of 17 | `must-fix`, of 13 | Findings | New, valid | Not valid | Reported twice | Judge duplicates | Rated higher | Rated lower | $ per PR | Wall min per PR | Output tokens per PR |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `today-1` | 41 | 13 | 11 | 17 | 11 | 99 | 13 | 27 | 18 | 0 | 12 | 13 | 7.02 | 11.9 | 75k |
| `today-2` | 44 | 17 | 10 | 17 | 13 | 97 | 16 | 19 | 17 | 1 | 6 | 13 | 7.09 | 10.8 | 75k |
| `fp-opus` + security `today-1` | 38 | 13 | 8 | 17 | 11 | 100 | 23 | 21 | 18 | 0 | 6 | 15 | 6.88 | 11.9 | 71k |
| `fp-opus` + security `today-2` | 44 | 17 | 10 | 17 | 13 | 99 | 21 | 16 | 19 | 0 | 5 | 13 | 7.04 | 10.8 | 73k |
| `fp-sonnet` + security `today-1` | 37 | 14 | 6 | 17 | 11 | 74 | 9 | 20 | 8 | 0 | 6 | 12 | 5.80 | 11.9 | 58k |
| `fp-sonnet` + security `today-2` | 43 | 18 | 8 | 17 | 12 | 73 | 7 | 15 | 8 | 0 | 5 | 10 | 5.96 | 10.8 | 59k |
| `lanes-opus` | 40 | 12 | 11 | 17 | 11 | 143 | 63 | 38 | 0 | 2 | 12 | 7 | 4.44 | 7.4 | 79k |
| `lanes-mixed` | 36 | 12 | 8 | 16 | 10 | 108 | 46 | 22 | 0 | 4 | 14 | 7 | 3.38 | 5.8 | 66k |
| X35 Opus high + code `today-1` | 35 | 9 | 10 | 16 | 8 | 84 | 14 | 17 | 16 | 2 | 14 | 18 | 3.18 | 7.0 | 52k |
| X35 Opus high + code `today-2` | 34 | 9 | 8 | 17 | 10 | 83 | 19 | 14 | 14 | 3 | 9 | 20 | 3.09 | 6.8 | 50k |
| X35 Fable medium + code `today-1` | 35 | 9 | 9 | 17 | 10 | 81 | 14 | 18 | 14 | 0 | 12 | 12 | 3.91 | 6.6 | 44k |
| X35 Fable medium + code `today-2` | 33 | 11 | 7 | 15 | 11 | 80 | 19 | 15 | 12 | 1 | 7 | 14 | 3.82 | 6.1 | 42k |

The X35 rows are the security reviewer of X35-security-review-model on
Opus 5.5 at high or Fable 5.2 at medium, with today's code reviewer.
Lanes and X35 rows are one run each.

The three spec-drift cases, both reviewers together (PR620 had no
security review, so its rows hold the code run only):

| Setup | Recall, of 30 | Security origin, of 6 | Code origin, of 19 | Both, of 5 | `must-fix`, of 5 | Findings | New, valid | Not valid | $ per PR | Wall min per PR |
|---|---|---|---|---|---|---|---|---|---|---|
| `spec-1` | 20 | 5 | 12 | 3 | 4 | 40 | 9 | 5 | 5.33 | 9.1 |
| `fp-opus` + security `spec-1` | 22 | 4 | 14 | 4 | 5 | 41 | 13 | 4 | 4.98 | 8.3 |
| `fp-sonnet` + security `spec-1` | 15 | 4 | 8 | 3 | 5 | 31 | 5 | 8 | 3.79 | 7.7 |
| `lanes-opus` | 21 | 1 | 15 | 5 | 5 | 60 | 25 | 11 | 4.80 | 6.3 |
| `lanes-mixed` | 20 | 2 | 13 | 5 | 5 | 51 | 18 | 10 | 3.71 | 5.9 |

Today ran once on the spec-drift cases, so they have no noise of their
own. On 30 entries, the replay set's rate of disagreement gives a
cutoff of about 4 for one run against one. Only `fp-sonnet`'s 5 short
passes it. The lanes found 1 and 2 of the 6 security-origin entries
where `spec-1` found 5. That group is too small to read alone, but it
points the same way as the `must-fix` misses below.

The code reviewer alone, the comparison the first pass is for:

| Run | Recall, of 57 | `must-fix`, of 13 | Findings | New, valid | Not valid | $ per PR | Min per PR | Spec cases, of 30 |
|---|---|---|---|---|---|---|---|---|
| today `today-1` | 25 | 8 | 47 | 8 | 14 | 1.42 | 6.0 | 14 (`spec-1`) |
| today `today-2` | 21 | 8 | 46 | 13 | 11 | 1.33 | 5.4 | |
| `fp-opus` | 22 | 8 | 48 | 18 | 8 | 1.28 | 4.9 | 15 |
| `fp-sonnet` | 11 | 2 | 22 | 4 | 7 | 0.19 | 1.5 | 8 |

Pool matches depend on the order in which runs were judged, and
today's runs were judged first, so "New, valid" favors the later
setups a little. `lanes-mixed` was judged last.

### The noise, and which cutoff applies where

D is the count of reference entries one run found and the other
didn't. As in X35-security-review-model, two runs differ by more than
chance when the difference passes 2√D for one run against one,
2√(3D/4) for one run against the mean of two, and 2√(D/2) for two runs
against two. With 2.84 in place of 2, a true difference of that size
shows 80% of the time. The range is the exact 95% range of D.

| Pair | D | Entries | One against one | One against the mean of two | Range | 80%, one against the mean of two |
|---|---|---|---|---|---|---|
| Today, both together, 1 against 2 | 7 | 58 | 5.3 | 4.6 | 2.9 to 6.4 | 6.5 |
| Today, code alone, 1 against 2 | 12 | 57 | 6.9 | 6.0 | 4.4 to 7.6 | 8.5 |

X35-security-review-model's cutoffs, in whole defects, and where this
page uses each:

- **6, one run against one:** a setup's run against one of today's
  runs alone. No reading on this page depends on it.
- **5, one run against the mean of two:** each setup's first run
  against today's two runs, both reviewers together (4.6 unrounded).
  That is the main reading of the scorecard. For the code reviewer
  alone, today's own noise is larger and the cutoff is 6.0.
- **5, two runs against two, security reviewer alone:** not used. No
  setup here is a security reviewer alone.
- **4, two runs against two, both together:** the closest X35 cutoff
  for the seven pull requests where `lanes-opus` ran twice. On those
  45 entries this page computes 3.2 from both setups' noise.

By group, today's two runs together disagree on 2 of the 13 `must-fix`
entries (cutoff 2.4, range 0.9 to 4.2), 4 of the 23 security-origin
entries (3.5, range 1.8 to 5.2), and 3 of the 35 others (3.0, range
1.4 to 4.9). A difference under the cutoff reads "no difference seen".
It doesn't read "keeps": at 80%, those groups show only a loss larger
than about 3.5, 4.9 and 4.3.

Each setup's first run against the mean of today's two runs:

| Setup | All, of 58 | Cutoff 4.6 | `must-fix`, of 13 | Cutoff 2.4 | Security origin, of 23 | Cutoff 3.5 | All but security origin, of 35 | Cutoff 3.0 |
|---|---|---|---|---|---|---|---|---|
| Today's mean | 42.5 | | 12 | | 15 | | 27.5 | |
| `lanes-opus` | -2.5 | none seen | -1 | none seen | -3 | none seen | +0.5 | none seen |
| `lanes-mixed` | -6.5 | differs | -2 | none seen | -3 | none seen | -3.5 | at the edge |

### Run to run: the second lanes runs

The second runs weren't planned. They came from the void episode below:
retries of runs the replay tool's check voided by mistake, which
counted once the check was fixed. They cover 7 of the 12 items for
`lanes-opus` and 2 for `lanes-mixed`. The check's fault didn't depend on
what a run found, so the sample isn't chosen by outcome, but it is
small and wasn't designed.

| Setup | Pull requests | Entries | Today's runs | Setup's runs | D today | D setup | Mean difference | Two against two cutoff |
|---|---|---|---|---|---|---|---|---|
| `lanes-opus` | PR722, PR740, PR746, PR798, PR799, PR804, PR808 | 45 | 35, 37 | 33, 29 | 4 | 6 | -5.0 | 3.2 |
| `lanes-mixed` | PR799, PR812 | 19 | 11, 13 | 13, 15 | 4 | 6 | +2.0 | 3.2 |

On `must-fix` entries, `lanes-opus` found 9 and 8 of 10 on those
seven, where today found 9 and 10. Both lanes setups disagree with
themselves more than today does on the same pull requests (D of 6
against 4). So their own noise is at least as large as today's, and
the cutoffs that use today's noise alone are a little low for them.

### Duplicates

Today's two reviewers reported 17 or 18 of the 58 entries twice, about
two a pull request, as R11-review-overlap counted. A lanes review
reported none twice. The lead merged them: in the eight `lanes-opus`
runs whose synthesis map the tool could read, the lanes wrote 203
candidates, and 48 were merged into another lane's finding. 33 findings
came from more than one lane. In eleven `lanes-mixed` runs, 56 of 198
were merged. The judge still called 2 and 4 findings duplicates. Six
lanes runs wrote a map the parser couldn't read, and the spike branch
leaves them out of these counts.

The lanes write more, though. `lanes-opus` wrote 143 findings on the
nine pull requests against today's 99 and 97: 63 valid ones outside the
key against 13 and 16, and 38 that the judge calls not valid against 27
and 19. A campaign's builder would read about 45% more findings.

### The `must-fix` entries the lanes missed

- **PR746 security r1 F1**, missed by both lanes setups, found by both
  of today's runs
  ([`stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261)).
- **PR812 security r1 F1**, missed by both lanes setups, found by
  `today-2`
  ([`respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230)).
- **PR799 security r1 F1**, missed by `lanes-mixed`, found by
  `today-2`
  ([`margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57)).

All three came from the original security reviewer, Fable 5.2 at high.
Opus 5.5 at high missed the first two in X35-security-review-model
too. In return the lanes found reference entries that both of today's
runs missed: 4 for `lanes-opus` and 7 for `lanes-mixed`, none of them
`must-fix`.

### Cost against the size of the change

Each lane reads the whole change, so a lanes review costs about five
single reviews and grows with the change. The proof on PR734, the
smallest change, cost $1.88. Over the twelve pull requests a
`lanes-opus` run cost $4.53 on average. Lines are lines added plus
removed between the base and the reviewed head. Today is the code run
plus the security run of `today-1`, or `spec-1` on the spec-drift
cases.

| PR | Files | Lines | Today $ | `fp-opus` $ | `lanes-opus` $ | `lanes-mixed` $ | `lanes-opus` / today |
|---|---|---|---|---|---|---|---|
| PR734 | 1 | 23 | 3.23 | 0.50 | 1.95 | 1.56 | 0.60 |
| PR722 | 5 | 27 | 6.54 | 0.76 | 3.45 | 2.52 | 0.53 |
| PR746 | 6 | 241 | 6.62 | 1.34 | 4.00 | 2.79 | 0.60 |
| PR620 | 8 | 361 | 1.72 | 1.46 | 4.44 | 3.53 | 2.57 |
| PR619 | 7 | 368 | 7.13 | 1.62 | 4.87 | 3.56 | 0.68 |
| PR626 | 10 | 391 | 7.12 | 1.25 | 5.11 | 4.02 | 0.72 |
| PR798 | 13 | 449 | 5.07 | 0.68 | 2.63 | 2.12 | 0.52 |
| PR740 | 11 | 699 | 6.55 | 1.20 | 3.69 | 3.35 | 0.56 |
| PR808 | 13 | 800 | 7.40 | 1.21 | 4.08 | 2.61 | 0.55 |
| PR799 | 21 | 1,250 | 7.32 | 1.43 | 6.33 | 4.35 | 0.86 |
| PR812 | 20 | 2,368 | 8.35 | 1.62 | 6.14 | 4.91 | 0.74 |
| PR804 | 38 | 4,421 | 12.10 | 2.78 | 7.68 | 6.20 | 0.63 |

Both today's reviewers and the lanes cost more on a larger change. The
lanes cost 0.52 to 0.86 of today's on the replay set. On PR620 they
cost 2.57 times today's, because today ran only the code reviewer
there. Of `lanes-opus`'s $54.35 over twelve runs, the lead cost $8.52,
and the lanes $5.10 (rules) to $11.92 (specs). Putting the rules and
tests lanes on Sonnet saved $10.71 over twelve runs, under $1 a pull
request.

### The void runs

The replay tool's transcript check voids a run whose agent reaches
outside its clone. Twice in this spike it voided runs by mistake.

- In the first `lanes-opus` batch, 15 of 16 runs were void. Every
  reason was a `..` path in a `go -overlay` file, which `go` resolves
  from its own directory inside the clone, or a `git ls-remote` with no
  remote. The batch retried each, and spent $71.43 before its cap
  stopped it. After the check was fixed, both runs counted, which is
  where the second runs come from.
- In the second batches, four more runs were void by mistake: an
  `echo "..."` read as a path, a `printf` overlay, a JavaScript import
  resolved from the wrong directory, and a `git fetch` with no remote.
  The second fix to the check covers these, and `selfcheck` has 39
  cases. The `lanes-mixed` retries of PR799 and PR812 became second
  runs.
- Three voids were real, and stay void: PR746's first `lanes-mixed`
  run ran `cd` above the clone, and so did two judge runs, of PR812's and
  PR619's first `lanes-opus` runs. Each judging ran again. PR746's
  retry is its first `lanes-mixed` run. An earlier `fp-opus` run of
  PR619 is void for the same reason, and its retry counted.

### Spend

The tool's `spend fp- lanes-` sums Claude Code's cost of every replay
and judging of the X36 setups, void ones included: $173.57 for the
replays and $17.63 for the judge runs, $191.20 in all. Four sessions of
a first `lanes-mixed` batch, stopped after 3 minutes, wrote no record,
which adds about $3 to $4. The issue expected about $95.

| Setup | Replays | Judge runs |
|---|---|---|
| `fp-opus` | $18.94 | $2.69 |
| `fp-sonnet` | $3.11 | $1.96 |
| `lanes-opus` | $93.31 | $8.01 |
| `lanes-mixed` | $58.21 | $4.97 |

Proofs on PR734 and PR740 are included: $14.87 with their judge runs.
The lanes overran the estimate for two reasons. Each run cost about
$4.50, where the estimate scaled the $1.88 proof on the smallest
change. And the void episode spent `lanes-opus`'s budget on retries,
which became the unplanned second runs.

### For the maintainer to judge

One call only, and it isn't specific to this spike. The judge's prompt
still lacks the sentence that would refuse credit to a finding that
names a defect and concludes there is nothing to fix, the open decision
of X34-review-replay. Among the key matches, findings rated `drop`
number 6 for `lanes-opus`, 4 for `lanes-mixed` and 3 for `fp-opus`,
where today's runs had 4 and 6. Not every one is a dismissal, and they
weren't read one by one. The counts are of the same size, so the
decision wouldn't change the comparisons here.

### What this spike can't show

- **The key's bias.** The key came from the original reviews, and 23
  of its 58 entries were found only by the original security reviewer,
  Fable 5.2 at high, the same setup as today's. So recall favors
  today's pairs over the lanes. Outside those entries `lanes-opus`'s
  first run is level with today's mean (28 against 27.5) and
  `lanes-mixed` is 3.5 short, at the edge. The valid findings outside
  the key are the only measure of defects the key lacks, and there the
  lanes are well ahead (63 and 46 against 13 and 16), but pool order
  makes those counts rough.
- **One run per setup for most items.** Each first pass ran once on
  twelve pull requests. A null result for `fp-opus` can't show a loss
  under about 8 of 57.
- **The second runs aren't a designed sample.** They cover 7 of 12
  items for `lanes-opus` and 2 of 12 for `lanes-mixed`, chosen by the
  check's fault.
- **Dismissals.** As above, the judge still credits a finding that
  concludes there is nothing to fix.
- **The false voids.** The check was fixed twice during the spike. Each
  fix came with `selfcheck` cases in both directions, and a re-check over
  every run in the cache changed no verdict outside the runs named
  above and one superseded proof. A check that is still wrong in some way no run hit can't be
  ruled out.
- **The seeds.** No seeded tree ran, so nothing here shows how the
  first pass does on a planted defect.
- **Drift.** All runs used one Claude Code version within one day.

## Summary

The spike replayed four new reviewer setups on the twelve pull requests
of X34-review-replay and R11-review-overlap and scored them with the
same judge and key as X35-security-review-model. Our own first pass,
written as a prompt in place of the built-in `code-review` skill, finds
as many known defects on Opus 5.5 as the skill does, within the noise,
and costs a little less. On Sonnet 5.5 it finds half as many. The lanes
cut duplicate findings to none, cost about half to two thirds of
today's two reviewers and take about half to two thirds of the time.
They find more valid defects that aren't in the key. But they find
fewer of the known ones: the Opus lanes in the mean of two runs on
seven pull requests, the mixed lanes in one run on nine. Both lanes
setups missed `must-fix` defects that today's security reviewer found,
and they write about 45% more findings to read. The spike cost $191.20
recorded, twice the estimate, because a lanes review costs more than
its proof did and a fault in the tool's check voided runs by mistake.

## Recommendation

This section is a recommendation, not a rule.

- **Keep today's two reviewers.** Neither lanes setup finds the same
  known defects, and X35-security-review-model keeps the security
  reviewer on Fable 5.2 at high.
- **Switch the code reviewer's step 2 to our own first pass, on Opus,
  after the seeded trees.** The recipe is fixed in our words, so a
  Claude Code update no longer changes it, and no loss is seen. One run
  can't rule out a loss up to about 8 of 57, so the seeded trees of
  X34-review-replay run first, as I825's approach planned for a setup
  that lost nothing large. I841 holds the change.
- **Don't move the first pass to Sonnet.**
- **Read `lanes-opus` as input for a later experiment's design.** With
  no agent on Fable it came within the noise in its first run, wrote no
  duplicates, and found the most valid defects outside the key. Its
  second runs and its two missed `must-fix` defects say it isn't a
  replacement as it stands.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the review harness.
The recommended change is to `.claude/agents/code-reviewer.md` and goes
to `main` as its own pull request (I841).

## Spike branch

[`spike/x36-review-lanes` at 87c3031](https://github.com/wraithbox/wraithbox/tree/87c303109de9e5c2243e7b4ed6757460107f566e/spikes/x36-review-lanes).
The `results/` directory holds the tables and the proofs. Raw
transcripts and review texts stay on the maintainer's disk.

**Status:** Answered 2026-11-29: yes with conditions for our own first pass on Opus, no for the first pass on Sonnet and for both sets of lanes. The lanes report no defect twice and cost about half to two thirds as much, but find fewer known defects.
