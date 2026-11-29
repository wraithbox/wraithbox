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

- **Decided 2026-11-29 (I825):** not an improvement. Today's two
  reviewers and the built-in `code-review` skill stay, no setup of this
  spike is adopted, and I841 is closed as not planned. `lanes-opus` stays only as possible input
  for a later experiment's design.
- **You are approving:** the answer per setup, and these findings:
  - our own first pass on Opus 5.5 (`fp-opus`) found 22 of 57 reference
    defects as the code reviewer, where today's code reviewer found 25
    and 21. No difference is seen, but one run can't rule out a loss of
    8.5, over a third of the 23 today's code reviewer finds on average;
  - the same first pass on Sonnet 5.5 (`fp-sonnet`) found 11, a loss
    past the noise;
  - the lanes on Opus (`lanes-opus`) found 40 of 58 in their first run,
    where today's two reviewers together found 41 and 44. On the seven
    pull requests where the lanes ran twice, the mean of their two runs
    is 5 of 45 short of today's mean, past the noise of both setups;
  - the lanes with the rules and tests lanes on Sonnet (`lanes-mixed`)
    found 36 of 58 in their first run, past the cutoff, but the reading
    depends on which run counts as the first;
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
- **Left out of I825's approach, with the maintainer's agreement:** the
  seeded trees, and the list of about ten findings for the maintainer
  to judge ("Departures from the approach").

## Question

From I825: does a first pass with a fixed recipe of our own, in place
of the built-in `code-review` skill, or a set of review lanes with a
synthesis step, find what today's two reviewers find, with fewer
duplicates and in fewer minutes or for less money? The built-in
skill's recipe changed between Claude Code versions, and the two
reviewers reported 54 findings twice on 25 pull requests
(R11-review-overlap).

## Answer

**No. This spike's setups don't improve on today's two reviewers.**
That is the maintainer's reading (I825) of the answers by
setup: yes with conditions for our own first pass on Opus, and the
conditions aren't met. No for the first pass on Sonnet and for the
lanes on Opus. For the lanes with two lanes on Sonnet, no on weaker
evidence.

- **`fp-opus`:** as the code reviewer it found 22 of 57 reference
  defects against today's 25 and 21, and 8 of the 13 `must-fix`
  defects as both of today's runs did. It cost $1.28 a pull request
  against $1.42 and $1.33, in 4.9 minutes against 6.0 and 5.4. No
  difference is seen. One run shows only a loss larger than 6.0, and
  reliably only one larger than 8.5, which is over a third of the 23
  that today's code reviewer finds on average. The conditions for a
  yes are a second run or the seeded trees, and neither ran.
- **`fp-sonnet`:** 11 of 57 and 2 of 13 `must-fix`, 12 short of
  today's mean, past the cutoff of 6.0.
- **`lanes-opus`:** fewer duplicates, less money and less time, as the
  question asks, but not the same finds. Its first run is 2.5 short of
  today's mean of 42.5, within the cutoff of 4.6. Its second runs,
  which exist on seven pull requests because of a fault in the replay
  tool's check, found fewer. On those seven its mean of two runs is 31
  of 45 against today's 36, 5.0 short. The cutoff is 3.2, with a range
  of 1.8 to 4.6 and an 80% value of 4.5, so the 5.0 is past even the
  top of the range. That second sample wasn't planned, and the "no"
  rests on it alone: past the noise on those seven pull requests.
- **`lanes-mixed`:** 36 of 58 in its first run, 6.5 short of today's
  mean, past the cutoff of 4.6. The reading depends on which run of
  PR799 and PR812 counts as the first. With the mean of both runs there
  it is 37 of 58, 5.5 short, past the cutoff and inside its range of 2.9
  to 6.4. With the retries as the first runs it is 38, 4.5 short, under
  the cutoff.

The `must-fix` defects the lanes missed don't count toward the "no".
Today's first run missed as many ("The `must-fix` entries each review
missed").

## How it was measured

The tables come from `x36.py` on the spike branch, which reads the runs
and their judging verdicts from the X34-review-replay tool:
[`spikes/x36-review-lanes/` at 1d42ce9](https://github.com/wraithbox/wraithbox/tree/1d42ce94ef51ac9f98c8a76144a6a89e1a28100a/spikes/x36-review-lanes).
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
  spec-drift cases with 30. The 58 are the union over both reviewers'
  heads. The code reviewer alone is scored against the 57 entries at the
  code review heads: PR734's security entry is at the security review's
  head 40019502, not at the code review's head b65a31ef, so the
  code-alone key has 22 security-origin entries, not 23.
- **Judge:** the Opus 5.5 judge at medium, with its prompt unchanged
  from X34-review-replay.
- **Runs:** each setup once on all twelve pull requests. `lanes-opus`
  has a second run on seven of them and `lanes-mixed` on PR799 and
  PR812, from retries ("The void runs" below). A setup's first run is
  its first valid run by start time, the same rule for every setup.

### Departures from the approach

I825's approach asks for two steps this spike didn't take. The
maintainer agreed to leave both out.

- **The seeded trees.** The approach runs the twelve seeded trees of
  X34-review-replay for a setup that lost nothing large, which is
  `fp-opus`. They didn't run. X34-review-replay built and checked the
  twelve seeds but reviewed none, so no run of today's reviewers on
  them exists to compare with, and `x34.py` has no mode that replays a
  review on a seed's ref. The step would need that mode and a scorer
  for planted defects, a few hours of agent work, and then a run of
  today's code reviewer on the twelve seeds (about $17), the same for
  `fp-opus` (about $15), and judging (about $5): about $40, or about
  $55 with a second run of today's. Seeded trees measure how a setup
  does on planted defects, not how much it varies from run to run, so
  they wouldn't have tested the first assumption above either.
- **About ten findings for the maintainer to judge.** "Calls that rest
  on the judge alone" below says what that leaves unchecked.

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
where `spec-1` found 5, and 5 of the 5 `must-fix` entries where
`spec-1` found 4. Both groups are too small to read alone.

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
than about 3.5, 4.9 and 4.3. A difference past the cutoff reads
"differs", and "inside the range" when it doesn't pass the top of the
cutoff's range, whichever way it goes.

Each setup's first run against the mean of today's two runs:

| Setup | All, of 58 | Cutoff 4.6 | `must-fix`, of 13 | Cutoff 2.4 | Security origin, of 23 | Cutoff 3.5 | All but security origin, of 35 | Cutoff 3.0 |
|---|---|---|---|---|---|---|---|---|
| Today's mean | 42.5 | | 12 | | 15 | | 27.5 | |
| `lanes-opus` | -2.5 | none seen | -1 | none seen | -3 | none seen | +0.5 | none seen |
| `lanes-mixed` | -6.5 | differs | -2 | none seen | -3 | none seen | -3.5 | differs, inside the range |

`lanes-mixed`'s -6.5 depends on which run is its first on PR799 and
PR812: -5.5 with the mean of both runs there, past the cutoff and
inside the range, and -4.5 with the retries as the first runs, under
the cutoff.

### Run to run: the second lanes runs

The second runs weren't planned. They came from the void episode below:
retries of runs the replay tool's check voided by mistake, which
counted once the check was fixed. They cover 7 of the 12 items for
`lanes-opus` and 2 for `lanes-mixed`. The check's fault didn't depend on
what a run found, so the sample isn't chosen by outcome, but it is
small and wasn't designed.

The cutoff is 2√((D today + D setup)/4). Its range takes both D at the
low or the high end of their exact 95% ranges, and the 80% value uses
2.84 in place of 2.

| Setup | Pull requests | Entries | Today's runs | Setup's runs | D today | D setup | Mean difference | Cutoff | Range | 80% |
|---|---|---|---|---|---|---|---|---|---|---|
| `lanes-opus` | PR722, PR740, PR746, PR798, PR799, PR804, PR808 | 45 | 35, 37 | 33, 29 | 4 | 6 | -5.0 | 3.2 | 1.8 to 4.6 | 4.5 |
| `lanes-mixed` | PR799, PR812 | 19 | 11, 13 | 13, 15 | 4 | 6 | +2.0 | 3.2 | 1.9 to 4.4 | 4.5 |

`lanes-opus`'s -5.0 is past the cutoff, the top of its range and the
80% value. `lanes-mixed`'s +2.0 on two pull requests is under the
cutoff. Both lanes setups disagree with themselves more than today does
on the same pull requests (D of 6 against 4). So their own noise is at
least as large as today's, and the cutoffs that use today's noise alone
are a little low for them.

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
nine pull requests against today's 99 and 97: 63 that the judge calls
valid outside the key against 13 and 16, and 38 that it calls not
valid against 27 and 19. A campaign's builder would read about 45% more
findings.

### The `must-fix` entries each review missed

Both reviewers together, on the nine replay-set pull requests unless
the row says otherwise:

| Review | Found | Missed |
|---|---|---|
| `today-1` | 11 of 13 | PR799 security r1 F1, PR812 security r1 F1 |
| `today-2` | 13 of 13 | none |
| `fp-opus` + security `today-1` | 11 of 13 | PR799 security r1 F1, PR812 security r1 F1 |
| `lanes-opus` run 1 | 11 of 13 | PR746 security r1 F1, PR812 security r1 F1 |
| `lanes-opus` run 2, seven pull requests | 8 of 10 | PR746 security r1 F1, PR799 security r1 F1 |
| `lanes-mixed` run 1 | 10 of 13 | PR746 security r1 F1, PR799 security r1 F1, PR812 security r1 F1 |
| `lanes-mixed` run 2, PR799 and PR812 | 4 of 5 | PR799 code r1 F1 |
| `spec-1`, spec-drift cases | 4 of 5 | PR626 code r1 F1 |
| `lanes-opus` and `lanes-mixed`, spec-drift cases | 5 of 5 each | none |

These are observations, and no difference is seen. Today's own two runs
disagree on 2 of the 13, and the cutoff is 2.4. `today-1` missed two,
as `lanes-opus` did in its first run. `lanes-opus` found PR799 security
r1 F1, which `today-1` missed, and `lanes-mixed`'s second runs found
both PR799 and PR812 security r1 F1. PR746 security r1 F1, which both
lanes setups missed in every run and both of today's runs found, is at
[`stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261).
Opus 5.5 at high missed it too in X35-security-review-model.

The lanes also found reference entries that both of today's runs
missed: 4 for `lanes-opus` and 7 for `lanes-mixed`, none of them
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
  remote. The batch retried each, and spent $71.43 before its cap of
  $50 stopped it: the batch starts no session once the cap is reached,
  and the sessions already running finish. After the check was fixed, both runs counted, which
  is where the second runs come from.
- In the second batches, four more runs were void by mistake: an
  `echo "..."` read as a path, a `printf` overlay, a JavaScript import
  resolved from the wrong directory, and a `git fetch` with no remote.
  The second fix to the check covers these. In review the `printf`
  rule was narrowed: it now needs the overlay's `"Replace":` key and
  ignores a `..` inside a command substitution, and `selfcheck` has 41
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
which adds about $3 to $4. The issue expected about $95. Review round 1
ran nothing new.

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

### Calls that rest on the judge alone

I825's approach asked for about ten findings for the maintainer to
judge. The maintainer chose on 2026-11-29 not to judge them, as with
X35-security-review-model. So two kinds of count on this page rest on
the Opus judge alone, and nobody else checked them:

- the valid findings outside the key: 63 and 46 for the lanes, 13 and
  16 for today. These are the only measure of defects the key lacks;
- the reference matches by findings rated `drop`, which may be
  dismissals: a finding that names a defect and concludes there is
  nothing to fix. The judge's prompt still credits those, the open
  decision of X34-review-replay. Both reviewers together, `today-1`
  has 4 such matches and `today-2` 6, `lanes-opus` 6, `lanes-mixed` 4,
  and `fp-opus` as the code reviewer 3. They weren't read one by one.

### What the scorecard can't measure

The maintainer named this cost when deciding. The built-in
`code-review` skill improves with each Claude Code update, at no cost
to us. A prompt of our own, the first pass or the lanes, has
to be kept up by us, and misses those improvements. The spike puts no
number on this. It counts against every setup but today's.

### What this spike can't show

- **The key's bias.** The key came from the original reviews, and 23
  of its 58 entries were found only by the original security reviewer,
  Fable 5.2 at high, the same setup as today's. So recall favors
  today's pairs over the lanes. Outside those entries `lanes-opus`'s
  first run is level with today's mean (28 against 27.5) and
  `lanes-mixed` is 3.5 short, past the cutoff and inside its range. The
  valid findings outside the key would show defects the key lacks, but
  they rest on the judge alone and on pool order.
- **One run per setup for most items.** Each first pass ran once on
  twelve pull requests. A null result for `fp-opus` can't reliably show
  a loss under 8.5 of 57, over a third of today's code reviewer's finds.
- **The second runs aren't a designed sample.** They cover 7 of 12
  items for `lanes-opus` and 2 of 12 for `lanes-mixed`, chosen by the
  check's fault.
- **Dismissals.** As above, the judge still credits a finding that
  concludes there is nothing to fix.
- **The false voids.** The check was fixed twice during the spike, and
  once more in review. Each fix came with `selfcheck` cases in both
  directions, and a re-check over every run whose setup is on the
  spike branch changed no verdict outside the runs named above and one
  superseded proof. A check that is still wrong in some way no run hit
  can't be ruled out.
- **The seeds.** No seeded tree ran, so nothing here shows how the
  first pass does on a planted defect.
- **Drift.** All runs used one Claude Code version within one day.

## Summary

The spike replayed four new reviewer setups on the twelve pull requests
of X34-review-replay and R11-review-overlap and scored them with the
same judge and key as X35-security-review-model. Our own first pass,
written as a prompt in place of the built-in `code-review` skill, shows
no difference from the skill on Opus 5.5 and costs about $0.10 a pull
request less. One run can't rule out a loss of a third of what the
skill finds. On Sonnet 5.5 it finds half as many. The lanes cut
duplicate findings to none, cost about half to two thirds of today's
two reviewers and take about half to two thirds of the time. They find
fewer of the known defects: the Opus lanes in the mean of two runs on
seven pull requests, past the noise there, and the mixed lanes in one
run on nine, a reading that depends on which run counts. They write
about 45% more findings to read, and the judge calls more of them valid
outside the key, which nobody else checked. The spike cost $191.20
recorded, twice the estimate, because a lanes review costs more than
its proof did and a fault in the tool's check voided runs by mistake.

## Recommendation

This section is a recommendation, not a rule.

- **Keep today's two reviewers.** The lanes on Opus find fewer known
  defects on the seven pull requests where they ran twice, past the
  noise there, and the lanes with two lanes on Sonnet are no better
  placed. That rests on one unplanned comparison, so the case against
  the lanes is a weak one. X35-security-review-model keeps the
  security reviewer on Fable 5.2 at high.
- **Keep the built-in `code-review` skill.** Our own first pass on Opus
  saves little: $1.28 against $1.42 and $1.33 a pull request, about
  $0.10, and under a minute. No difference in finds is seen, but one
  run can't rule out a loss of over a third of them. A small saving
  doesn't justify that risk. The maintainer's reason in the decision
  below, the upkeep of a prompt of our own, points the same way.
- **Don't move the first pass to Sonnet.**
- **Read `lanes-opus` as input for a later experiment's design.** With
  no agent on Fable it came within the noise in its first run, wrote no
  duplicates, and the judge rated more of its findings outside the key
  valid. Its second runs say it isn't a replacement as it stands.

## Decision

Decided 2026-11-29 (I825): today's two reviewers and the built-in
`code-review` skill stay, no setup of this spike is adopted, and I841,
which held the switch to our own first pass, is closed as not planned.
`lanes-opus` stays named only as possible input for a later
experiment's design.

The maintainer's reason: the built-in skill gets its improvements with
each Claude Code update at no cost to us, while a prompt of our own,
the first pass or the lanes, has to be kept up by us and misses them
("What the scorecard can't measure"). The recommendation above agrees.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the review harness,
and the decision changes no agent file.

## Spike branch

[`spike/x36-review-lanes` at 1d42ce9](https://github.com/wraithbox/wraithbox/tree/1d42ce94ef51ac9f98c8a76144a6a89e1a28100a/spikes/x36-review-lanes).
The `results/` directory holds the tables and the proofs. Raw
transcripts and review texts stay on the maintainer's disk.

**Status:** Answered 2026-11-29: no. By setup: yes with conditions, not met, for our own first pass on Opus, no for the first pass on Sonnet and for the lanes on Opus, and no on weaker evidence for the mixed lanes. Decided 2026-11-29 (I825): not an improvement, today's two reviewers and the built-in skill stay, no setup of this spike is adopted, and I841 is closed as not planned.
