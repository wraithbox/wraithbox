# S04 - Architecture

**Purpose:** Name the processes, the boundaries between them, and which
requirement each boundary serves.

**Requirements:** SEC01-separate-kernel, SEC02-no-host-fs-share,
SEC05-default-deny, SEC15-no-guest-disk-mount

**Tests:** C11-host-daemons, C01-network-and-dns

Briefs: B29-vsock-handoff, B34-sandboxed-daemons,
B48-process-supervision, B64-vmd-sandbox

![The processes on the host and in the guest. Two channels cross the VM boundary: the host-guest socket, which wb-hostd terminates, and Ethernet frames, which wb-netd terminates.](S04-00-architecture.svg)

## Overview

Exactly two channels cross the VM boundary: the **host-guest socket**
(vsock on macOS and Linux, Hyper-V sockets on Windows; terminated by
`wb-hostd`) and **Ethernet frames** (terminated by `wb-netd`). There is
no shared directory, no NAT to the host network, and no other device
that carries data (SEC01-separate-kernel, SEC02-no-host-fs-share, SEC05-default-deny).

### Pages

| Page | What it covers |
|---|---|
| S04-01-design-principles | The rules every process follows: one CLI, a Go core, an untrusted guest, policy checked twice, one work VM |
| S04-02-vm-provider | How `wb-vmd` hands over guest connections and the NIC, the fixed device set, and stream identity in `wb-proxyd` |
| S04-03-self-sandboxing | How each host daemon confines itself, and `wb-launcher` |
| S04-04-vm-processes | One `wb-vmd` per VM, `wb-vmd-layer`, `wb-vmd-recipe` and `wb-diskfmt` |
| S04-05-helper-programs | `wb-guestadmin`, `wb-release-check`, `wb-download` and `wb-build-ssh` |
| S04-06-git-confinement | The `wb-git` shim, the `wb-hostd` profile, and what `wb` takes from `wb-hostd` |
| S04-07-supervision | Who starts whom, when `wb-hostd` stops, upgrades and daemon restarts |
| S04-08-records-and-bounds | Accounting and event records, version skew, host work the guest can cause, logs |
| S04-09-netd-start | How `wb-hostd` starts and stops each VM's `wb-netd`, its descriptors, profile and first frames |
| S04-10-vmd-install | `wb-vmd-install`: the install rules, the restore image, the build bundle, the build password pipe and the `Install` call |
| S04-11-vmd-start | How `wb-vmd` is started: its descriptors, its gRPC socket, the lifeline and the peer checks |
| S04-12-descriptor-passing | How one host process passes a socket to another: who holds it when, acknowledgments, and the macOS socket collector |

## Processes

| Process | Lang | Runs as | Holds | Faces the guest via | Purpose |
|---|---|---|---|---|---|
| `wb` | Go | user, per invocation | nothing, and no store access; for `wb cred set` the value it reads, until it has written it to `wb-credset` (S15-least-privilege) | none | The only CLI: dispatcher for every command, TTY relay for agent sessions (S05-cli) |
| `wb-credset` | Go | user, one run per `wb cred set`, `rm` or `list`, started by `wb`, then exits | the `binding/*` secret store items it writes, deletes or lists, and nothing else | none | Open the store, confine itself (S04-03-self-sandboxing, "`wb-proxyd` and the secret store on macOS"), then do one store operation: write the value from its standard input, delete an item, or list item names (S15-least-privilege) |
| `wb-hostd` | Go | per-user service | policy, landing repos, state | host-guest socket | Sessions, git gateway, approvals, audit writer, admission control (S06-vm-lifecycle, S08-workspace-and-git, S09-policy-credentials-audit) |
| `wb-launcher` | Go, standard library only | user, started by `wb-hostd` before it confines itself (macOS only) | nothing | none | Start the programs in its fixed table when `wb-hostd` asks, so that each can confine itself (S04-03-self-sandboxing, "Each host daemon is self-sandboxed") |
| `wb-git` | Go | user, per git gateway transfer, started through `wb-launcher` (on macOS) (B34-sandboxed-daemons) | nothing | pack data from the guest, through `wb-hostd` | Confine itself to one repository (for a push, also reading the `export.git` it borrows from), then run `git receive-pack`, `git upload-pack`, or one landing maintenance operation from a fixed set (S04-06-git-confinement, S08-workspace-and-git) |
| `wb-prover` | Go | user, per boundary check (at `wb trust` and for an approval request whose result isn't cached), started through `wb-launcher` (on macOS); instance cap one per VM plus one for `wb trust` | nothing | repository policy, and a host name the guest asked for in an approval request, both through `wb-hostd` | Set its memory cap, confine itself to its inherited descriptors (the two documents and the result pipe), check the prover binary's hash, then run `openshell-prover check` with fixed arguments (S09-policy-credentials-audit) |
| `wb-vmd` | platform-native | user, one per VM, spawned for `wb-hostd` (through `wb-launcher` on macOS, as `wb-vmd-work`, `wb-vmd-isolated`, `wb-vmd-install` for an image build, `wb-vmd-layer` for its Claude Code layer, or `wb-vmd-recipe` for a named image's recipe) | its VM's handles; during an image build, the provisioning password on a pipe until the start call returns (S15-least-privilege) | none (devices only) | Create, start, stop, save, and restore its VM; hand guest socket connections and the NIC endpoint to other processes (S12-platforms) |
| `wb-netd` | Go | user, one per VM, spawned for `wb-hostd` (through `wb-launcher` on macOS) | nothing | Ethernet frames | Network stack, DHCP, DNS, stream hand-off; for the build VM only, one connection to the guest's port 22, whose socket it sends to `wb-hostd` (S07-egress-gateway, S07-18-build-network) |
| `wb-proxyd` | Go | user, spawned for `wb-hostd` (through `wb-launcher` on macOS) | the binding secrets of the VM's sessions, fetched just in time, the CA key items, and the use of the CA signing key (S15-least-privilege) | streams from `wb-netd` | HTTP policy, credential replacement, dependency gate, upstream connections (S07-egress-gateway, S09-policy-credentials-audit) |
| `wb-guestadmin` | Go | user, one run per image build, `wbadmin` rotation or cleanup, started through `wb-launcher` (on macOS), then exits | the `wbadmin/*` secret store items it writes and fetches, and nothing else | one write-only host-guest connection to `wb-guestd`; pipes to the build's `wb-vmd` and `wb-build-ssh` | The admin side of the image build, `wbadmin` rotation at each VM's first contact, and removing the items of images and system disks that are gone (S15-least-privilege) |
| `wb-build-ssh` | Go | user, one run per image build, started through `wb-launcher` (on macOS), then exits | the build password on its standard input, for one session | one SSH session to the build guest's port 22, over a socket that `wb-netd` connects on the build VM's own network | Confine itself, then run the build's one install session as `wbadmin` with Go's SSH library, and write `sudo -S`'s password into the session's standard input (S04-05-helper-programs, S15-least-privilege) |
| `wb-diskfmt` | Go | user, one run per new data disk, started through `wb-launcher` (on macOS) as `wb-diskfmt-work` or `wb-diskfmt-isolated`, or per Xcode disk as `wb-diskfmt-xcode`, then exits | nothing | none: it runs before any guest has run with the disk (SEC15-no-guest-disk-mount) | Confine itself to its slot's bundle, then create, attach, format and detach that VM's new data disk (S06-13-data-disk-format), or the build bundle's Xcode disk (S06-15-xcode-disk) |
| `wb-release-check` | Go | user, one run per image build, started through `wb-launcher` (on macOS); instance cap one per build, then exits | nothing | none: it reads bytes from `downloads.claude.ai` that `wb-download` fetched, on inherited descriptors | Confine itself to its inherited descriptors, check a Claude Code release's manifest signature, version, platform entry, size and SHA-256, and write the result to its result channel, a socket (S14-01-install, S04-05-helper-programs) |
| `wb-download` | Go | user, one run per download for an image build, started through `wb-launcher` (on macOS); instance cap one per entry, then exits | nothing | none | Confine itself, then fetch over HTTPS, from the hosts compiled into its entry only, a macOS restore image, a Claude Code release or Apple's Command Line Tools into files `wb-hostd` opened for it (S17-03-downloads) |
| `wb-guestd` | Go | root / SYSTEM inside the guest | nothing | n/a (runs in the guest) | Users, PTY exec, git transport (S06-vm-lifecycle) |
| `wb-guestroot` | Go | root inside the guest, a daemon apart from `wb-guestd` | nothing | n/a (runs in the guest); its own port below 1024, which `wb-hostd` opens only for `wb vm admin` | A root shell on a PTY for the person at the host's terminal (S15-05-admin-path) |

Native user-interface helpers (notifications with actions, later a tray
or menu-bar item) are separate small processes per platform. They render
approval requests and return the user's answer to `wb-hostd`, and decide
nothing themselves (S12-platforms).

## Host state

Locations follow each OS's conventions (paths in S12-platforms); the logical
layout is the same everywhere:

```
<config>/                             user-editable configuration (S09-policy-credentials-audit)
  config.toml                         global settings and defaults
  policy.yaml                         global network policy (S09-policy-credentials-audit)
  projects/<project-id>.toml          per-project settings but placement and config_trust, toolchain manifest reference
  projects/<project-id>.policy.yaml   per-project network policy
  images/<name>.toml                  the recipe of a named image (S06-vm-lifecycle)
<data>/
  images/                             base images (copy-on-write clones)
  images/macos-restore.ipsw           the restore image a macOS image build installs from, fetched by wb-download (S17-install-and-upgrade)
  images/macos-restore.ipsw.partial   the restore image while it downloads
  downloads/                          a Claude Code release, or the Command Line Tools, during an image build (S14-claude-in-guest, S17-install-and-upgrade)
  images/macos-build.noindex/         the build VM's bundle, new for each image build, never listed as an image (S06-vm-lifecycle)
  vms/<guest-os>-{work,isolated}.noindex/  VM bundles: disks, machine identity, saved state
  projects/<project-id>/export.git    bare repo the guest fetches from: selected refs only, written only by wb (S08-workspace-and-git)
  projects/<project-id>/landing.git   bare repo receiving session branches (S08-workspace-and-git)
  state.db                            SQLite: the last VM generation of each slot (S04-02-vm-provider), projects with their key, identity, placement and config_trust (S05-04-naming), the project users of each data disk, their ID counter and the pending user removals (S06-03-image-updates), sessions, approvals, caches, the Go clock's point and tree heads (S07-egress-gateway), each VM's placeholder set until the VM is deleted (S09-policy-credentials-audit), each VM's CA records, the removal list of CA keys, on Linux whether the CA key is in a TPM (S09-policy-credentials-audit, S15-least-privilege), and the catalog entry of the restore image (S17-install-and-upgrade). Migrated by wb-hostd only, with its backups next to it as state.db.v<N>.bak (S17-install-and-upgrade). Mode 600
  run/                                user-only directory for local IPC endpoints
<logs>/                               audit JSONL, and one log per host process, <process>.log and its rotated files, all written by wb-hostd (S04-08-records-and-bounds)
```

## Inter-process contracts

Every message between processes is protobuf. A request with a reply
goes over gRPC. On the host it runs over a local IPC endpoint only the
user can open: Unix sockets in a `0700` directory on macOS and Linux,
named pipes with an ACL for the user's SID on Windows. The peer's
identity is checked on every connection. To the guest it runs over the
host-guest socket.

On macOS the endpoints are in `internal/platform/localipc`:

- The run directory is made with mode `0700` when missing. One that
  isn't a directory of the user without group or other permission
  bits, or is a symbolic link, is refused with `ipc-run-dir-unsafe`
  and left as it is.
- An endpoint is `<data>/run/<name>.sock`. A listener holds an
  exclusive lock on `<name>.lock` for its life, and a second one is
  refused with `ipc-endpoint-in-use`. The lock holder removes a
  leftover socket of the user that refuses a connect, before its bind.
  Its close removes the socket before it releases the lock, so no
  listener removes another's socket. A socket that answers is
  refused with `ipc-endpoint-in-use`, and any other file at the path
  with `ipc-endpoint-unsafe`.
- Both ends check the other's user ID, the listener on every accepted
  connection and the dialer after its connect. A peer of another user
  ID is closed with `ipc-peer-uid` before a byte is read, and the
  listener goes on to the next connection.
- The gRPC handshake refuses a connection that didn't come through
  these checks with `ipc-peer-unchecked`.

gRPC can't pass a descriptor. So a hand-off of descriptors is one
record per message on a socketpair inherited at spawn
(S04-02-vm-provider, "Hand-off on macOS").

The `.proto` files in `proto/` are the one contract for every language
(S10-tech-stack):

| File | Package | Holds |
|---|---|---|
| `proto/wraithbox/vmd/v1/vmd.proto` | `wraithbox.vmd.v1` | `VMService`, served by `wb-vmd` and called by `wb-hostd`, and `HandoffMessage` and `HandoffAck`, the records of the hand-off channel |
| `proto/wraithbox/guest/v1/guest.proto` | `wraithbox.guest.v1` | `GuestService`, served by `wb-guestd` and called by `wb-hostd`. Its `Shell` runs the terminal stream to the guest, and its `SetTime` sets the guest clock |
| `proto/wraithbox/hostd/v1/hostd.proto` | `wraithbox.hostd.v1` | `HostService`, served by `wb-hostd` on its local IPC endpoint and called by `wb` |
| `proto/wraithbox/hostd/v1/shell.proto` | `wraithbox.hostd.v1` | `ShellService`, served by `wb-hostd` on the same endpoint and called by `wb shell`, for the terminal stream |
| `proto/wraithbox/hostd/v1/project.proto` | `wraithbox.hostd.v1` | `ProjectService`, served by `wb-hostd` on the same endpoint and called by `wb`, for project records (S05-04-naming) |
| `proto/wraithbox/terminal/v1/terminal.proto` | `wraithbox.terminal.v1` | The frames of the terminal stream (S16-terminal-stream, S05-02-exit-status-and-signals), the same on both hops. `wb-hostd` builds each frame it passes on new from a checked one |
| `proto/wraithbox/diskfmt/v1/diskfmt.proto` | `wraithbox.diskfmt.v1` | The messages between `wb-hostd` and `wb-diskfmt`, one per datagram on `wb-diskfmt`'s socketpair (S04-04-vm-processes, "`wb-diskfmt`") |
| `proto/wraithbox/egress/v1/handoff.proto` | `wraithbox.egress.v1` | The messages of a VM's hand-off socket between `wb-netd` and `wb-proxyd` (S07-05-stream-hand-off, S07-06-name-mapping) |
| `proto/wraithbox/egress/v1/control.proto` | `wraithbox.egress.v1` | The messages of the control channels between `wb-hostd` and `wb-netd` and `wb-proxyd` ("Control channels") |
| `proto/wraithbox/egress/v1/accounting.proto` | `wraithbox.egress.v1` | The accounting records that `wb-netd` and `wb-proxyd` write to `wb-hostd` (S04-08-records-and-bounds, "Accounting and event channels") |

A refusal over gRPC names its rule in a `google.rpc.ErrorInfo` detail,
as the `reason`, so the caller needn't parse the message text. The
comments on each message from the guest, on `HandoffMessage`, and in
`wraithbox.egress.v1` state the bounds the receiver checks.

### Control channels

`wb-netd` and `wb-proxyd` each inherit a control channel from
`wb-hostd` at spawn: a socketpair of `fdchan.Socketpair(4096)`, as for
the other descriptor channels. Each end sends the version record
first. The first message from `wb-hostd` is the daemon's start
message, `ProxydStart` or `NetdStart`, and it comes once. A daemon
refuses another message before it, and a second one, and ends the
channel. `wb-hostd` treats a message from a daemon that it refuses as a
crash of that daemon (S04-07-supervision).

`wb-hostd` logs a refused message with `control-message-refused`, and a
channel that fails with `control-channel-failed`. From `wb-proxyd`, it
also refuses an acknowledgment it didn't ask for and a CA reply,
because it doesn't send a CA request yet (I583). An acknowledgment that
comes after its call gave up is logged and ignored.

A record is at most 4 KiB and carries at most one descriptor. A
payload that doesn't fit (an effective policy, a kept name mapping,
the wildcard sets) goes as the read end of a pipe. It holds a 4-byte
length and one protobuf message, and the reader refuses one over
64 MiB or not whole within 10 seconds. `wb-hostd` sends the read end
first, then writes the payload in a goroutine of its own under the same
10-second bound. A write that fails or times out is a crash of that
daemon. `control.proto` lists the
messages of each direction, and `internal/egressmsg` checks them.

### Input from `wb`

`wb` runs as the user, but what it sends `wb-hostd` about a project
comes from a repository, which anyone can have written. So
`wb-hostd` checks each field of a `ProjectService` request before it
reads `state.db` (SEC13-bounded-resources). A field over its cap is
refused with `project-request-over-cap`, and a field outside its form
with `project-request-form`. The refusal and its log name the field.

| Input from `wb` | Limits |
|---|---|
| A gRPC message | 4 MiB each way |
| The project key | the `native` realm only, a clean absolute path of at most 4,096 bytes of UTF-8 without a control character |
| The URLs of an identity | 1,024, each 1 to 8,192 bytes of printable ASCII without a space, 1 MiB together |
| The root commits of an identity | 1,024, each a 40- or 64-character lowercase object ID |
| A project id and name | 32 lowercase hexadecimal characters, and a name of S05-04-naming of at most 64 bytes |
| Matching projects in a reply | 64, with the full count, and 8 ids in the refusal of an ambiguous name |

### The version record

On a host stream connection, gRPC included, each side sends its version
record first, then reads the peer's (S04-08-records-and-bounds,
"Between host processes"). On a datagram channel the first record is
the version record. The Go side is `internal/hostversion`. Go and Swift
write the same bytes:

- the four bytes `WBV1`;
- one length byte;
- that many bytes of the build version, 1 to 64 bytes, each from 0x20
  to 0x7E. A length of 0 is an unstamped build, which has no version.

The reader takes at most 69 bytes, under a deadline of a few seconds
(the value is in code). Until the peer's record has passed, it hands
nothing the peer sent to gRPC, and sends the peer nothing but its own
record. Each refusal closes the connection and logs both versions, with
its rule:

| Rule | When |
|---|---|
| `peer-version-timeout` | no whole record before the deadline: the peer sent none, the connection ended first, or the peer didn't take this side's record |
| `peer-version-malformed` | another magic, a length over 64, a version byte outside 0x20 to 0x7E, or, on a datagram channel, a first record that isn't exactly one version record |
| `peer-version-unstamped` | the peer's version is empty, or its own is empty or outside the form |
| `guest-version-form` | the peer's version is not in the version form of S04-08-records-and-bounds, "The guest's version is a label" (the rule Go's version check names) |
| `peer-version-mismatch` | the versions differ as bytes |

**Status:** Draft
