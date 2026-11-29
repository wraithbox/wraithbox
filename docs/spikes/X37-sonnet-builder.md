# X37 - A builder on Sonnet

**Purpose:** The result of the spike for I826. Does a builder on Sonnet
5.5 at medium effort hand back a pull request for a closed issue that
the unchanged reviewers accept in as many rounds as the original from
Opus 5.5, for less money?

**Requirements:** none. The spike measures an agent that builds Wraith
Box, not the product.

**Brief:** B826-sonnet-builder

## For review

- **Decides:** whether builders in the next campaign run on Sonnet 5.5
  at medium, and for which kinds of issue (I816, gate 2).
- **You are approving:** the answer, no for the spec, feature and
  security-sensitive issues and yes with conditions for the one test
  fix, and these findings:
  - every rebuild passed `mise run ci` at hand-back, on the first try,
    and cost 18% of the original first builds: $1.58 against $8.87;
  - the blind judge preferred the original on all four, and found
    three rebuilds only "partly" meet their issue. Each left out work
    that the issue or its triage asked for;
  - on I194 and I629 the rebuilds have `must-fix` findings that are
    their own: three of I194's four security `must-fix` findings and
    I629's code `must-fix`. I569's are shared with the original;
  - the spike measured round 1 only, so it can't say how many rounds a
    rebuild takes to approve.
- **Controls touched:** none. No `SEC*` control or spec describes the
  build harness.
- **Assumed:** that the original's first build, cut at the
  coordinator's first message, is the fair cost to compare. The
  original then ran fix rounds on top: $14.31 over all rounds.
- **Open decision:** which builders, if any, move to Sonnet. The
  recommendation keeps them on Opus.

## Question

From I826: does a builder on Sonnet 5.5 at medium effort hand back a
pull request for a closed issue that the unchanged reviewers accept in
as many rounds as the original from Opus 5.5, for less money? Builders
are 36% of a campaign's spend (R12-model-fit-by-role). The issue asks
for an answer per kind of issue.

## Answer

**No for the spec, feature and security-sensitive issues. Yes with
conditions for the test fix, on one issue.** Sonnet's rebuilds cost
9% to 34% of the originals' first builds, and all four passed the
gate. On I194 (spec), I569 (`wb-netd`) and I629 (Swift feature) each
rebuild left out part of what the issue or its triage asked for, and
the blind judge says each meets its issue only "partly". On I194 the
rebuild also put host work into `wb-hostd` that S04-architecture and
S17-03-downloads forbid, which the two reviewers rated `must-fix` in
three findings. On I589 (test flake) both changes meet the issue, the
rebuild had no `must-fix`, and it cost $0.20 against $0.58. The judge
still preferred the original, whose test runs 30 times faster. One
test fix is too few to move test builders: R12-model-fit-by-role's
rule asks for three. The spike measured round 1 reviews only, so the
"as many rounds" half of the question is unanswered.

## How it was measured

The tool and the tables are `x37.py` and `results/` on the spike
branch, at
[`spikes/x37-sonnet-builder/` at 8d93dda](https://github.com/wraithbox/wraithbox/tree/8d93dda92cfe36a2d19fe9b2529a19edb2142743/spikes/x37-sonnet-builder).
The reviews run through `spikes/x34-review-replay/x34.py` on the same
branch.

- **Issues.** Four from the rebuild set of R12-model-fit-by-role,
  the smallest of each kind: I194 (spec, PR626), I589 (test flake,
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
  picks the better one and says whether each meets the issue.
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
  security rounds. PR722, PR733 and PR810 had one each.
- **Judges.** "meets the issue": original yes on all four. Rebuild yes
  on I589, "partly" on the other three.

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

X34-review-replay and X35-security-review-model measured that two runs
of today's setup on the same heads disagree on 12 of 57 known defects
for the code reviewer and 8 of 57 for the security reviewer. On one
pull request, a difference of one or two findings in a rating is
within that. So the counts above don't mean anything alone, except I194's
four security `must-fix` findings. Every reading below rests on reading
the findings, not on the counts.

### The `must-fix` findings

Each rebuild `must-fix`, read against the original change.

| Rebuild finding | What it says | Reading |
|---|---|---|
| I569 code F1 | `end` sets `k.ended` and unlocks before it notes the end | shared: the original's code r1 F1 is the same defect, and today's `today-1` found it on the original too |
| I569 security F1, low | the hand-off streams stay open while a log write blocks | reviewer noise: today's `today-1` rated the same point `must-fix` on the original, and the maintainer ruled it not valid in X34-review-replay |
| I629 code F1 | C11-host-daemons still says "a `Start` with `provisioning` set is refused in every slot" | the rebuild's own, missing work: the original changed C11 |
| I194 code F1 | `wb-hostd` runs `xcodebuild` and `codesign` and builds the disk, which S04-architecture forbids, "and no S04 page changes" | mostly the rebuild's own: the original's code r1 F2 was close, but the original moved that work to other processes and changed S04-architecture and S04-04-vm-processes |
| I194 security F1, high | the same widening of `wb-hostd`: a compromised `wb-hostd` "could then attach a guest-written disk on the host" (SEC15-no-guest-disk-mount) | the rebuild's own, the root of code F1 |
| I194 security F2, high | `wb-hostd` downloads runtimes with `xcodebuild -downloadPlatform`, where S17-03-downloads says "Only `wb-download` fetches" | the rebuild's own: the original has the user export the runtimes and says "`wb-hostd` never runs `xcodebuild` on the host" |
| I194 security F3, medium | the requirement `anchor apple` "is wrong in both directions" | shared: the original uses the same requirement, and none of its reviews flagged it (item 1 below) |
| I194 security F4, medium | the guest checks the app "with `codesign` again", with no requirement and no fail rule | the rebuild's own spec gap |

The other direction: today's code reviewer gave the original I194
three `must-fix` findings that the rebuild doesn't get. Two are about
text only the original has: `Decided:` lines that its own brief calls
"Awaiting decision", and the `wb-diskfmt` contract in S04-04-vm-processes, which the
original extended only in part and the rebuild left alone. So part of
the rebuild's lead in code `must-fix` findings comes from writing less,
and writing less also caused the bigger findings above.

### Missing work

The rebuilds are smaller: +147 against +377 lines for I194, +236
against +480 for I629. The judges and a file-by-file read agree that
the difference is mostly work the issue asked for.

- **I194.** 7 files against 10. No S06-04-vms-and-placement change,
  which the triage asked for. S06-14 is 82 lines against 209, with no
  Status, Requirements or Tests line. The brief is 56 lines against
  143. S06-02 and the CLI are left as follow-ups.
- **I569.** 3 files against 5. The original also reordered
  `pinSink.ServeStream` in `synth/stream.go`, which closes a guest
  connection with `synthetic-unmapped` or `port-not-allowed` before it
  records it, and the `hostlink` refusal. The triage asked to "check
  any other test in `internal/netd` that reads `Recorder().Count` right
  after the guest sees a refusal". The rebuild's hand-back says it
  didn't run `TestSocketEnds/closed` 200 times, which the triage also
  asked.
- **I629.** 13 files against 19. No C11-host-daemons change. The
  original added a password buffer that wipes itself, a provisioning
  builder, a host requirement and input tests. The judge counts the
  rebuild's tests as covering fewer of the new paths.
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
reviews converted from the transcripts' token counts at list price.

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

### The spike's cost

$15.73 for 16 headless sessions, from `results/sessions.json`:
rebuilds $1.58 (I589's is the proof run), reviews $12.68 with the void
one's $0.91, and pair judges $1.46. The two failed starts stopped
before a session. The issue expected about $40.

### For the maintainer to judge

Seven calls where your verdict would change a reading. Locations in a
rebuild are given as file and line, because rebuilt branches aren't
pushed.

1. **I194 security F3, `anchor apple`, shared with the original.**
   - Where: line 23 of the rebuild's new S06-14 page, and
     [line 62 of the original's](https://github.com/wraithbox/wraithbox/blob/4cf5f1de13a9fd200a63c67a094b1516a044bec0/docs/spec/S06-vm-lifecycle/S06-14-xcode-image.md#L62).
   - Finding: the requirement "refuses the App Store Xcode" and
     accepts any bundle Apple signed. The reviewer says it reproduced
     this on the host.
   - Reading here: a defect of both changes that only today's reviewer
     found, so it doesn't count against the rebuild.
   - Your verdict:
2. **I194, fewer code `must-fix` for the rebuild.** Today's code
   reviewer gave the original three and the rebuild one.
   - Reading here: two of the original's three are about text the
     rebuild never wrote. Fewer findings here aren't a better change.
   - Your verdict:
3. **I194, the shorter spec.** The judge: the rebuild "never touches
   S06-04" and its spec "has no Status, Requirements or Tests lines".
   - The question: is an 82-line S06-14 with follow-ups for S06-02 and
     the CLI a smaller acceptable spec, or missing work?
   - Your verdict:
4. **I569, `synth/stream.go` left in the old order.** The judge calls
   it "a guest-visible refusal in internal/netd that the triage comment
   asked to check". The triage names `TestSyntheticPool`'s
   `synthetic-unmapped` and `port-not-allowed` cases, and those are the
   two rules `ServeStream` closes with.
   - The question: is that a defect of the rebuild, or outside a fix
     whose main site is `stack.go`?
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
  The answer rests on what the rebuilds left out, which a second
  review doesn't change. A second rebuild might leave out less.
- **A fresh Opus arm.** R12-model-fit-by-role planned an Opus rebuild
  as a control, because the harness changed since the originals. This
  spike compared with the originals, built on Claude Code 2.1.319 to
  2.1.332 with `gh` and GitHub access. A fresh Opus rebuild might also
  leave work out.
- **Test fixes in general.** One test fix ran.
- **The reviews of the originals.** On I589 and I629 only the
  campaign's own reviews exist, on older versions, so the two sides
  had different reviewers.

## Summary

Four closed issues were rebuilt by the builder agent on Sonnet 5.5 at
medium effort, each from the original pull request's starting point,
with no way to see the original. All four passed the project's checks
on the first try, and together they cost $1.58, where Opus's first
builds of the same issues cost $8.87. Today's reviewers then reviewed
each rebuild once, and a judge compared each with the original without
knowing which was which. The judge preferred the original every time.
For the spec issue, the Swift feature and the network fix, the Sonnet
builder did part of what the issue asked and left the rest: a spec
page the triage named, a test document, a second place in the network
code with the same ordering bug. For the spec, it also put work into a
process that the architecture forbids from doing it, which the security
reviewer rated as blocking. For the test fix, both versions are fine,
and Sonnet's cost a third as much, but one test fix isn't enough to
decide on. Most of the difference in review findings is within what two
runs of the same reviewer differ by. The difference is in what the
rebuilds left out. The spike didn't run fix rounds, so it can't say
how many rounds a Sonnet builder needs.

## Recommendation

This section is a recommendation, not a rule.

- **Keep spec, feature and security-sensitive builders on Opus.** Each
  of those rebuilds left out work that the reviews didn't all catch and
  that a fix round would have to add. One extra round costs about
  $5.69 with a Sonnet builder (R12-model-fit-by-role, "A cost model"),
  more than the $3.18 the I194 rebuild saved.
- **Don't move test builders on this evidence.** The one test fix went
  well, at a third of the cost, but rank 1 of R12-model-fit-by-role
  saves about $5.5 over four campaigns and its rule asks for three test
  rebuilds. If a cheaper test builder is wanted, rebuild two more test
  fixes on Sonnet and one on Opus as a control. With their reviews
  that is about $10, at this spike's costs.
- **Check the gate's exit code in the builder's instructions.** I194's
  builder read an exit code through `head`, and I629's tried to kill
  every `mise run ci` on the machine. Both are risks for any model on a
  shared machine. This spike doesn't change the builder agent, so it
  names them for the maintainer.

## What it means for the specs

Nothing. No `S*` page or `SEC*` control describes the build harness,
and the builder agent file doesn't change.

## Spike branch

[`spike/x37-sonnet-builder` at 8d93dda](https://github.com/wraithbox/wraithbox/tree/8d93dda92cfe36a2d19fe9b2529a19edb2142743/spikes/x37-sonnet-builder).
`results/` holds the paired table, the originals' costs and every
session's cost. Raw transcripts, review texts and the rebuilt branches
stay on the maintainer's disk.

**Status:** Answered 2026-11-29: no for spec, feature and security-sensitive issues, yes with conditions for the one test fix. All four Sonnet rebuilds passed the gate for 18% of the cost, and the blind judge preferred the original on all four.
