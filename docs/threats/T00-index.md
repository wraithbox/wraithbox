# T00 - Threat model

**Purpose:** Who Wraith Box defends against, what it protects, what it
trusts, and which risks it accepts rather than solves.

| ID | Description | Status |
|----|-------------|--------|
| T01-allowed-channels | Data through allowed channels | Accepted |
| T02-dns-names | Data in DNS names | Accepted |
| T03-hypervisor-escape | Hypervisor escape | Accepted |
| T04-bad-approvals | Bad approvals | Accepted |
| T05-cross-proj-clones | Other projects' clones after guest root | Accepted |
| T06-forged-labels | Forged program labels after guest root | Accepted |
| T07-ungated-sources | Dependencies from ungated sources | Accepted |
| T08-homebrew-ungated | Young Homebrew bottles | Accepted |
| T09-terminal-fingerprint | Host terminal facts in the guest | Accepted |
| T10-unnamed-credentials | Guest credentials in unnamed places | Accepted |
| T11-shared-vm-grants | Projects in one VM share network grants | Accepted |
| T12-shared-export | Sessions of a project share what they can fetch | Accepted |
| T13-new-project-grants | New projects share the work VM's grants | Accepted |
| T14-shared-proxyd | One proxy process serves both VMs | Accepted |
| T15-shared-toolchain | Projects in one guest share the toolchain prefix | Accepted |
| T16-hostd-landing | A compromised `wb-hostd` decides what `wb land` brings in | Accepted |
| T17-terminal-auto-links | Terminals make guest text into links | Accepted |
| T18-data-disk-persistence | Guest root persists on the data disk | Accepted |
| T19-pasted-login-code | A login code pasted into a guest | Accepted |
| T20-config-root-links | Links inside a configuration root | Accepted |
| T21-shared-graphics-cache | The VMs share a graphics cache | Accepted |
| T22-guest-kernel-panic | A guest process can panic its own VM's kernel | Accepted |

## Model

**Adversary.** Instructions or code running inside the guest with full
guest root: a prompt-injected or misaligned agent, a malicious dependency,
or a tool the agent runs. It can read everything in the guest, craft any
packet, and try every protocol on every interface it can see.

**Assets.** Host files; host credentials including the model credential;
the user's repositories and online accounts; other projects' code; the
integrity of the user's working tree and future host-side executions; the
user's attention (approval fatigue is an attack surface).

**Trusted.** Host kernel and the platform's hypervisor and virtualization
API (S12-platforms); the host user account, including the user's WSL
distributions on Windows; Wraith Box host binaries; the platform's
credential store and hardware key store (Keychain and Secure Enclave on
macOS); the operators of allowlisted services (as services, not their
content); Apple's macOS restore images, as the system trust store and
the Virtualization installer's signature check accept them;
Claude Code releases, as Anthropic's release key signs them
(S17-03-downloads, and I262 for the installer's
check); and the host's Xcode and the simulator runtimes the user
exported, as Apple's code signature accepts them (S06-14-xcode-image).

**Boundaries.** (1) the VM; (2) the host-guest socket RPC surface to
`wb-guestd` (vsock or the platform equivalent); (3) the virtual NIC
packet surface to `wb-netd`; (4) git objects returning to the host;
(5) user approvals; (6) the host terminal stream: the guest output
that `wb` writes to the user's terminal emulator, which acts on some
escape sequences on the host, and the replies the emulator sends back
(S16-terminal-stream). What host programs such as `git log`
print about returned work after `wb land` is outside it
(T04-bad-approvals).

**Accepted residual risks**, documented rather than solved:

- **T01-allowed-channels: Data through allowed channels.** Data sent through allowed operations to allowed destinations,
  for example a push to an allowed repository that is public, or prompt
  content sent to the model provider. A host in pass mode is one of
  these channels: `wb-proxyd` relays its bytes without reading them,
  so no HTTP policy applies to what the guest sends it. Only the user
  can make a host a pass host, each one is audited, and a host with a
  credential binding or a built-in profile can't be one
  (S07-07-hosts-and-modes, "Modes, per host", and B40-learn-pass-modes).
  A pass host on a shared front end, such as a CDN, can carry in its
  encrypted bytes the name of any site behind that front end, in the
  inner `Host` header. That channel reaches past `wb-proxyd`'s check
  of the SNI. `wb-proxyd` parses every ClientHello the client sends
  to a pass host until the server's ServerHello, a second one after a
  HelloRetryRequest included. It resets a ClientHello with ECH or
  another SNI, and resets client data sent before that ServerHello.
  That closes the same channel through ECH (S07-15-non-http-streams). A raw TCP entry is a
  channel of the same kind: `wb-proxyd` relays its bytes to one named
  host and port without reading them, and it has the rules of a pass
  host (S07-15-non-http-streams, and
  B47-non-http-streams). A name whose zone someone else controls can
  point any of these channels at a network on public addresses that
  the host reaches through a route other than its own links, such as
  a VPN. `wb-proxyd` refuses only the address ranges, interface
  addresses and on-link prefixes that S07-07-hosts-and-modes, "Upstream address", lists.
- **T02-dns-names: Data in DNS names.** Data encoded in DNS names under allowed wildcards, bounded by a
  lookup budget per VM (S07-03-dns).
- **T03-hypervisor-escape: Hypervisor escape.** Escape from the hypervisor.
- **T04-bad-approvals: Bad approvals.** A user approving a malicious request or merging a malicious
  change despite the flags. The guest chooses which names it looks up,
  so it can raise requests to wear down the user's attention, and the
  limits on pending and new requests per VM bound that. A request for
  an internationalized name whose Unicode form mixes scripts or uses
  confusable characters shows a warning
  (S09-10-approval-flow). An ASCII name that
  looks like another, such as `github.corn`, doesn't get a warning.
- **T05-cross-proj-clones: Other projects' clones after guest root.** After a guest root escalation inside the shared work VM, read or
  write access to other projects' guest clones (code only; no secrets are
  present; changes still return only as reviewable branches). A
  repository the user doesn't trust runs in the isolated VM to avoid
  this, with `--isolated` or `placement = isolated`, but a new project
  starts in the work VM (T13-new-project-grants). The isolated VM
  doesn't isolate its tenants from each other: sessions started with
  `--isolated` and projects marked shared are co-tenants there, though
  they hold the repositories most likely to be hostile. They share
  their clones after guest root in the same way, and their network
  grants even without it (T11-shared-vm-grants). Only a project with
  `placement = isolated` that isn't marked shared has the VM to itself
  (S06-04-vms-and-placement). The maintainer accepted this co-tenancy
  on I42 (2026-10-06, B42-trust-placement).
- **T06-forged-labels: Forged program labels after guest root.** After a guest root escalation, forged program identities in the
  guest confinement layer (S13-guest-confinement). Rules narrowed to named
  programs or to a project then act as the union of the VM's grants
  (T11-shared-vm-grants). The host floor (SEC05-default-deny,
  SEC06-repo-writes) still holds.
- **T07-ungated-sources: Dependencies from ungated sources.** The dependency gate
  (SEC07-dep-gate) covers the npm, PyPI, Go module proxy and crates.io
  hosts only. A dependency fetched from another allowed host skips the
  minimum age and the vulnerability check: Go with `GOPROXY=direct` or
  `GOPRIVATE` from a git host, `git+https:` and `github:` dependencies,
  archive downloads from a git host, cargo `git` dependencies, and
  registry mirrors the user approved (S07-12-dependency-gate).
- **T08-homebrew-ungated: Young Homebrew bottles.** Homebrew bottles from
  `homebrew/core` are not age-gated or checked against OSV. Homebrew has
  one version per formula and signed metadata, so the only option would
  be refusing young bottles, which fails about a third of popular
  formulae (X21-dep-gate-registries).
- **T09-terminal-fingerprint: Host terminal facts in the guest.** The
  guest learns the host terminal's name and version, its colors, the
  window size in cells and pixels, the state of its modes, and which
  program states it shows, from the
  replies to the queries S16-terminal-stream passes, and from the `TERM`,
  `TERM_PROGRAM`, `TERM_PROGRAM_VERSION`, `COLORTERM`, `LANG`, `LC_ALL`,
  and `LC_CTYPE` variables that cross into the guest session. Claude Code needs them
  to choose its output. No passed query returns clipboard or file
  contents, or text the guest wrote.
- **T10-unnamed-credentials: Guest credentials in unnamed places.**
  `wb-proxyd` removes `Authorization`, `Proxy-Authorization` and
  `Cookie` on every inspected host. On the hosts of a built-in profile
  it removes the headers and refuses the query parameters and body
  fields the profile names. A
  guest's own credential somewhere else reaches the host: another
  header or parameter on a host without a built-in profile, a nested
  JSON field, a WebSocket `Sec-WebSocket-Protocol` value or first
  message, or a signed URL the guest made for its own storage bucket.
  The guest then acts as its own account there, within the methods
  policy allows there. An approval grants read methods only
  (S07-17-approvals-and-learning, "What an approval grants"). The user's
  credentials are never in the guest (SEC04-no-guest-secrets), and the
  git hosts of SEC06-repo-writes get the git hosting profile, a
  self-hosted one with every kind's names (X22-no-guest-credentials,
  and S07-08-requests-and-credentials, "Named places").
- **T11-shared-vm-grants: Projects in one VM share network grants.**
  The host sees one guest address per VM, and can't tell which
  project user, session or program opened a connection. So it enforces
  network policy, credential bindings and approvals per VM, as the
  union of those of the projects with a session in the VM
  (S07-01-per-vm-policy). This holds in any VM: the
  work VM, and the isolated VM when `--isolated` sessions or shared
  projects run there together. Any process in the VM, without guest
  root, can use what every project with a session there was granted:
  - its credential bindings and its write grants;
  - its dependency-gate overrides, which apply VM-wide;
  - the hosts approved for it, and session approvals, which hold for
    the VM until the sessions running at approval end.

  The projects also share the VM's availability. One project can use
  up the wildcard budget, the approval request rate and pending cap,
  and the detection-finding rate limit for the others, and the
  strictest limit any of them sets applies to all. Guest root can
  also fake a leftover-process result, which locks the VM against new
  sessions until the user ends the running ones and stops and starts
  the VM (S06-10-leftover-processes). That cost stays in
  the VM, and the user can recover from it. Per-project and
  per-session rules narrow the union only by a label the guest
  reports, which guest root can forge (T06-forged-labels), and until
  X14-flow-attribution delivers labels nothing narrows it. Credentials
  still never enter the guest (SEC04-no-guest-secrets), the floor of
  SEC05-default-deny holds for the whole VM, and returned work still
  lands per project and session (S08-workspace-and-git). Conflicting
  modes and bindings refuse the joining session, and the join notice
  says what becomes reachable. A project whose grants must stay apart
  is set to `placement = isolated`, and `wb-hostd` gives it the
  isolated VM to itself (S06-04-vms-and-placement). With
  NFR05-two-macos-vms, one such project runs at a time, and
  `--isolated` sessions wait meanwhile. The maintainer accepted this
  on I36.
- **T12-shared-export: Sessions of a project share what they can
  fetch.** A project's `export.git` holds the refs that any live session
  of the project selected (S08-02-export-repository).
  Over protocol v2 `upload-pack` serves any object it holds to a client
  that names its ID, and `uploadpack.hideRefs` only trims the list of
  refs it offers (X07-git-round-trip). So a session's guest can fetch
  the start commits and selected refs of the project's other live
  sessions, also when the user selected them for that other session
  only. A guest also keeps every object it fetched earlier in the
  project user's clone, after the ref left the selection and
  `export.git` was pruned. Pruning stops only later fetches. Everything
  here is the user's own repository content, selected for a session of
  the same project, and the project's sessions share one guest user.
  Other branches, tags, notes and the stash never reach `export.git`,
  and other projects have their own (SEC04-no-guest-secrets). Proposed
  in PR123 (B41-git-data-scope).
- **T13-new-project-grants: New projects share the work VM's grants.**
  A newly registered project has `placement = work`
  (S06-04-vms-and-placement). So the first session in a freshly cloned
  repository, the likeliest place for a prompt injection, runs in the
  work VM. Any process in it can use the network grants, credential
  bindings and approvals of every work-VM project with a session
  running alongside it (T11-shared-vm-grants), and after guest root
  their clones (T05-cross-proj-clones). The user avoids this for a
  repository they don't trust by passing `--isolated`, or by running
  `wb project place isolated` before the first session (S05-cli).
  Credentials still never enter the guest (SEC04-no-guest-secrets),
  and the floor of SEC05-default-deny holds. The maintainer accepted
  this on I42 (B42-trust-placement), because projects in the work VM
  still run as separate guest users.
- **T14-shared-proxyd: One proxy process serves both VMs.** One
  `wb-proxyd` serves the work VM and the isolated VM
  (S04-architecture, "Processes"). A guest that finds a way to crash
  it takes the other VM's network down too, until `wb-hostd` restarts
  it, and until the next session start once `wb-hostd` gives up after five exits in ten
  minutes (S04-07-supervision, "Restarting a daemon"). The other VM
  also shares `wb-proxyd`'s blocked event channel
  (`event-channel-blocked`) and the secret store prompts its restarts
  cause. This costs availability, not egress: while `wb-proxyd` is
  down or blocked, both guests get resets and refusals. A VM's audit
  budget doesn't hold `wb-proxyd`'s event channel: `wb-hostd` counts
  the margin past a budget per sender, and stops the VM whose sender
  passes it with `event-budget-ignored`. So a guest whose `wb-netd`
  ignores its budget notices loses its own VM, not the other VM's
  network. A record `wb-proxyd` queued for a VM that was just stopped is
  written late, or dropped past a bound, and doesn't end `wb-proxyd`
  (S09-13-event-senders; S07-21-vm-end). The other way round, a
  compromised `wb-proxyd` can get any running VM stopped with
  `event-budget-ignored`, by sending records of that VM past its
  budget and the margin. That too costs availability, not
  egress. A
  VM's stop doesn't take the other VM's network down: `wb-proxyd`
  answers its end without waiting on the event channel, and only one
  that doesn't close the VM's sockets and streams in time is ended
  (S07-21-vm-end). A socket fault that no `wb-netd` can cause, such as a
  failed receive, ends it too (`handoff-proxyd-ended`), and so does an
  acknowledgment it misses for a running VM (S07-20-handoff-sockets,
  "Who a failure is charged to"). Proposed in PR171 (B48-process-supervision).
- **T15-shared-toolchain: Projects in one guest share the toolchain
  prefix.** Every project user runs tools from the one prefix that
  the toolchain user owns (S06-01-image-layers, "Toolchain prefix"). So
  the integrity of every project's tools rests on `homebrew/core`: its
  bottles, the Ruby of its formulae, and the `post_install` steps that
  run as the toolchain user when any project declares a formula. A
  compromised formula that one project declares can change the tools
  of every project in the guest. Bottles only, with no build from
  source, narrows what runs, and the bottles are ungated
  (T08-homebrew-ungated). Projects also share what the prefix's
  formulae read from it: `lib/python3.*/site-packages`,
  `etc/gitconfig` and the rest of `etc`, `share/zsh/site-functions`,
  and `lib/pkgconfig`. A project user can't write any of them, but
  one project's formulae decide what all of them hold. One project's
  formulae also use the guest's disk for every project, an
  availability cost that the manifest's caps bound. A project with
  `placement = isolated` that isn't marked shared has a guest, and so
  a prefix, of its own (S06-04-vms-and-placement). Proposed in PR178
  (X20-shared-homebrew, B31-shared-homebrew).
- **T16-hostd-landing: A compromised `wb-hostd` decides what
  `wb land` brings in.** `wb-hostd` faces the guest, and it may read
  every project's `export.git` and write every project's `landing.git`
  (S04-03-self-sandboxing, "Each host daemon is self-sandboxed"). A
  compromised `wb-hostd` writes `landing.git` directly, past the ref
  filter, the pack scanner, and the pre-receive check, so it can put
  any object of any project into a session's branch. Between `wb`'s
  checks of `landing.git` and its fetch, it can also swap
  `landing.git` for a link to any repository the user can read, or
  rewrite `objects/info/alternates` and the refs
  (S08-06-landing-on-the-host). `wb land` then
  brings those objects into a `wb/<session-id>` branch of the user's
  repository, and they leave the host only if the user pushes that
  branch. What still holds: the fetch checks every object it gets.
  It doesn't run a hook, or a command from `landing.git`'s
  configuration. `wb diff` and the summary flag risky paths, and
  `wb land` never checks out or merges (SEC03-no-host-exec). Neither
  `export.git` nor the user's repository is ever a repository that
  `wb-hostd` can write. Proposed in PR191 (I67).
- **T17-terminal-auto-links: Terminals make guest text into links.**
  The filter drops OSC 8, but terminals find URLs in plain text and
  make them links, and Ghostty 1.3 does that for paths too. A URL or
  path the guest prints opens on the host when the user clicks it, and
  a path names a host file, not the guest's. `wb` can't tell that text
  from other output without following the screen. A link opens only
  when the user clicks it (SEC03-no-host-exec). Seen in I62, accepted
  in I270.
- **T18-data-disk-persistence: Guest root persists on the data disk.**
  An update and break-glass replace a VM's system disk (and, for an
  update, its auxiliary storage), and keep its data disk
  (S06-03-image-updates, "Updates", and
  S15-04-guest-admin, "Break-glass"). So what guest root wrote to the
  data disk is still there next to the fresh system disk. That
  includes any file in a project user's home or clone, such as a git
  hook, and the session records. A planted file runs again when a
  project user's tools use it. The way out is the command that gives
  the VM a new data disk, `wb vm reset-data` (I289), at the cost of everything on it: each
  project's Claude Code state and commits not yet pushed. What still
  holds: the volume is mounted `nosuid` and `nodev`, so a setuid file
  left on it doesn't make a project user root (S06-05-disks, "Mounting
  the data volume"). `wb-guestd` checks the mount root and each home
  with `lstat`, refuses a home with the wrong owner or mode, and parses
  the session records as untrusted input. Users are recreated with the
  IDs the host kept for them, and the host hands out each ID once, so
  a recreated user can't own another project's home
  (SEC08-proj-isolation). Nothing from the data disk runs before the
  admin password rotates (S15-04-guest-admin, "What first contact
  relies on"). The persistence stays on that VM's data disk, and guest
  root still doesn't control enforcement, secrets, or policy
  (SEC11-root-gains-nothing). Proposed in I236.
- **T19-pasted-login-code: A login code pasted into a guest.** Claude
  Code in the guest can print a real authorize URL with its PKCE
  challenge. It builds that URL without a request, so refusing
  `/v1/oauth/hello` wouldn't stop the prompt
  (S14-04-commands-and-endpoints, "Browser login"). A user who opens
  it, signs in on the host, and pastes the code into the guest gives
  the guest a code and its verifier. `wb-proxyd` refuses the code
  exchange, so the guest can't redeem them through it. It can send
  them out through a channel that policy allows (T01-allowed-channels),
  and they can be redeemed elsewhere. `wb` tells the user never to
  paste a login or `setup-token` code into a guest, at a project's
  first session and in `wb help`. The terminal stream doesn't filter
  the authorize URL (B15-browser-login). Proposed in I237.
- **T20-config-root-links: Links inside a configuration root.** `wb`
  resolves each allowlisted entry of the user's `~/.claude/` once,
  following links, to get its root. Inside that root it follows a link
  only when the link's target stays in the root
  (S14-02-user-configuration, "Symbolic links"). The root can be in a
  repository the user merged the guest's work into. A link the agent
  committed there can name a file of that repository that the guest
  never got, such as an ignored `.env`. Only the secret scan stands
  between that file and the guest (S14-03-configuration-filter,
  "Secret scan"). A link whose target leaves the root, a root that
  `wb` refuses, and `.claude.json` are still skipped unread. Proposed
  in I237.
- **T21-shared-graphics-cache: The VMs share a graphics cache.**
  The graphics device, keyboard and pointer stay in the device set for
  now (S06-06-devices-and-warm-start, "The graphics device"). For them,
  the profiles of the work VM's and the isolated VM's `wb-vmd` both
  allow read and write on the same entries of the per-user cache, the
  ones whose names start with `com.apple.metal-` and
  `com.apple.paravirtualizedgraphics-` (S04-03-self-sandboxing, "The `wb-vmd` profile"). So the
  Virtualization service processes of the two VMs read and write one
  directory, which Wraith Box neither controls nor reads. A guest that
  can steer what its service process caches there can pass data to
  the other VM, through an entry's contents or whether it exists. A
  flaw in the code that reads an entry would let one VM reach the
  other VM's service process (SEC08-proj-isolation). What the entries
  hold, and how much of it a guest chooses, isn't measured. Neither VM
  gets the other's disks, bundle, or network through it.

  The build VM shares the cache too. The `wb-vmd-install` profile is
  the `wb-vmd` profile plus the install rules
  (S04-10-vmd-install, "`wb-vmd-install`"), and the entries stay on
  the host's disk between runs. So a work or isolated VM can leave
  entries that a later `wb image build` may read, in the service process
  of the build VM. The disks of that VM become the sealed image that
  every later VM is cloned from (S06-02-image-build). A flaw in the
  code that reads an entry could reach that process, and so change
  the image before sealing. The sealing scan checks the image
  for what it lists, not for every change (S06-02-image-build,
  "Sealing").

  V1-M6-release-gate checks whether a guest works without the
  devices. If they leave the set, the profiles are ablated again, and
  the channel closes when these entries go. Proposed in I247.
- **T22-guest-kernel-panic: A guest process can panic its own VM's
  kernel.** In X31-admin-channel a guest-side operation by an
  unprivileged user in a macOS 27.2 guest stopped the guest's kernel,
  and the guest rebooted. Which users and states trigger it is open in
  I615. The full reproduction and the panic report are held back from
  the public docs until the maintainer says otherwise.

  The cost is the availability of that VM. Every session in it is
  lost, and each lost session's work waits on the data disk for
  recovery (S06-11-reconnect-and-recovery, "Lost" and "Recovery"). Only
  writes the guest flushed survive, and a data disk the guest can't
  mount after the crash is lost (S06-05-disks, "Durability" and "After
  a crash"). An in-place reboot isn't a cold stop, so a kill pending
  across it fails closed: the VM refuses new sessions until a stop and
  start (S06-10-leftover-processes, "Failing closed"). In the work VM,
  one project can so stop the sessions of every project in it. A
  project with `placement = isolated` that isn't marked shared has a
  guest of its own (S06-04-vms-and-placement).

  The host is outside it by design. A guest that stops its own kernel
  does to the host only what guest root can already do: its sessions
  are marked lost and their grants leave the VM
  (S06-11-reconnect-and-recovery, "What a lost session counts as"), and
  every control is enforced on the host (SEC11-root-gains-nothing). An
  escape from the VM stays the accepted risk of T03-hypervisor-escape.

  The session profile narrows it, once built, for a session's
  processes: it denies `AF_VSOCK` sockets (S13-02-filesystem-profile,
  "Host-guest socket"). That deny is specified, and measured on macOS
  27.0.1 only (X27-vsock-confinement). Whether a session's process can
  get outside the profile is open in I615. Processes outside it aren't
  narrowed:

  - the processes of S13-02-filesystem-profile, "Known gaps":
    LaunchServices, `launchd` services and simulators;
  - the toolchain steps of S06-01-image-layers, which run as the
    toolchain user. A formula that one project declares can so stop
    the VM for every project in it (T15-shared-toolchain), and
    I615 considers running those steps under a profile with the same
    deny.

  Guest root is already in the model (T05-cross-proj-clones,
  T06-forged-labels, T18-data-disk-persistence), and
  SEC11-root-gains-nothing holds. The security review of PR619 asks
  for a report to Apple before V1-M6-release-gate. Proposed in I615.
