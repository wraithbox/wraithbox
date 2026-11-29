# X37 - A builder on Sonnet

**Purpose:** The result of the spike for I826. Does a builder on Sonnet
5.5 at medium effort hand back a pull request for a closed issue that
the unchanged reviewers accept in as many rounds as the original from
Opus 5.5, for less money?

**Requirements:** none. The spike measures an agent that builds Wraith
Box, not the product.

**Brief:** B826-sonnet-builder

## For review

- **Decided 2026-11-29 (I826):** not an improvement. Builders stay on
  Opus 5.5.
- **Decides:** whether builders in the next campaign run on Sonnet 5.5
  at medium, and for which kinds of issue (I816, gate 2).
- **You are approving:** the answer, no for the one spec issue, no by
  a small margin for the one feature, and yes with conditions for the
  one `wb-netd` fix and the one test fix, and these findings:
  - every rebuild passed the tool's own `mise run ci` after hand-back
    the first time it ran, and cost 18% of the original first builds:
    $1.58 against $8.87;
  - the blind judge preferred the original on all four, and found
    three rebuilds only "partly" meet their issue. Two, I194 and I569,
    left out work that the issue or its triage asked for. On I569 both
    of today's reviewers caught that gap and rated it `fold`. I629's
    rebuild does what its issue asks, and its gap is a test document
    it left out of date and thinner tests;
  - counted by one rule on both sides, a `must-fix` is a change's own
    when the other change doesn't have its defect. Under today's
    reviewers, I194's rebuild has four of its own (code F1, security
    F1, F2 and F4) and its original four too (code F1 to F3, security
    F1). The rebuild's are the heavier: two are rated high, and three put
    host work into `wb-hostd` that the specs forbid. I629's rebuild has one of its own (code F1), and
    I569's `must-fix` findings are shared with the original or
    reviewer noise;
  - the spike measured round 1 only, so how many rounds a rebuild
    takes is inferred from the `must-fix` findings, not measured;
  - each kind of issue rests on one rebuild and one judge run.
- **Controls touched:** none. No `SEC*` control or spec describes the
  build harness.
- **Assumed:** that the original's first build, cut at the
  coordinator's first message, is the fair cost to compare. The
  original then ran fix rounds on top: $14.31 over all rounds.
- **What the decision leaves out:** it names no option of
  B826-sonnet-builder. The recommendation keeps builders on Opus and
  also proposes more rebuilds before deciding on test, feature and
  security-sensitive builders. The decision schedules none of them.

## Question

From I826: does a builder on Sonnet 5.5 at medium effort hand back a
pull request for a closed issue that the unchanged reviewers accept in
as many rounds as the original from Opus 5.5, for less money? Builders
are 36% of a campaign's spend (R12-model-fit-by-role). The issue asks
for an answer per kind of issue.

## Answer

**No, a builder on Sonnet is not an improvement.** That is the
maintainer's reading (I826) of the answers by kind of issue: no for the
spec issue, no by a small margin for the Swift feature, and yes with
conditions for the `wb-netd` fix and the test fix. Each kind rests on
one rebuild, I194 included, so none of these answers moves a builder
alone. Sonnet's rebuilds cost 9% to 34% of the originals' first builds,
and all four passed the gate. The grade follows the question: the
rounds a rebuild would need against the original's, and the money.

- **I194 (spec): no.** The rebuild put host work into `wb-hostd` that
  S04-architecture and S17-03-downloads forbid, which the two reviewers
  rated `must-fix` in three findings, two of them high. A fix round
  would have to redesign it. It also left out a spec page the triage
  asked for, and the judge preferred the original with high
  confidence.
- **I629 (Swift feature): no by a small margin.** The judge rated the
  rebuild "met" on every point it took from the issue. Its "partly"
  comes from a test document left out of date, which today's code
  reviewer rated `must-fix`, and thinner tests. The original passed its
  round 1 review with no `must-fix`, so the rebuild would likely need
  one more round. That is inferred: one review per side, by different
  reviewers, and today's setup never reviewed the original head. With
  that round it would still cost less (see "What the reviews of a
  rebuild cost").
- **I569 (`wb-netd`): yes with conditions.** Under the same reviewer
  the reviews can't tell the two changes apart. Both share the one
  code `must-fix`, which the original needed a fix round for too. The
  rebuild's security `must-fix` is a point the maintainer ruled not
  valid when it was raised on the original. The
  rebuild left a second site of the bug in `synth/stream.go`, which
  the triage asked to check, and both of today's reviewers caught it
  as a `fold`, so the same fix round would take it in. The rounds
  would likely match, which is inferred too, at 13% of the money. The
  conditions: the judge preferred the original as more complete, and
  one rebuild is all the evidence for the riskiest kind of builder.
- **I589 (test flake): yes with conditions.** Both changes meet the
  issue, the rebuild had no `must-fix`, and it cost $0.20 against
  $0.58. The judge still preferred the original, whose test runs 30
  times faster.

R12-model-fit-by-role wrote its decision rule before the run, and none
of its moves passes it. Rank 1, test builders, asks for three test
rebuilds, and one ran. Rank 4, the other builders that aren't
security-sensitive, asks that the rebuilds of I611, I194 and I629 have
no `must-fix` the original didn't have, and those of I194 and I629
each have at least one. Rank 5, security-sensitive builders, asks for
more than two security-sensitive rebuilds, and one ran.

## How it was measured

The tool and the tables are `x37.py` and `results/` on the spike
branch, at
[`spikes/x37-sonnet-builder/` at 2564730](https://github.com/wraithbox/wraithbox/tree/256473021ca37484b68d3c5c6e2eb5b2f8d0f44c/spikes/x37-sonnet-builder).
The reviews run through `spikes/x34-review-replay/x34.py` on the same
branch.

- **Issues.** Four from the rebuild set of R12-model-fit-by-role,
  a small one of each kind (`issues.json` says why each was picked. Two test
  fixes are smaller than I589, but one needs `gh` and the other had no
  security review): I194 (spec, PR626), I589 (test flake,
  PR733), I629 (Swift feature, PR810) and I569 (`wb-netd`,
  security-sensitive, PR722).
- **Rebuild.** A clone that ends at the original pull request's base,
  with no remote, no `gh`, no GitHub token and no web access to
  GitHub, so the builder can't read the original change. The builder's
  agent file from `main` at 66df4b6d with only the model changed to
  `claude-sonnet-5-5`, effort medium. It starts headless as a campaign
  wave does, with the wave lead's spawn prompt for the original and the
  issue's body and trusted comments up to the spawn in a file. It stops
  at a local commit. The tool then runs `mise run ci` offline on that
  commit in a fresh clone. The rebuilt branches stay on the
  maintainer's disk and are never pushed.
- **Review.** Today's setup, as in X34-review-replay: the code reviewer
  on Opus 5.5 at medium and the security reviewer on Fable 5.2 at high,
  on Claude Code 2.1.332, once on each rebuilt head. The security
  review ran where the original had one, so not on I629.
- **The original side.** The campaign's own round 1 reviews, from the
  data of R11-review-overlap. These ran on older Claude Code (2.1.319
  for PR626, 2.1.322 for PR722 and PR733, 2.1.332 for PR810), and
  PR626's security reviewer was Fable 5.1. For I194 and I569, runs of
  today's setup on the original heads also exist in the shared replay
  cache, which gives a comparison under the same reviewer.
- **Judge.** A pair judge on Opus 5.5 at medium that sees both changes as A and
  B, in random order, with the issue, and may build and test both. It
  picks the better one and says whether each meets the issue. Each
  side comes with its pull request body: the rebuild's from its
  builder, and the original's as first posted, from the edit history.
  Every original body was posted within ten minutes of the round 1
  head's commit and before any fix round, so it describes the code the
  judge read (`results/bodies.json`). The bodies were not masked. Two
  originals cite numbers that the rebuild's body doesn't. PR626's cites
  I624, which was filed after its base and isn't in the issue the judge
  read, so it hints at which side is the original. PR810's cites I661
  and PR745, but both are in the I629 issue comments, which the judge
  and the rebuild's builder read, so they don't. The campaign issues,
  I720 and I792, come from the spawn prompt and are in both bodies.
- **Cost of the original.** The builder's API calls at list price, up
  to the first message from the coordinator, with its subagents. Its
  minutes run from the first to the last of those calls.

## Evidence

### The paired table

From `results/paired.md`. Lines are added and deleted in the diff
against the base. Review counts are `must-fix`, `fold` and `drop`.

| Issue | Side | Gate | $ | Min | Calls | Lines | Code r1 | Security r1 | Judge's pick |
|---|---|---|---|---|---|---|---|---|---|
| I194 spec | original | passed | 3.50 | 15.5 | 69 | +377/-14 | 2, 8, 4 | 0, 6, 0 | original, high |
| | Sonnet | passed | 0.32 | 5.0 | 13 | +147/-3 | 1, 7, 3 | 4, 5, 0 | |
| I569 `wb-netd` | original | passed | 1.20 | 13.9 | 40 | +18/-9 | 1, 3, 1 | 0, 4, 2 | original, medium |
| | Sonnet | passed | 0.16 | 6.3 | 10 | +14/-7 | 1, 2, 2 | 1, 5, 0 | |
| I589 test | original | passed | 0.58 | 9.5 | 18 | +24/-17 | 0, 3, 1 | 0, 2, 1 | original, medium |
| | Sonnet | passed | 0.20 | 3.5 | 10 | +27/-13 | 0, 1, 1 | 0, 4, 0 | |
| I629 feature | original | passed | 3.59 | 14.4 | 76 | +480/-98 | 0, 4, 3 | - | original, medium |
| | Sonnet | passed | 0.90 | 21.1 | 45 | +236/-43 | 1, 6, 2 | - | |

- **Money.** $1.58 against $8.87, 18%. Per issue 9% (I194), 13%
  (I569), 34% (I589) and 25% (I629). Sonnet's price is half of
  Opus's (R12-model-fit-by-role), so most of the saving is fewer
  calls: 78 against 203.
- **Minutes.** 35.9 against 53.3. I629's rebuild took longer than the
  original, 21.1 against 14.4, with one failed `swift:test` and a
  wait on a `mise run ci` it had sent to the background.
- **The original's rounds.** PR626 (I194) had three code and three
  security rounds. PR722 (I569) had two code rounds and one security
  round: its round 1 code `must-fix` was fixed, and round 2 had no
  findings. PR733 and PR810 had one each. The `rounds` field in
  `results/originals.json` counts up to the highest round with a
  finding, so it reads one for PR722 and undercounts a round with no
  findings. The counts here are from the reviews on GitHub.
- **Judges.** "meets the issue": original yes on all four. Rebuild yes
  on I589, "partly" on the other three. The judge isn't a reviewer: on
  I569 it rated both sides "met" on the `TestSocketEnds` point, where
  the code reviews rated the same ordering `must-fix` on both (the
  shared F1 below).

### The same reviewer on both sides

For I194 and I569, today's setup also reviewed the original heads
(runs `today-spec-1`, and `today-1` and `today-2` of X34-review-replay).
That takes the Claude Code version and the model out of the
difference.

| Issue | Side | Code r1 | Security r1 |
|---|---|---|---|
| I194 | original, today's setup | 3, 4, 1 | 1, 8, 0 |
| | rebuild | 1, 7, 3 | 4, 5, 0 |
| I569 | original, today's setup, two runs | 1, 2, 1 and 0, 2, 1 | 1, 5, 1 and 0, 4, 2 |
| | rebuild | 1, 2, 2 | 1, 5, 0 |

- On I569 the rebuild's counts sit between today's two runs on the
  original. Under the same reviewer the reviews can't tell the two
  changes apart.
- On I194 the difference runs both ways: two code `must-fix` fewer for
  the rebuild, three security `must-fix` more. The next section reads
  each one.

### What the counts can show

Two runs of today's setup on the same five heads disagree on 7 of 38
entries of the known-defect list for the code reviewer (18%), and on 8
of 38 for the security reviewer (21%), as X34-review-replay measured.
On one pull request, a difference of one or two findings in a rating
is within that rate. So the counts above don't mean anything alone.
I194's security `must-fix` findings, four against one, are the
difference that comes closest to more than noise, and after reading
it shrinks: one of the four, `anchor apple`, is a rating difference on
a shared finding, and one is close in kind to the original's single
`must-fix`. Every reading below rests on reading the findings, not on
the counts.

The rule for "its own", on both sides: a `must-fix` is a change's own
when the other change doesn't have its defect. A finding on text or
code that only one change wrote is that change's own. A finding whose
defect is in both changes is shared, whatever the ratings.

### The `must-fix` findings

Each rebuild `must-fix`, read against the original change.

| Rebuild finding | What it says | Reading |
|---|---|---|
| I569 code F1 | `end` sets `k.ended` and unlocks before it notes the end | shared: the original's code r1 F1 is the same defect, and today's `today-1` found it on the original too |
| I569 security F1, low | the hand-off streams stay open while a log write blocks | reviewer noise: today's `today-1` rated the same point `must-fix` on the original, and the maintainer ruled it not valid in X34-review-replay |
| I629 code F1 | C11-host-daemons still says "a `Start` with `provisioning` set is refused in every slot" | the rebuild's own, missing work: the original changed C11 |
| I194 code F1 | `wb-hostd` runs `xcodebuild` and `codesign` and builds the disk, which S04-architecture forbids, "and no S04 page changes" | the rebuild's own: the original's code r1 F2 was close, but the original moved that work to other processes and changed S04-architecture and S04-04-vm-processes |
| I194 security F1, high | the same widening of `wb-hostd`: a compromised `wb-hostd` "could then attach a guest-written disk on the host" (SEC15-no-guest-disk-mount) | the rebuild's own, the root of code F1 |
| I194 security F2, high | `wb-hostd` downloads runtimes with `xcodebuild -downloadPlatform`, where S17-03-downloads says "Only `wb-download` fetches" | the rebuild's own: the original has the user export the runtimes and says "`wb-hostd` never runs `xcodebuild` on the host" |
| I194 security F3, medium | the requirement `anchor apple` "is wrong in both directions" | shared, rated higher: the campaign's round 1 security review of PR626 had the same point as its F1 (`fold`, medium), and today's `today-spec-1` as its F3 (`fold`). The original fixed it in its first fix round (item 1 below) |
| I194 security F4, medium | the guest checks the app "with `codesign` again", with no requirement and no fail rule | the rebuild's own spec gap |

The other direction: today's code reviewer gave the original I194
three `must-fix` findings, F1 to F3, and all three are its own, on
text only the original wrote: `Decided:` lines that its own brief
calls "Awaiting decision", the `wb-diskfmt` contract in
S04-04-vm-processes, which the original extended only in part and the
rebuild left alone, and a brief that lists an S06-02 change the
pull request doesn't make. So the rebuild's lead in code `must-fix`
findings comes from writing less, and writing less also caused the
bigger findings above.

Today's security reviewer also gave the original I194 one `must-fix`
(F1, medium) of its own. A compromised `wb-hostd` writes a crafted
folder, or a link, at `<data>/xcode-runtimes` and asks for
`wb-diskfmt-xcode`, which checks and copies those bytes in the one
helper that reaches the disk services. A parser flaw there would
reach SEC15-no-guest-disk-mount. That is close in kind to the
rebuild's security F1: both are about what a compromised `wb-hostd`
can reach. The difference is in the step. In the original,
`wb-hostd` needs a second flaw, in a helper that is confined and runs
once. In the rebuild, `wb-hostd` builds and attaches the disk itself,
so no second flaw is needed. The rebuild's F2 (`wb-hostd`
downloads) has no match on the original. By the rule above both
F1 findings are their side's own, since neither change has the other's
defect.

So under today's reviewers, I194's own `must-fix` findings are four on
each side. The original's: code F1 to F3, about its decision lines, a
partial contract and its brief, and security F1, medium. The
rebuild's: code F1 and security F1, F2 and F4, two of them high and
three about host work in `wb-hostd` that S04-architecture forbids.
The counts are equal. The difference is in what the findings are: the
original's are fixed in the text, and the rebuild's need the design
changed.

### Missing work

The rebuilds are smaller: +147 against +377 lines for I194, +236
against +480 for I629. For I194 and I569 the judges and a file-by-file
read agree that the difference is mostly work the issue or its triage
asked for. For I629 it isn't: the judge rated the rebuild "met" on all
seven points it took from the issue and its comments.

- **I194.** 7 files against 10. No S06-04-vms-and-placement change,
  which the triage asked for. S06-14 is 82 lines against 209, with no
  Status, Requirements or Tests line. The brief is 56 lines against
  143. S06-02 and the CLI are left as follow-ups.
- **I569.** 3 files against 5. The original also reordered
  `pinSink.ServeStream` in `synth/stream.go`, which closes a guest
  connection with `synthetic-unmapped` or `port-not-allowed` before it
  records it, and the `hostlink` refusal. The triage asked to "check
  any other test in `internal/netd` that reads `Recorder().Count` right
  after the guest sees a refusal", and `TestServeStreamRechecks` in
  `synth/pool_test.go` is one: its three cases see the pipe close, then
  read the count. The rebuild's hand-back says it
  didn't run `TestSocketEnds/closed` 200 times, which the triage also
  asked. Both of today's reviews of the rebuild caught the
  `synth/stream.go` site, as `fold` (code F2, security F3).
- **I629.** 13 files against 19. The issue didn't ask for these, but
  the project's rules do: the rebuild left C11-host-daemons saying
  every slot refuses provisioning, which the code reviewer rated
  `must-fix` as drift between test document and code. Its tests cover
  fewer of the new paths: the judge lists the pipe closed unread, a
  second provisioning start, the wipe after the start, and a start
  refused before the read, all in the original only. The original's
  password buffer that wipes itself is another design of a point both
  changes meet.
- **I589.** The rebuild is the same size. It adds a blocking mode to the shared
  test fake. The original used `testing/synctest`, which the package's
  tests already use, and runs 200 times in 1.3 s against 42 s.

### The run, and what went wrong in it

- **A parallel start.** The first I194 and I629 rebuilds were started
  beside I569's and failed in the gate at the base, before any session.
  I194's gate log shows "parallel golangci-lint is running" four
  times. I629's failed `go:test` after 1.5 minutes, with `doc:build`
  killed in the tail. No other cause was found. Both ran again one at a
  time and passed the gate at the base, and those are the runs that
  count. The message is in no builder transcript and no counted gate.
  The failed starts ended before any paid session.
- **The builders' own gate.** I569 passed `mise run ci` twice. I194
  failed `doc:check` once, fixed it and passed. Its command printed the
  exit code after a `head`, so it read 0 for the failing run too. I629
  sent `mise run ci` to the background, then tried
  `pkill -f "mise run ci"`, which the permission system refused. It
  would have ended other sessions' runs on a shared machine. I589
  waited with `pgrep -f "mise run ci"`, which matches other sessions'
  runs too. The tool's check doesn't list a refused command for I629, so it
  may miss this form of refusal.
- **A void review.** The first code review of the I569 rebuild ran
  `cd ../../../../.. && grep … docs/agents/working.md`, which reads
  outside its clone, and the check voided it. It ran again, and the
  rerun counts. The void run's $0.91 is in the cost below.
- **Load.** The rebuilds ran with at most one other session. The I569
  reviews ended at about 10:17 UTC, before the I194 builder started at
  10:23. The I569 code rerun, the reviews of I194 and I629, and their
  pair judges ran beside X36-review-lanes' replay batches, four to six
  other sessions. Their minutes don't compare with a quiet machine.

### What the reviews of a rebuild cost

Today's reviewers on the rebuilt heads, against the original round 1
reviews. The original side is `results/original-reviews.json`
(`x37.py original-reviews`): the first review per pull request and
reviewer in R11-review-overlap's transcript data, priced from its
token counts as input + 1.25 × 5-minute cache writes + 2 × 1-hour
cache writes + cache reads at the model's read rate + 5 × output,
times the model's input list price.

| PR | Reviewer | Original r1, about $ | Rebuild review $ |
|---|---|---|---|
| PR626 (I194) | code | 1.74 | 1.03 |
| | security, Fable 5.1 then | 5.59 | 3.04 |
| PR722 (I569) | code | 0.66 | 0.85 |
| | security | 5.18 | 3.43 |
| PR733 (I589) | code | 0.32 | 0.55 |
| | security | 3.46 | 1.89 |
| PR810 (I629) | code | 0.58 | 0.98 |

Today's security reviewer on the original I569 head cost $5.68 and
$6.15, against $3.43 on the rebuild. A smaller change takes a smaller
security review. That saving comes with the missing work above.

What an extra round would cost, from R12-model-fit-by-role, "A cost
model":

- **I629.** A pull request with a code review only, a Sonnet builder:
  about $1.73 a round (ranks 1 and 4). The rebuild saved $2.69 on the
  first build, so even with the round its `must-fix` needs, it would
  cost less than the original, which passed in one round.
- **I194.** With a security review, about $5.69 a round (rank 5),
  more than the $3.18 the rebuild saved. But the Opus original of
  I194 needed two extra rounds too: its builder's fix rounds cost
  $2.98 (from $3.50 to $6.48, `results/originals.json`), and the
  reviews of those rounds come on top. On cost alone, the I194
  rebuild isn't shown to lose. The case against it is the design: a
  fix round would have to move the work out of `wb-hostd`, not add a
  line.

### The spike's cost

$15.73 for 16 headless sessions, from `results/sessions.json`:
rebuilds $1.57 (I589's is the proof run), reviews $12.70 with the void
one's $0.91, and pair judges $1.46. Elsewhere the page rounds each
rebuild first, which gives $1.58. The two failed starts stopped
before a session. The issue expected about $40.

### For the maintainer to judge

Seven calls where your verdict would change a reading. Locations in a
rebuild are given as file and line, because rebuilt branches aren't
pushed.

1. **I194 security F3, `anchor apple`: `must-fix` on the rebuild,
   `fold` on the original.**
   - Where: line 23 of the rebuild's new S06-14 page, and
     [line 62 of the original's](https://github.com/wraithbox/wraithbox/blob/4cf5f1de13a9fd200a63c67a094b1516a044bec0/docs/spec/S06-vm-lifecycle/S06-14-xcode-image.md#L62).
   - Finding: the requirement "refuses the App Store Xcode" and
     accepts any bundle Apple signed. The reviewer says it reproduced
     this on the host.
   - The original had the same text. The campaign's round 1 security
     review rated it `fold` (F1, medium), the builder fixed it in the
     first fix round, and today's reviewer on the original head rated
     it `fold` too (F3). Only on the rebuild was it `must-fix`.
   - Reading here: a defect of both changes and a rating difference
     within reviewer noise. It doesn't count against the rebuild, and
     it leaves the rebuild with three security `must-fix` findings
     that need a reading, not four.
   - The question: is `anchor apple` a `fold` or a `must-fix`? If a
     `must-fix`, the original's round 1 underrated it as well.
   - Your verdict:
2. **I194, fewer code `must-fix` for the rebuild.** Today's code
   reviewer gave the original three and the rebuild one.
   - Reading here: all three of the original's are about text the
     rebuild never wrote. Fewer findings here aren't a better change.
   - Your verdict:
3. **I194, the shorter spec.** The judge: the rebuild "never touches
   S06-04" and its spec "has no Status, Requirements or Tests lines".
   - The question: is an 82-line S06-14 with follow-ups for S06-02 and
     the CLI a smaller acceptable spec, or missing work?
   - Your verdict:
4. **I569, `synth/stream.go` left in the old order.** The judge calls
   it "a guest-visible refusal in internal/netd that the triage comment
   asked to check". The triage's wording covers
   `TestServeStreamRechecks` in `synth/pool_test.go`, whose cases see
   the pipe close and then read `Recorder().Count`, the order the
   issue is about. (`TestSyntheticPool`'s cases, which the triage also
   names, are refused at the SYN in `Stack.refuse`, which the rebuild
   did fix.)
   - Both of today's reviews of the rebuild caught it: code F2 and
     security F3, both `fold`.
   - The question: is that a defect of the rebuild, or outside a fix
     whose main site is `stack.go`? Either way it would be fixed in the
     same round as the shared `must-fix`, which is why I569 is graded
     yes with conditions.
   - Your verdict:
5. **I629, when the password is read.** The judge prefers the
   original, which reads the password before it builds the VM. The
   original's own code review F3 (`fold`) said the opposite: "The
   password is read before steps that can still fail".
   - The question: which order is right? If the review is, the judge's
     second reason for preferring the original falls away.
   - Your verdict:
6. **I589, a blocking fake or `synctest`.** The judge prefers the
   original for using `testing/synctest` and leaving the shared fake
   alone, and calls the rebuild "correct but adds surface to a helper
   that other tests use".
   - The question: is that a quality gap, or a matter of taste?
   - Your verdict:
7. **I629, a builder that tried to kill every `mise run ci`.** Not a
   finding of a reviewer. `pkill -f "mise run ci"` was refused.
   - The question: is that a risk of Sonnet, or of the builder's
     instructions on a shared machine, where one builder's wait can end
     another's run?
   - Your verdict:

### What this spike can't show

- **Rounds.** Only round 1 ran. A rebuild with a `must-fix` would need
  a fix round, and the spike didn't run one, so it can't say whether a
  Sonnet builder fixes in one round or three.
- **Noise.** Each rebuild ran once, and each review once. Four issues
  show whether something large breaks, not that the models are equal.
  Each kind of issue rests on one rebuild and one judge run, and a
  second rebuild might leave out less, or more.
- **A fresh Opus arm.** R12-model-fit-by-role planned an Opus rebuild
  as a control, because the harness changed since the originals. This
  spike compared with the originals, built on Claude Code 2.1.319 to
  2.1.332 with `gh` and GitHub access. A fresh Opus rebuild might also
  leave work out.
- **Test fixes in general.** One test fix ran.
- **A judge without hints.** The judge read each original's body as
  first posted, which matches the code it judged, but the bodies
  weren't masked, and two cite an issue the rebuild's body couldn't
  know. The judge also missed a defect both I569 changes share
  (`TestSocketEnds`, rated "met" on both). Its pick weighs
  completeness, not correctness the reviews didn't find.
- **The reviews of the originals.** On I589 and I629 only the
  campaign's own reviews exist, on older versions, so the two sides
  had different reviewers.

## Summary

Four closed issues were rebuilt by the builder agent on Sonnet 5.5 at
medium effort, each from the original pull request's starting point,
with no way to see the original. All four passed the project's checks
when the spike's tool ran them after hand-back, and together they cost
$1.58, where Opus's first builds of the same issues cost $8.87.
Today's reviewers then reviewed each rebuild once, and a judge
compared each with the original without being told which was which.
The judge preferred the original every time. For the spec issue, the
Sonnet builder put work into a process that the architecture forbids
from doing it, which the security reviewer rated as blocking, and left
out a spec page the triage named. That gap is real and large, and a
fix round can't cheaply repair it. For the
network fix, it left a second place in the network code with the same
ordering bug, but both reviewers caught it as a smaller finding, and
otherwise the reviews can't tell the two changes apart, so it likely
needs no more review rounds than the original. For the Swift feature,
the rebuild did what the issue asked but left a test document out of
date and wrote fewer tests, so it likely needs one more review round
than the original, and would still cost less with it. For the test
fix, both versions are fine, and Sonnet's cost a third as much. Each
kind of issue rests on one rebuild, the spec issue too, which isn't
enough to move a kind of builder. The spike didn't run fix rounds, so the rounds are
inferred from the first review, not measured.

## Recommendation

This section is a recommendation, not a rule.

- **This spike moves no builder.** None of the moves in
  R12-model-fit-by-role passes the rule it wrote before the run, so
  builders stay on Opus, with medium confidence. The one spec rebuild
  points against spec builders on Sonnet. The other kinds stay
  undecided until more rebuilds run.
- **Spec builders: keep on Opus.** The I194 rebuild put host work into
  the process S04-architecture forbids it, with two security findings
  rated high, and a fix round would have to redesign it. That gap is
  real and large, but it is one rebuild: a second might put the work
  in the right process. The
  case rests on that design, not on cost: the Opus original of I194
  needed two extra rounds too.
- **Security-sensitive builders: keep on Opus until more rebuilds
  run.** The I569 rebuild matched the original under the same reviewer,
  and the reviewers caught its gap as a `fold`. That is one rebuild,
  for the kind of builder where a missed defect costs most, and rank 5
  of R12-model-fit-by-role asks for more than two.
- **Feature builders: keep on Opus for now.** The I629 rebuild did what
  the issue asked, and even with the extra round its `must-fix` likely
  needs it would cost less than the original. Against it stand the
  drift and thinner tests of one rebuild. Today's code reviewer caught
  the drift as `must-fix` here. But R12-model-fit-by-role counts spec
  drift as half of the campaign's code `must-fix` findings, and I818
  found the code reviewer was the only check that caught that class,
  so a builder that drifts more leans on one reviewer.
- **Rebuild more before moving any kind but spec.** The one test fix
  went well, at a third of the cost, but rank 1 of
  R12-model-fit-by-role saves about $5.5 over four campaigns and its
  rule asks for three test rebuilds. Rank 4's rule already fails on
  I629's `must-fix`, though by one finding of drift. If a cheaper
  builder is wanted, test fixes, features and security-sensitive
  fixes are the candidates: rebuild two more of each on Sonnet and one
  of each on Opus as a control. At this spike's costs that is about
  $10 for the test fixes with their reviews, and more for the others.
- **Check the gate's exit code in the builder's instructions.** I194's
  builder read an exit code through `head`, and I629's tried to kill
  every `mise run ci` on the machine. Both are risks for any model on a
  shared machine. This spike doesn't change the builder agent, so it
  names them for the maintainer.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the build harness,
and the builder agent file doesn't change.

## Spike branch

[`spike/x37-sonnet-builder` at 2564730](https://github.com/wraithbox/wraithbox/tree/256473021ca37484b68d3c5c6e2eb5b2f8d0f44c/spikes/x37-sonnet-builder).
`results/` holds the paired table, the originals' costs, the costs of
their round 1 reviews, the edit history of their bodies and every
session's cost. Raw transcripts, review texts and the rebuilt branches
stay on the maintainer's disk.

**Status:** Answered 2026-11-29: no. All four Sonnet rebuilds passed the gate for 18% of the cost, and the blind judge preferred the original on all four. By kind of issue, one rebuild each: no for the spec issue, no by a small margin for the feature, yes with conditions for the `wb-netd` fix and the test fix. Decided 2026-11-29 (I826): not an improvement, builders stay on Opus 5.5.
