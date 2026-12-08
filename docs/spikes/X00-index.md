# X00 - Spikes

**Purpose:** The open questions that must be answered by a throwaway
prototype before work builds on them, in the order they are taken up.

Each spike is a throwaway prototype with a yes/no answer, and its result
is written up before dependent work starts.

Each spike is one GitHub issue titled `X<NN>-<slug>: <name>`. Its
throwaway code stays on a `spike/x<NN>-<slug>` branch that is kept and
never merged. The written result is `docs/spikes/X<NN>-<slug>.md`, next
to this index, and is merged together with any spec change the answer
forces. A new open question gets the next free number here before it is
filed, and `mise run doc:index` adds its row. The workflow is in `docs/agents/spikes.md`.

| ID | Description | Status |
|----|-------------|--------|
| X01-model-credential | Model credential via the proxy | Answered 2026-10-12: yes for a long-lived token. Decided 2026-10-12 (I60): A2, the model only with the event log denied by the host, and the long-lived token as a supported mode for V1. Answered 2026-10-15 (I15): yes, with conditions, for the browser login. Decided 2026-10-15 (I15): not in V1, and no filter for the authorize URL |
| X02-warm-start | Warm start | Answered 2026-10-04: yes, with conditions. Decided 2026-10-04 (I16): an idle VM keeps running while the host is locked and is saved after unlock |
| X03-network-path | Network path | Answered 2026-10-05: yes, with conditions |
| X04-tls-inspection | Inspection compatibility | Answered 2026-10-08: no |
| X05-fs-benchmark | Filesystem benchmark | Answered 2026-10-05: no. NFR02-fs-speed is not met for `npm ci` with any disk setting, and the data disk uses full sync. Decided 2026-10-06 (I19): NFR02-fs-speed is a goal outside the release gate |
| X06-guest-xcode | Guest users and Xcode | Answered 2026-10-08: yes, with conditions. Follow-up measured 2026-11-10 (I624): the export is a directory per runtime with a signed disk image, both code requirements hold and fail on a changed byte, the confined shim builds the Xcode disk, and the guest steps work offline with `simctl runtime add`. Attended steps 2026-11-10: Xcode accepts an older license record, and the check compares the license ID only. The developer-site install needs a third requirement branch, `identifier "com.apple.dt.Xcode" and anchor apple` |
| X07-git-round-trip | Git round trip | Answered: yes, with conditions |
| X08-data-disk | Data disk for homes | Answered 2026-10-12: yes, with conditions. Decided 2026-10-12 (I22): 1A, the host formats the data disk APFS, and 2A, in the `wb-diskfmt` shim. Follow-up answered 2026-10-26 (I228): the host-made volume is not encrypted, gives freed space back at each clean shutdown or cold boot while mounted `nobrowse`, and formats under the confined shim. Decided 2026-10-26 (I228): A, keep `nobrowse` |
| X09-keychain-unsigned | Keychain access without a signing identity | Answered 2026-10-13: yes between updates, no across an update, and no permanent Secure Enclave key. Decided 2026-10-15 (I23): 1D, with 1A until X29-dev-signing, and 2A |
| X10-linux-hypervisor | Linux VMM and packet transport | Open |
| X11-windows-host | Windows host through HCS | Open |
| X12-wsl-channel | WSL client channel | Open |
| X13-windows-guests | Windows guests on a macOS host | Open |
| X14-flow-attribution | Guest flow attribution | Open |
| X15-endpoint-security | Endpoint Security entitlement | Open |
| X16-openshell-linux | OpenShell for Linux guests | Open |
| X17-image-build | Unattended image build | Answered 2026-10-07: no |
| X18-vsock-handoff | Host-guest socket and descriptor hand-off | Answered 2026-10-05: yes, with conditions |
| X19-terminal-filter | Terminal stream filtering | Answered |
| X20-shared-homebrew | Homebrew with more than one project user | Answered 2026-10-07: yes, with conditions |
| X21-dep-gate-registries | Dependency gate on real registries | Answered 2026-10-04: yes, with conditions |
| X22-no-guest-credentials | Clients without guest credentials | Answered 2026-10-05: yes, with conditions |
| X23-sandboxed-daemons | Self-sandboxed Go daemons on macOS | Answered: yes with conditions. `wb-proxyd` Keychain part answered 2026-10-15 (I61): yes |
| X24-openshell-artifacts | OpenShell artifacts | Answered 2026-10-05: yes, with conditions |
| X25-vmd-sandbox | Self-sandboxed `wb-vmd` | Answered 2026-10-06: yes, with conditions. Only `wb-vmd`'s code keeps a NAT network from the guest. Decided 2026-10-12 (I64): 1A, one `wb-vmd` per VM, and 2A, the `wb-vmd-install` entry |
| X26-pre-receive-check | Push checks before the quarantine lands | Answered 2026-10-05: yes, with conditions |
| X27-vsock-confinement | vsock confinement of project users | Answered 2026-10-06: yes, with conditions |
| X28-git-alloc-limit | git's allocation cap against delta bombs | Answered 2026-10-06: yes, with conditions |
| X29-dev-signing | Keychain access group for development builds | Answered 2026-10-15: yes, with conditions. Decided 2026-10-15 (I248): no Keychain backend for a build without a team signature |
| X30-installer-trust | Installer refusal of a changed restore image | Answered 2026-11-08: yes, with conditions. The signing server and the restore OS refuse a changed image, and the install contacts Apple from a service the profile doesn't confine |
| X31-admin-channel | A root shell from a second guest daemon | Answered 2026-11-08: yes, with conditions. Decided 2026-11-10 (I614): A |
| X32-project-metrics | Measuring V1 progress, effort and quality | Answered 2026-11-02: yes, with conditions. Repeat it at each milestone close through I544, using `cost-state` for cost and a time log to calibrate the human model. Never repeated: no milestone closed after V1-M2 on 2026-10-31, and I544 was still open when development stopped on 2026-12-08 |
| X33-restore-downgrade | Restore image downgrade | Answered 2026-11-29: no. Apple's signing server signs VM builds back to 13.0, and the version `VZMacOSRestoreImage` reports comes from the unsigned build manifest |
| X34-review-replay | Replaying a campaign's reviews | Answered 2026-11-29: yes. The replay works and was useful, within the noise of measuring a harness and a model together. Setups run once each must differ by 7 or more of 58 reference defects to be more than chance, or by 5 or more in the mean of two runs. X35-security-review-model, X36-review-lanes and X37-sonnet-builder each reached a decision with it. |
| X35-security-review-model | The security reviewer on a cheaper model or at lower effort | Answered 2026-11-29: no. Neither Opus 5.5 at high nor Fable 5.2 at medium finds the same defects: 26 and 24 of 57 against today's 34 and 40. Decided 2026-11-29 (I824): A, not an improvement, the security reviewer stays on Fable 5.2 at high. |
| X36-review-lanes | A review skill of our own, in lanes | Answered 2026-11-29: no. By setup: yes with conditions, not met, for our own first pass on Opus, no for the first pass on Sonnet and for the lanes on Opus, and no on weaker evidence for the mixed lanes. Decided 2026-11-29 (I825): not an improvement, today's two reviewers and the built-in skill stay, no setup of this spike is adopted, and I841 is closed as not planned. |
| X37-sonnet-builder | A builder on Sonnet | Answered 2026-11-29: no. All four Sonnet rebuilds passed the gate for 18% of the cost, and the blind judge preferred the original on all four. By kind of issue, one rebuild each: no for the spec issue, no by a small margin for the feature, yes with conditions for the `wb-netd` fix and the test fix. Decided 2026-11-29 (I826): not an improvement, builders stay on Opus 5.5. |

## Spikes

### macOS host, macOS guest (V1)

- **X01-model-credential: Model credential via the proxy.** Does Claude Code work with a
  placeholder credential while `wb-proxyd` injects the real one, for
  each supported authentication mode, including token refresh? If not,
  requirement SEC04-no-guest-secrets needs a documented exception and the threat model changes.
  OpenShell's Claude Code provider shows that an API key works. A Claude
  subscription login is the open part: OpenShell holds back from it
  until Anthropic approves an OAuth client identity for third-party
  tools ([OpenShell issue 3331](https://github.com/NVIDIA/OpenShell/issues/3331)), and a login shared with the host's
  Claude Code would race it on token refresh. The answer must say
  which login Wraith Box owns and how it is refreshed.
  Answered 2026-10-12 in the result page X01-model-credential: yes
  for a long-lived token from `claude setup-token`, given to Claude
  Code as a placeholder in `CLAUDE_CODE_OAUTH_TOKEN`, and awaiting
  decision on four points. API key mode wasn't run, and moved to
  I253. Answered 2026-10-15 for the browser login (I15): yes, with
  conditions. Claude Code works with placeholder access and refresh
  tokens when the host holds the real pair and makes every refresh,
  which rotates the refresh token each time. A login lasts about 30 days.
  Decided 2026-10-15 (I15): not in V1, and no terminal filter for the
  authorize URL (B15-browser-login).
- **X02-warm-start: Warm start.** Measure time to restore a macOS guest from saved
  state with a vsock device and a file-handle network attachment.
  Can a saved state be reused (cloned with its disks) more than once?
  Answered yes, with conditions, in the result page X02-warm-start.
- **X03-network-path: Network path.** A macOS guest boots on the file-handle
  attachment with the gVisor stack: gets a DHCP lease, resolves only
  allowlisted names, reaches only the proxy. Confirm no entitlement
  beyond virtualization is needed. Measure throughput. Answered yes,
  with conditions, in the result page X03-network-path.
- **X04-tls-inspection: Inspection compatibility.** Go-based, Swift-based, and Xcode
  clients accept a CA that only the guest trusts. List
  clients that pin certificates, and which clients reread trust
  without a restart, which sets the CA overlap
  (S09-07-ca-certificates, "Lifetimes"). The CA has no name
  constraints since I39. Answered no, in the result page
  X04-tls-inspection: every client that takes a CA file or variable
  accepts the CA and none pins, but `wb-guestd` can't add it to a macOS
  guest's system trust store, so URLSession clients reject inspected
  hosts and reach only pass hosts (decided on I185). Of the clients tested, only Python's `requests` rereads trust while it runs.
- **X05-fs-benchmark: Filesystem benchmark.** Data disk with default versus relaxed
  write-through settings, against the host, on the NFR02-fs-speed workloads.
  Answered no in the result page X05-fs-benchmark: `npm ci` stays under
  80% of the host with every disk setting, and the data disk uses full
  sync. Decided on I19: NFR02-fs-speed is a goal outside the release gate.
- **X06-guest-xcode: Guest users and Xcode.** Can builds and simulators run for a
  guest user without a GUI login? If not, Xcode sessions go to the
  isolated VM's console user. Answered yes, with conditions, in the
  result page X06-guest-xcode: everything runs without one except
  `xcodebuild test` on macOS, SwiftPM packages included, and launching
  a macOS app.
- **X07-git-round-trip: Git round trip.** Remote helper over vsock, read-only
  `upload-pack`, restricted `receive-pack` into the landing repository,
  flagging of risky paths. Answered yes, with conditions, in the result
  page X07-git-round-trip.
- **X08-data-disk: Data disk for homes.** Guest user homes on a second disk,
  surviving a system-disk replacement. Answered yes, with conditions,
  in the result page X08-data-disk: a volume the guest formats APFS is
  lost with its system disk, and one the host formats APFS before the
  first boot survives, with the users recreated from host state. Its
  follow-up (I228), in the same page, measured the host-made volume:
  it is not encrypted, `wb-diskfmt` formats it confined, and it gives
  freed space back at each clean shutdown or cold boot while mounted
  `nobrowse`.
- **X09-keychain-unsigned: Keychain access without a signing identity.** Confirm the
  fallback access-control model from S09-policy-credentials-audit and the Secure Enclave
  key creation for an ad-hoc signed binary. Answered in the result page
  X09-keychain-unsigned: the access-control list pins each binary by
  its cdhash, and after an update every item asks for the keychain
  file's password. A permanent Secure Enclave key needs an entitlement,
  and an ephemeral key's token object ID restores it in a later process.
  Decided on I23: development builds signed with the developer's own
  Apple Development certificate, after X29-dev-signing, failing closed
  after an update until then, and the CA key wrapped in a store item.
  X29-dev-signing then answered yes. I248 dropped the ad-hoc keychain
  file, and an ad-hoc signed build has no Keychain backend.

### Other platforms (S12-platforms)

These do not block v1, but each must be answered before work on its
platform starts.

- **X10-linux-hypervisor: Linux VMM and packet transport.** Pick a permissively licensed
  VMM over KVM that supports vsock, save/restore, copy-on-write disks,
  and a virtual TPM (for Windows guests), and a way to deliver guest
  Ethernet frames to `wb-netd` as an unprivileged user (no tap device,
  no `CAP_NET_ADMIN`, no unprivileged user namespaces). Measure NFR01-startup and
  network throughput.
- **X11-windows-host: Windows host through HCS.** On Windows 11 **Home** with only
  the Virtual Machine Platform feature: can a standard user create,
  start, save, and restore a VM through HCS? Is a Hyper-V socket
  available to it? How do guest frames reach `wb-netd` without a
  virtual switch that bridges to the host network? Can a Windows 11
  guest get a virtual TPM and Secure Boot? If any answer needs
  administrator rights, write up the smallest privileged component
  that would do (S12-platforms, SEC12-least-privilege).
- **X12-wsl-channel: WSL client channel.** `wb` in WSL 2 relaying through
  `wb.exe relay` over interop standard streams: terminal fidelity,
  window resizing, throughput of the git transport, latency to the
  first prompt. Compare with a Hyper-V socket from the WSL VM. For the
  git fetches of S08-10-wsl, also measure how
  `wsl.exe --exec` passes arguments that hold spaces and quotes, and
  whether `GIT_PROTOCOL=version=2` reaches the relayed `upload-pack`
  in both directions. Measure the MSYS path conversion of the Git for
  Windows `sh` on those arguments, with and without
  `MSYS_NO_PATHCONV=1`. Try a placeholder path in a place where user
  processes can't create files, under `/proc/self/` on WSL and under the Windows system
  directory on Windows. Once it works, that is the stricter choice
  over a path in an empty directory that `wb` creates.
- **X13-windows-guests: Windows guests on a macOS host.** Can the Virtualization
  framework boot Windows 11 for Arm in a supported way, including TPM
  and Secure Boot requirements and usable display and network drivers?
  If not, Windows guests on macOS stay unsupported; a second VMM on
  macOS needs a spec change.

### Guest confinement (S13-guest-confinement)

These do not block v1: every `SEC*` control holds without S13-guest-confinement's
layers 3 and 4.

- **X14-flow-attribution: Guest flow attribution.** A Network Extension transparent
  proxy in a macOS guest (S13-guest-confinement): can it be approved during the
  image build without MDM? Does it see the flows of Claude Code, git,
  Homebrew, SwiftPM, and `xcodebuild`? Does each label carry the user
  ID of the process, so the host can narrow per project
  (T11-shared-vm-grants)? How do labels reach `wb-netd`
  (a header on each flow, or a side channel over vsock)? What happens
  to flows when guest root kills or unloads it, with System Integrity
  Protection on? Which Developer ID entitlement does it need?
- **X15-endpoint-security: Endpoint Security entitlement.** Request the Endpoint
  Security entitlement from Apple. Until it is granted, prototype the
  client in a development guest with System Integrity Protection off:
  exec authorization by cdhash and process ancestry for S13-guest-confinement's
  layer 4.

### Linux guests through OpenShell

Answered before X10-linux-hypervisor, because a yes may make X10-linux-hypervisor unnecessary.

- **X16-openshell-linux: OpenShell for Linux guests.** Could OpenShell's VM driver
  (libkrun, guest without a network device, egress over vsock) run
  Linux guests for Wraith Box on macOS and Linux hosts instead of a
  VMM chosen in X10-linux-hypervisor? The check covers SEC01-separate-kernel to SEC15-no-guest-disk-mount, a policy shared with
  macOS guests (S09-policy-credentials-audit), and NFR01-startup. It has no git round trip and no
  saved-state restore, so those are Wraith Box's to add. Its other drivers share a kernel between
  sandboxes (SEC01-separate-kernel) and are out of the question.

### Found during initial planning (V1)

These came out of the first read-through of the specs for an
implementation plan (`docs/implementation-plan.md`). Each tests an
assumption that v1 work would otherwise build on. They block v1.

- **X17-image-build: Unattended image build.** Can a macOS guest installed from
  an Apple restore image get past Setup Assistant, with `wb-guestd`
  running as a root LaunchDaemon, without SSH, scripted clicks, or
  MDM? The candidate is writing files to the new guest's data
  volume from the host at build time, before any untrusted code has
  run. Measure the build time from the restore image.
  Answered no, in the result page X17-image-build: a host without root
  can't write files launchd accepts, so the build installs `wb-guestd`
  with one SSH session on its first boot.
- **X18-vsock-handoff: Host-guest socket and descriptor hand-off.** Can `wb-guestd`,
  written in Go, open `AF_VSOCK` sockets in a macOS guest? Do the
  file descriptors of a vsock connection and of the file-handle
  network attachment keep working after `wb-vmd` passes them to
  another process (`SCM_RIGHTS`), and across save and restore? S04-architecture rests on the answer ("descriptors, not bytes").
  Answered yes, with conditions, in the result page X18-vsock-handoff.
  Decided on I111: NFR01-startup is a goal outside the release gate.
- **X19-terminal-filter: Terminal stream filtering.** Which terminal escape sequences
  does Claude Code emit, and can `wb` drop the ones that act on the
  host (clipboard writes, file transfer, terminal multiplexer control
  sequences) without visible damage in the common macOS terminals?
  The relay passes guest bytes to the host terminal emulator.
  Answered: yes, with conditions (X19-terminal-filter).
- **X20-shared-homebrew: Homebrew with more than one project user.** Can each project
  user in one guest get its declared Brewfile without a Homebrew
  prefix that another project user can write to (SEC08-proj-isolation)? Compare a
  prefix owned by `wb-guestd` that installs every declared Brewfile
  with per-user prefixes. Measure bottle availability and install
  time for both. Answered: yes, with conditions. A prefix owned by the
  toolchain user works when the manifest is read as formula names and
  only `wb-guestd` installs, and a prefix in each home builds too much
  from source (X20-shared-homebrew).
- **X21-dep-gate-registries: Dependency gate on real registries.** Can `wb-proxyd` map a
  download to package, version and publish time for npm, PyPI, the
  Go module proxy, crates.io and Homebrew? Does removing too-young
  versions from metadata let resolvers pick an older version, where
  refusing the download fails the whole install? Measure failure
  rates with a 7-day minimum age on real projects, and the time OSV
  lookups add to an `npm ci` with a large lockfile. Answered: yes, with
  conditions. Filter the metadata and keep refusing the download, use
  the checksum database as Go's clock, and leave Homebrew ungated
  (X21-dep-gate-registries). I76 measured the Go clock end to end on
  2026-10-08, and it held.
- **X22-no-guest-credentials: Clients without guest credentials.** Which common clients
  (Homebrew against `ghcr.io`, git, `gh`, npm, pip, uv, SwiftPM, Go,
  cargo, Claude Code) break when `wb-proxyd` removes every
  guest-supplied `Authorization` header and cookie on inspected
  hosts? Registries such as `ghcr.io` hand out anonymous tokens that the
  client must send back. Find a rule for those that keeps SEC04-no-guest-secrets and SEC06-repo-writes.
  Answered: yes, with conditions. Only Homebrew breaks, and a host-side
  anonymous binding for `ghcr.io` fixes it, so no guest credential is
  ever forwarded (X22-no-guest-credentials).
- **X23-sandboxed-daemons: Self-sandboxed Go daemons on macOS.** Can `wb-netd`,
  `wb-proxyd` and `wb-hostd` confine themselves at start with a
  sandbox profile, as S04-architecture says, while the Go runtime, inherited
  descriptors, and Keychain and Secure Enclave access in `wb-proxyd`
  keep working? Answered: yes with conditions, in
  `docs/spikes/X23-sandboxed-daemons.md`. The `wb-proxyd` Keychain and
  Secure Enclave part is I61.
- **X24-openshell-artifacts: OpenShell artifacts.** Do the OpenShell parts that S07-egress-gateway,
  S09-policy-credentials-audit and S10-tech-stack build on exist in the assumed form, under a permissive
  license, at a version that can be pinned: the `network_policies`
  schema version 1 (still valid with Wraith Box's extra top-level
  keys), a standalone `openshell-prover` binary and its reading of
  `binaries: /**`, the proposal risk check for one rule, and
  `supervisor_middleware.proto` (RFC 0009) used inside a Go process?
  The same check covers the OCSF 1.8 classes and the agent-safehouse
  Seatbelt profiles.
  Answered yes, with conditions, in the result page
  X24-openshell-artifacts: the extension keys are stripped before
  OpenShell's tooling sees a policy, and the risk check isn't in the
  prover binary.
- **X25-vmd-sandbox: Self-sandboxed `wb-vmd`.** Can `wb-vmd` confine
  itself at start with a Seatbelt profile that allows the
  Virtualization framework, its VM bundles under `<data>/vms` and
  nothing else, and still create, start, save and restore a macOS VM?
  If not, what does it need instead: App Sandbox with the
  virtualization entitlement, or no confinement and a spec change
  (S04-architecture, SEC12-least-privilege). Found by
  X23-sandboxed-daemons. Needs a VM. Answered yes, with conditions, in
  the result page X25-vmd-sandbox: a Seatbelt profile with the VM
  bundles, the Virtualization service and the framework's sandbox
  extensions works for install, boot, save and restore. It keeps
  shared directories out of the guest, but not a NAT network.
- **X26-pre-receive-check: Push checks before the quarantine lands.**
  Can a `pre-receive` check that Wraith Box owns, never the repository,
  refuse a push whose objects inflate past a cap, and repeat the ref
  checks git only runs in `update()`, so a refused push leaves nothing
  in `landing.git` (S08-workspace-and-git, SEC13-bounded-resources)?
  Found in the review of the X07-git-round-trip result. Answered yes,
  with conditions, in the result page X26-pre-receive-check: the check
  works, and a Go pack scanner in front of `receive-pack` bounds the
  memory git uses while it unpacks.
- **X27-vsock-confinement: vsock confinement of project users.** Can a
  non-root process in a macOS guest open `AF_VSOCK`, and bind or
  listen on `wb-guestd`'s port while `wb-guestd` is running or being
  restarted? Can the Seatbelt profile of S13-guest-confinement deny
  `AF_VSOCK` to project users? If a project user can bind the port,
  it can pose as `wb-guestd` and claim another project's identity
  (S04-architecture, SEC08-proj-isolation). Found while deciding
  B29-vsock-handoff. Needs a VM. Answered yes, with conditions, in the
  result page X27-vsock-confinement: a project user took port 1024
  while launchd restarted the daemon, ports below 1024 need guest
  root, and a Seatbelt rule on the socket domain denies `AF_VSOCK`.
- **X28-git-alloc-limit: git's allocation cap against delta bombs.**
  Does `GIT_ALLOC_LIMIT` in `receive-pack`'s environment make both host
  gits refuse each delta bomb of X26-pre-receive-check before
  allocating its result? If so, git bounds per-object memory and the
  Go pack scanner of S08-workspace-and-git shrinks to the per-push
  caps (SEC13-bounded-resources). Found after deciding B74-pre-receive-check.
  Answered yes, with conditions, in the result page
  X28-git-alloc-limit: git refuses each oversized allocation itself,
  and the scanner stays for the per-push total and the object count,
  because deltas under the cap still cost git CPU time.
- **X29-dev-signing: Keychain access group for development builds.**
  Can a developer's free personal team, an Apple ID signed in to Xcode
  without a paid membership, sign the helpers in `Wraith Box.app`
  (`wb-proxyd`, `wb-hostd`, `wb-vmd`) with a `keychain-access-groups`
  entitlement and a provisioning profile, so that each helper reads
  and writes items in the data protection keychain behind one access
  group, and keeps reading them after a rebuild signed by the same
  team, with no dialog? Found while deciding B23-keychain-unsigned
  (I23). Tracked in I248.
  Answered yes, with conditions, in the result page X29-dev-signing:
  each helper that holds an access group is a bundle of its own, and
  the developer builds once in the Xcode app. Decided on I248: an
  ad-hoc signed build has no Keychain backend, and the ad-hoc keychain
  file left the specs (I252).
- **X30-installer-trust: Installer refusal of a changed restore image.**
  Does the Virtualization framework's macOS installer, run by
  `wb-vmd-install`, refuse a restore image that Apple didn't sign, or
  one with a changed or replaced component, and does the install
  contact Apple while `wb-vmd-install`'s profile denies the network?
  S17-04-restore-and-release checks a restore image only against the catalog's
  SHA-1, which guards against a damaged file, not against a
  compromised `wb-download`. The trust base of T00-index and
  S17-04-restore-and-release rests on the installer's own check
  (SEC12-least-privilege, SEC08-proj-isolation). Found while deciding
  B49-install-upgrade. Tracked in I262.
  Answered yes, with conditions, in the result page
  X30-installer-trust: Apple's signing server declines changed boot
  components, and the restore OS a changed system volume. Every install
  contacts that server from Apple's installation service, which the
  profile doesn't confine, and an older build Apple still signs isn't
  caught.
- **X31-admin-channel: A root shell from a second guest daemon.**
  Can `wb-guestroot`, a root LaunchDaemon apart from `wb-guestd` on a
  vsock port of its own below 1024, give the host a root shell on a PTY
  while `wb-guestd` is dead, stopped or restarting? Can a project user
  bind its port while launchd restarts it? Do the two daemons' installs
  at one boot (S06-12-guest-agent, "Update at start") collide? The admin path of
  S15-05-admin-path relies on it (SEC08-proj-isolation,
  SEC11-root-gains-nothing). Found while drafting B419-admin-path.
  Needs a VM. Answered yes, with conditions, in the result page
  X31-admin-channel: the shell answered with `wb-guestd` booted out,
  stopped or crash-looping, a standard user never bound the port, and
  the two updates need no lock. The shell has no Full Disk Access, and
  a standard user's vsock connect to the guest's own CID panicked the
  guest's kernel.
- **X32-project-metrics: Measuring V1 progress, effort and quality.**
  Can progress toward V1, human and AI effort, velocity and quality be
  measured again and again from git, GitHub and Claude Code
  transcripts, at a cost the project can pay each release or month? What do
  they say now? Asked by the maintainer. The report is
  R09-v1-progress-and-quality, and I544 makes it repeatable. Tracked
  in I543.
- **X33-restore-downgrade: Restore image downgrade.**
  Can a compromised `wb-download` install an older macOS build that
  Apple's signing server still signs for a VM, by reporting a newer
  version in its catalog entry? The floor and rollback checks of
  S17-04-restore-and-release compare values that `wb-download`
  reports, so they don't stop it. The spike finds which older builds
  still install, and whether `wb-vmd-install` can read the build
  version from the image itself and check it against the entry before
  it installs. Found in X30-installer-trust. Tracked in I618.
  Answered no in the result page X33-restore-downgrade: Apple's
  signing server signs VM builds back to 13.0, and the version
  `VZMacOSRestoreImage` reports comes from the image's unsigned build
  manifest, so a rewritten one installs.

### Agent harness (I816)

These ask about the agents that build and review Wraith Box, not about
the product. The maintainer asked for them after campaign I792, to get
the same quality for less money or time. Each result is a scorecard
with its evidence, a short summary, and a separate recommendation. No
pass or fail rule decides (I816).

- **X34-review-replay: Replaying a campaign's reviews.**
  Can a replay of the first-round reviews of a finished campaign, at
  fixed pull request heads and scored against the reference defects of
  R11-review-overlap, tell two reviewer setups apart? That holds only
  when two runs of the same setup differ by less than the differences
  the maintainer would act on. The spike builds the replay tool, the blind judge
  and the seeded trees, and measures that difference for today's
  setup. X35-security-review-model and X36-review-lanes score against
  it.
  Tracked in I823.
  Answered yes in the result page X34-review-replay: the replay works
  and was useful, within the noise of measuring a harness and a model
  together. Two runs of today's setup disagree on 18% of the reference
  defects, so setups run once each must differ by 7 or more of the 58
  to be more than chance, or by 5 or more in the mean of two runs.
  X35-security-review-model, X36-review-lanes and X37-sonnet-builder
  each reached a decision with it.
- **X35-security-review-model: The security reviewer on a cheaper
  model or at lower effort.**
  Does the security reviewer, with its prompt unchanged, find the same
  reference defects on Opus at high effort, or on Fable at medium, as
  it does on Fable at high? The security reviewer is 30% of a
  campaign's spend (R12-model-fit-by-role), and no security review has
  run on another model.
  Tracked in I824.
  Answered no in the result page X35-security-review-model: on the
  nine pull requests of X34-review-replay, Opus at high found 26 and
  Fable at medium 24 of 57 reference defects, where today's setup
  found 34 and 40. Both gaps are more than twice the noise of today's
  two runs. For Fable at medium the gap holds outside the entries the
  original security reviewer alone found. For Opus it rests mainly on
  those entries. On the 13 `must-fix` entries no difference is seen
  for Fable at medium, but 13 entries can't show a loss smaller than
  about 4. Decided 2026-11-29 (I824): A, not an improvement, and the
  security reviewer stays on Fable 5.2 at high.
- **X36-review-lanes: A review skill of our own, in lanes.**
  Does a first pass with a fixed recipe of our own, in place of the
  built-in `code-review` skill, or a set of review lanes with a
  synthesis step, find what today's two reviewers find, with fewer
  duplicates and in fewer minutes or for less money? The built-in
  skill's recipe changed between Claude Code versions, and the two
  reviewers reported 54 findings twice on 25 pull requests
  (R11-review-overlap).
  Tracked in I825.
  Answered no in the result page X36-review-lanes. By setup: yes with
  conditions, not met, for our own first pass on Opus, and no for the
  first pass on Sonnet and for both sets of lanes, on weaker evidence
  for the mixed lanes. As the code reviewer, the first
  pass on Opus found 22 of 57 reference defects where the built-in
  skill found 25 and 21: no difference seen, but one run can't rule
  out a loss of a third. The lanes report no defect twice and cost 48%
  to 63% of today's two reviewers, but the Opus lanes found 5 of 45
  fewer in the mean of two runs on seven pull requests, past the noise
  there. Decided 2026-11-29 (I825): not an improvement. Today's two
  reviewers and the built-in skill stay, and no setup of the spike is
  adopted.
- **X37-sonnet-builder: A builder on Sonnet.**
  Does a builder on Sonnet at medium effort hand back a pull request
  for a closed issue that the unchanged reviewers accept in as many
  rounds as the original from Opus, for less money? Builders are 36%
  of a campaign's spend, and R12-model-fit-by-role names the issues to
  rebuild.
  Tracked in I826.
  Answered no in the result page X37-sonnet-builder. By kind of
  issue, one rebuild each: no for the spec issue, no by a small margin
  for the feature, and yes with conditions for the `wb-netd` fix and
  the test fix. All four Sonnet rebuilds passed the gate for 18% of the
  originals' cost, and the blind judge preferred the original on all
  four. The spec rebuild left out a page and put host work in the wrong
  process. The
  `wb-netd` rebuild left a second site of its bug, which both
  reviewers caught as a `fold`, and the feature's left a test document
  out of date. Only round 1 ran, so the number of rounds is inferred,
  not measured. Decided 2026-11-29 (I826): not an improvement, and
  builders stay on Opus 5.5. The decision schedules no further
  rebuilds.
