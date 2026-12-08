# Wraith Box

![A ghost shut in a glowing glass cage labeled "Network egress filter: active", while an engineer with a tablet watches. A banner reads "Wraith Box, the AI sandbox. Secure. Constrained. Controlled."](packages/wraithbox-doc/design/wraith-box-header-medium.jpg)

> [!IMPORTANT]
> **Development of Wraith Box stopped on 2026-12-08, and this
> repository is archived.** It never worked end to end, and it never
> had a release. Don't use it. It remains as a public record
> of building a complex, security-heavy product from scratch with a lot
> of AI assistance. This text is also on the site's
> [About page](https://wraithbox.nl/about/).

## About Wraith Box

This section is the project's tombstone. The text is Leo Simons's, the
maintainer's, written by hand on 2026-12-08. The notes headed **Claude adds** are
Claude's (Opus 5.5). They summarize a last look at the requirements,
specs, site, code, test suite and backlog, and at the last two months
of Claude Code sessions. The full analysis, with its sources and
numbers, is [R14-retrospective](docs/research/R14-retrospective.md).

### Why development stopped

Following yesterday's [review](https://wraithbox.nl/talks/2026-12-07/), my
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

> **Claude adds: how far it got**
>
> Work ran from 2026-10-03 to 2026-12-08, 67 days. Two of the ten V1
> milestones closed: the spikes, and the walking skeleton that boots a
> confined macOS VM with no host files and a filtered terminal. The
> network floor stopped at 94 of 106 issues. Its parts are built and
> tested one by one, but `wb-proxyd`'s pipeline was never wired into the
> running system. `wb claude` never ran Claude Code end to end on `main`.
> Claude Code ran in a guest once, on the demo branch for the review,
> which broke SEC04-no-guest-secrets on purpose to get there. `wb` runs
> 8 of its 22 commands. The rest, `diff`, `land`, `approve` and `image`
> among them, print "not implemented yet". At the halt, 219 issues were
> open. Each closed work issue brought about 0.84 new ones ([R13-backlog-convergence](docs/research/R13-backlog-convergence.md)),
> so the open count wasn't shrinking.

### How it was built

Wraith Box was built using Claude Code and its 2026 frontier models
(mostly Opus 5.5, with Fable 5.2 and 5.1 for security reviews), plus a
modest amount of harness engineering work, and hefty use of AI code and
security reviews. Over several months I produced 100k lines of
production-grade Go code in a mostly hands-off manner, without ever
going "off the rails". The resulting "software factory" has matured
along with the project itself, and is of a similar quality.

> **Claude adds: what hands-off looked like**
>
> - **Size.** The repository holds about 103,000 lines of production Go
>   (69,000 without comments and blank lines), 116,000 lines of Go tests,
>   95 fuzz targets, and 9,400 lines of Swift. Statement coverage outside
>   a VM is 84%. The code has no `TODO` comments, and each of the 64
>   lint suppressions names its linter. 97.8% of the 1,580 commits have
>   an `Assisted-by` trailer, nearly every one from Opus 5.5.
> - **Attention.** In the five weeks with surviving transcripts, 320
>   typed prompts, with a median of 11 words, steered 1,263 agent
>   sessions. That came to about two hours of attention on each of 17
>   active days. A third of the prompts were approvals. Output followed
>   that attention closely: the near-idle week of 2026-11-16 used $28 of
>   tokens and produced almost nothing.
> - **Cost.** The whole project used about $6,500 of tokens at API list
>   price. It ran on a subscription. The Fable security reviewers cost
>   almost as much as the Opus builders, with a quarter of the calls.
> - **The rails.** No agent did lasting damage. In five weeks the harness
>   refused about 1,800 agent actions, though. Nearly all were git
>   commands the worktree isolation couldn't verify. A few were `rm -rf`, and twice an
>   agent tried `git reset --hard`. The closest call was an agent's pull
>   request that bumped Go on the day an advisory came out, which the
>   maintainer closed. So the factory stayed on the rails because the
>   guardrails were part of it. They were tuned as often as the agents.
> - **Reviews.** The `/code-review` skill ran inside a code-reviewer
>   agent, 154 times. Security review ran through the project's own
>   security-reviewer agent, on Fable. The built-in `/security-review`
>   command wasn't used.

Working with a lot of AI review, I found and reported several security
vulnerabilities in underlying dependencies and systems, for which
standardized
[fuzzing](https://github.com/wraithbox/wraithbox/blob/main/.github/workflows/fuzz.yml)
was instrumental. I developed an expansive suite of security
requirements, threat models, design briefs, and high-density
specifications and developed an implementation consistent with those
specifications. My approach of having all these on a public website is
novel. I know of no project that adheres to a similar standard.

> **Claude adds: the design, and where it outran the build**
>
> The design corpus is about 57,000 lines and 490,000 words:
> 17 specs in 133 pages, 40 requirements, 22 threats, about 850 test
> cases, 37 spikes, 58 review briefs and 13 research notes, with about
> 7,650 ID cross-references between them and about 5,000 more from the
> code. A control can be followed from SEC00-index to the spec page to
> the comment where the code enforces it.
>
> The spikes were the best part. Four answered "no" before any code
> was written and changed the design (X17-image-build, X04-tls-inspection,
> X05-fs-benchmark, X33-restore-downgrade). Four more tested the harness
> itself (X34 to X37).
>
> The rest of the design ran ahead of the code. The specs grew by
> another 52% after the milestone that declared them done. No product
> spec ever reached the Approved or Implemented status, so the specs
> don't record what was built. The 300-line page limit became a target:
> 16 pages sit at exactly 299 lines. A single run of Claude Code in a VM,
> for the review demo, found a first-run problem that thousands of lines
> of S14-claude-in-guest had missed.
>
> Most of the fuzzing value came while each target was written, from
> the properties it checks. The daily run passed 32 of its 33 nights.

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

> **Claude adds: what I'd tell the next project**
>
> These are the lessons in the record, in the order I'd act on them.
>
> 1. **Build the thin path first.** With agents, building each component
>    is quick, and wiring the components together is the
>    scarce work. Wraith Box built its controls deep and well tested. The one
>    path a user would take through them was left for later, and it
>    never got built.
> 2. **Give follow-ups a bar to clear.** AI reviewers, the security
>    reviewer most of all, find something on almost every pull request
>    and rate it high. Without a bar for filing, a follow-up, and a cap
>    on review rounds, the backlog grows as fast as it closes.
> 3. **Keep the status machine-readable.** Spec statuses that nobody
>    updates mean that every progress report starts from scratch.
> 4. **Treat the guardrails as product.** The permission rules, the
>    worktree isolation, and the classifier stopped real mistakes. They
>    also refused a lot of legitimate work, and that friction was a cost
>    in every week.
> 5. **Show the agents their own cost.** The maintainer had to tell
>    agents what their sessions cost, because the agents couldn't see
>    it.

### Continuing the work

If anyone wishes to continue development of Wraith Box or adopt its
code, everything is available for that on
[GitHub](https://github.com/wraithbox/wraithbox) under the Apache
License, v2.0. I'm open to proposals to transfer the domain name and
GitHub organization. (The trademark is not registered.)

Cheers and happy hacking,

Leo Simons

### Where to look

- [R14-retrospective](docs/research/R14-retrospective.md): Claude's full retrospective, with the numbers
  behind the notes above.
- The [review of 2026-12-07](https://wraithbox.nl/talks/2026-12-07/): the talk that led to
  the decision.
- [Campaign reports](https://wraithbox.nl/campaigns/w00-index/): what each unattended run
  of agents built and spent.
- [R09-v1-progress-and-quality](docs/research/R09-v1-progress-and-quality.md), [R10-campaign-efficiency](docs/research/R10-campaign-efficiency.md),
  [R12-model-fit-by-role](docs/research/R12-model-fit-by-role.md) and [R13-backlog-convergence](docs/research/R13-backlog-convergence.md): earlier
  measurements of the project and its harness.
- The [design overview](https://wraithbox.nl/design/) and S00-index: the design as it stood.
- [`archive/github/`](archive/github/) in the repository: every issue, pull request,
  comment and review as they were when development stopped.

## What Wraith Box was designed to be

Wraith Box was designed to run Claude Code inside an isolated virtual
machine, with one command:

```bash
cd ~/src/my-project
wb claude                      # instead of: claude
wb claude --resume             # everything after `claude` goes to claude unchanged
wb --isolated claude           # wb's own flags go before the command
wb diff <session>              # review the work that came back
wb land <session>              # fetch it into your repo as a branch
```

Every command was to go through `wb`, `gh`-style: `wb [wb flags] <command> [args]`.
Of the commands above, only `wb claude` exists, and it never ran
Claude Code end to end.

### Why

Coding agents are most useful when they can run tools without asking for
permission at every step. Doing that directly on your Mac hands the agent
everything you can reach: your files, credentials, other repositories, and
accounts. A single prompt injection in a README, an issue, or a dependency
is enough to turn that access against you.

Wraith Box assumes the agent may be adversarial and capable, and enforces
every control that matters **outside** the sandbox:

- **Separate kernel.** Claude Code and every tool it starts run in a guest
  VM with native tooling for its OS. First target: macOS guests on Macs
  (Apple Virtualization framework) with Homebrew, Xcode command line
  tools, optionally Xcode.
- **No host files.** Nothing from your machine is mounted into the guest. The
  project arrives as a git clone; the agent's work comes back as a git
  branch you review and land. Changes to files your machine or CI might
  execute (hooks, build scripts, workflows) are flagged.
- **No secrets in the guest.** Not even the model credential. The guest
  holds placeholders; a host-side proxy strips whatever the guest sends
  and injects the real credential, so a token smuggled in by an attacker
  is never used.
- **Default-deny network.** Every packet from the guest goes to a
  userspace network stack on the host. Only allowlisted hostnames
  resolve, connections go only through a policy-enforcing proxy, pushes
  are limited to the project's own repositories, and fresh or vulnerable
  package versions are refused.
- **Fast.** A warm VM and a git clone on guest-native storage aim for a
  prompt in a few seconds and near-native filesystem speed.

### How it fits together

![The processes on the host and in the guest. Two channels cross the VM boundary: the host-guest socket, which wb-hostd terminates, and Ethernet frames, which wb-netd terminates.](docs/spec/S04-architecture/S04-00-architecture.svg)

Start reading at [S03-requirements](docs/spec/S03-requirements.md), the
[security requirements](docs/requirements/SEC00-index.md), then
[S04-architecture](docs/spec/S04-architecture/S04-00-architecture.md). Every spec is listed in
[S00-index](docs/spec/S00-index.md), and S01-spec-based-development
explains the IDs.

| Spec | Topic |
|---|---|
| [S03](docs/spec/S03-requirements.md) | The problem, and where the requirements are |
| [S04](docs/spec/S04-architecture/S04-00-architecture.md) | Architecture: processes and boundaries |
| [S05](docs/spec/S05-cli/S05-00-cli.md) | The `wb` command |
| [S06](docs/spec/S06-vm-lifecycle/S06-00-vm-lifecycle.md) | Images, VMs, guest users, guest agent |
| [S07](docs/spec/S07-egress-gateway/S07-00-egress-gateway.md) | Network stack, DNS, proxy, dependency gate |
| [S08](docs/spec/S08-workspace-and-git/S08-00-workspace-and-git.md) | Workspace and the git round trip |
| [S09](docs/spec/S09-policy-credentials-audit/S09-00-policy-credentials-audit.md) | Policy, credentials, certificates, audit |
| [S10](docs/spec/S10-tech-stack/S10-00-tech-stack.md) | Languages, libraries, packaging |
| [S11](docs/spec/S11-verification-and-spikes.md) | Verification: test layers, release gate, CI |
| [S12](docs/spec/S12-platforms/S12-00-platforms.md) | Host and guest platforms, WSL |
| [S13](docs/spec/S13-guest-confinement/S13-00-guest-confinement.md) | Guest confinement: Seatbelt, Network Extension, Endpoint Security |
| [S14](docs/spec/S14-claude-in-guest/S14-00-claude-in-guest.md) | Claude Code in the guest: install, user configuration, agent interface |
| [S15](docs/spec/S15-least-privilege/S15-00-least-privilege.md) | Least privilege on the host: rights, the secret store, access rules, the guest admin user |
| [S16](docs/spec/S16-terminal-stream/S16-00-terminal-stream.md) | The filter on guest output to the host terminal |
| [S17](docs/spec/S17-install-and-upgrade/S17-00-install-and-upgrade.md) | Building, installing and upgrading the bundle; downloads for image builds; migrations |

### Platforms

| Host ↓ / Guest → | macOS | Linux (Ubuntu LTS) | Windows 11 |
|---|---|---|---|
| macOS 27+, Apple Silicon | **first target**, partly built | planned | planned |
| Windows 11 Home / Pro (and `wb` inside WSL) | not possible | planned | planned |
| Linux (Ubuntu LTS) | not possible | planned | planned |

No root or administrator rights and no extra user accounts on the host
at run time. Most code is cross-platform Go; platform-native code (Swift
on macOS) is kept to small, separate components. See
[S12-platforms](docs/spec/S12-platforms/S12-00-platforms.md).

### Development

Go (built and tested on macOS, Linux, and Windows) and Swift (macOS),
plus an Astro Starlight documentation site published at
[wraithbox.nl](https://wraithbox.nl). Toolchains and tasks are managed
by [`mise`](https://mise.jdx.dev/). Swift comes from Xcode.

```bash
mise trust && mise install   # pinned toolchains
mise run install             # docs site dependencies
mise run ci                  # lint + typecheck + test + build (offline)
mise run vuln                # dependency vulnerability scan (network)
mise run doc:dev             # docs site dev server
```

```
packages/
  wraithbox-go/      wb, wb-hostd, wb-netd, wb-proxyd, wb-guestd, internal/platform
  wraithbox-swift/   wb-vmd for macOS and the WraithBoxVM library
  wraithbox-doc/     documentation site
docs/spec/           specifications
```

The tools are pinned to their versions of December 2026, and `mise
install` may fail as those releases age. [AGENTS.md](AGENTS.md) holds
the conventions the agents followed, and [CONTRIBUTING.md](CONTRIBUTING.md)
the contribution process as it was.

## License

Apache-2.0. See [LICENSE](./LICENSE).
