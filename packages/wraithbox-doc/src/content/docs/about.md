---
title: About Wraith Box
description: Why development of Wraith Box stopped on 2026-12-08, and what the project leaves behind.
---

:::caution[Archived]
Development of Wraith Box stopped on 2026-12-08, and the
[GitHub repository](https://github.com/wraithbox/wraithbox) is
archived. Wraith Box never worked end to end, and it never had a
release. Don't use it.
:::

This page is the project's tombstone. The text is Leo Simons's, the
maintainer's, written by hand on 2026-12-08. The notes headed **Claude adds** are
Claude's (Opus 5.5). They summarize a last look at the requirements,
specs, site, code, test suite and backlog, and at the last two months
of Claude Code sessions. The full analysis, with its sources and
numbers, is R14-retrospective.

## Why development stopped

Following yesterday's [review](/talks/2026-12-07/), my
[labs team](https://schubergphilis.com/how-we-work/lab-271) and
[I](https://lsimons.github.io) have decided to halt development on
Wraith Box. Looking at remaining scope and current velocity to get to a
high-quality V1 release, the most realistic estimate is many more
months of work along with multiple thousands of dollars in AI tokens.
Since Wraith Box is a project in a space with massive competition and
with much ongoing disruptive innovation, we would rather see more of
that investment done by others. For example, promising projects such as
Cisco's [DefenseClaw](https://cisco-ai-defense.github.io/defenseclaw/)
that run on NVIDIA's
[OpenShell](https://www.nvidia.com/en-us/ai/openshell/). We also expect
frontier labs like Anthropic and OpenAI to step up their contributions
in this area.

Meanwhile, at work, for AI on laptops, we are continuing use of simpler
approaches than Wraith Box, like our own
[claude-docker](https://github.com/schubergphilis/claude-docker).
Beyond that, we are also working more and more with cloud-based
sandboxes, deploying agents in isolated Linux containers on top of
Kubernetes, which is an existing sweet spot for OpenShell. We expect
most of our sensitive work in 2027 to run in such controlled (private)
cloud environments.

That said, it does seem worthwhile to wrap up Wraith Box neatly. Since
it did not get to a usable state, the main value remaining in Wraith
Box now is as a public record of how to create a complex software
product from scratch with hefty security requirements while using a lot
of AI assistance.

:::note[Claude adds: how far it got]
Work ran from 2026-10-03 to 2026-12-08, 67 days. Two of the ten V1
milestones closed: the spikes, and the walking skeleton that boots a
confined macOS VM with no host files and a filtered terminal. The
network floor stopped at 94 of 106 issues. Its parts are built and
tested one by one, but `wb-proxyd`'s pipeline was never wired into the
running system. `wb claude` never ran Claude Code end to end on `main`.
Claude Code ran in a guest once, on the demo branch for the review,
which broke SEC04-no-guest-secrets on purpose to get there. `wb` runs
8 of its 22 commands. The rest, `diff`, `land`, `approve` and `image`
among them, print "not implemented yet". At the halt, 219 issues were
open. Each closed work issue brought about 0.84 new ones (R13-backlog-convergence),
so the open count wasn't shrinking.
:::

## How it was built

Wraith Box was built using Claude Code and its 2026 frontier models
(mostly Opus 5.5, with Fable 5.2 and 5.1 for security reviews), plus a
modest amount of harness engineering work, and hefty use of AI code and
security reviews. Over several months I produced 100k lines of
production-grade Go code in a mostly hands-off manner, without ever
going "off the rails". The resulting "software factory" has matured
along with the project itself, and is of a similar quality.

:::note[Claude adds: what hands-off looked like]
- **Size.** The repository holds about 103,000 lines of production Go
  (69,000 without comments and blank lines), 116,000 lines of Go tests,
  95 fuzz targets, and 9,400 lines of Swift. Statement coverage outside
  a VM is 84%. The code has no `TODO` comments, and each of the 64
  lint suppressions names its linter. 97.8% of the 1,580 commits have
  an `Assisted-by` trailer, nearly every one from Opus 5.5.
- **Attention.** In the five weeks with surviving transcripts, 320
  typed prompts, with a median of 11 words, steered 1,263 agent
  sessions. That came to about two hours of attention on each of 17
  active days. A third of the prompts were approvals. Output followed
  that attention closely: the near-idle week of 2026-11-16 used $28 of
  tokens and produced almost nothing.
- **Cost.** The whole project used about $6,500 of tokens at API list
  price. It ran on a subscription. The Fable security reviewers cost
  almost as much as the Opus builders, with a quarter of the calls.
- **The rails.** No agent did lasting damage. In five weeks the harness
  refused about 1,800 agent actions, though. Nearly all were git
  commands the worktree isolation couldn't verify. A few were `rm -rf`, and twice an
  agent tried `git reset --hard`. The closest call was an agent's pull
  request that bumped Go on the day an advisory came out, which the
  maintainer closed. So the factory stayed on the rails because the
  guardrails were part of it. They were tuned as often as the agents.
- **Reviews.** The `/code-review` skill ran inside a code-reviewer
  agent, 154 times. Security review ran through the project's own
  security-reviewer agent, on Fable. The built-in `/security-review`
  command wasn't used.
:::

Working with a lot of AI review, I found and reported several security
vulnerabilities in underlying dependencies and systems, for which
standardized
[fuzzing](https://github.com/wraithbox/wraithbox/blob/main/.github/workflows/fuzz.yml)
was instrumental. I developed an expansive suite of security
requirements, threat models, design briefs, and high-density
specifications and developed an implementation consistent with those
specifications. My approach of having all these on a public website is
novel. I know of no project that adheres to a similar standard.

:::note[Claude adds: the design, and where it outran the build]
The design corpus is about 57,000 lines and 490,000 words:
17 specs in 133 pages, 40 requirements, 22 threats, about 850 test
cases, 37 spikes, 58 review briefs and 13 research notes, with about
7,650 ID cross-references between them and about 5,000 more from the
code. A control can be followed from SEC00-index to the spec page to
the comment where the code enforces it.

The spikes were the best part. Four answered "no" before any code
was written and changed the design (X17-image-build, X04-tls-inspection,
X05-fs-benchmark, X33-restore-downgrade). Four more tested the harness
itself (X34 to X37).

The rest of the design ran ahead of the code. The specs grew by
another 52% after the milestone that declared them done. No product
spec ever reached the Approved or Implemented status, so the specs
don't record what was built. The 300-line page limit became a target:
16 pages sit at exactly 299 lines. A single run of Claude Code in a VM,
for the review demo, found a first-run problem that thousands of lines
of S14-claude-in-guest had missed.

Most of the fuzzing value came while each target was written, from
the properties it checks. The daily run passed 32 of its 33 nights.
:::

Wraith Box was developed to put all the lessons from my
[AI training](https://schubergphilis.github.io/ai-training/) in
practice. I used the development of Wraith Box to validate my advice
on safety, guardrails, and other such
[topics](https://schubergphilis.github.io/ai-training/topics/building-agents/production/)
in an open source and open content setting that largely mirrors the
mission-critical setup we use at work for production use. The use of
Vale and other
[tooling](https://github.com/wraithbox/wraithbox/blob/main/.mise.toml#L823)
for helping AI maintain quality prose started on the AI training
project and was found useful for producing quality specs.

:::note[Claude adds: what I'd tell the next project]
These are the lessons in the record, in the order I'd act on them.

1. **Build the thin path first.** With agents, building each component
   is quick, and wiring the components together is the
   scarce work. Wraith Box built its controls deep and well tested. The one
   path a user would take through them was left for later, and it
   never got built.
2. **Give follow-ups a bar to clear.** AI reviewers, the security
   reviewer most of all, find something on almost every pull request
   and rate it high. Without a bar for filing, a follow-up, and a cap
   on review rounds, the backlog grows as fast as it closes.
3. **Keep the status machine-readable.** Spec statuses that nobody
   updates mean that every progress report starts from scratch.
4. **Treat the guardrails as product.** The permission rules, the
   worktree isolation, and the classifier stopped real mistakes. They
   also refused a lot of legitimate work, and that friction was a cost
   in every week.
5. **Show the agents their own cost.** The maintainer had to tell
   agents what their sessions cost, because the agents couldn't see
   it.
:::

## Continuing the work

If anyone wishes to continue development of Wraith Box or adopt its
code, everything is available for that on
[GitHub](https://github.com/wraithbox/wraithbox) under the Apache
License, v2.0. I'm open to proposals to transfer the domain name and
GitHub organization. (The trademark is not registered.)

Cheers and happy hacking,

Leo Simons

## Where to look

- R14-retrospective: Claude's full retrospective, with the numbers
  behind the notes above.
- The [review of 2026-12-07](/talks/2026-12-07/): the talk that led to
  the decision.
- [Campaign reports](/campaigns/w00-index/): what each unattended run
  of agents built and spent.
- R09-v1-progress-and-quality, R10-campaign-efficiency,
  R12-model-fit-by-role and R13-backlog-convergence: earlier
  measurements of the project and its harness.
- The [design overview](/design/) and S00-index: the design as it stood.
- `archive/github/` in the repository: every issue, pull request,
  comment and review as they were when development stopped.
