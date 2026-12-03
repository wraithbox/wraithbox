# S04-13 - Starting `wb-proxyd`

**Purpose:** What `wb-proxyd` inherits from `wb-hostd` and checks
before it serves. The page also gives its descriptor limit and its
profile.

## Design

### Start interface

One `wb-proxyd` serves both VM slots (S04-07-supervision, "One
`wb-proxyd` for both VMs"). `wb-hostd` starts it with no arguments and
an empty environment (I891). `wb-proxyd` inherits these descriptors, and
no other:

| Descriptor | Use |
|---|---|
| 2 | the pipe of its log lines to `wb-hostd` (S04-03-self-sandboxing, "Daemon logs") |
| 3 | its control channel (S04-architecture, "Control channels") |
| 4 | its event channel (S07-20-handoff-sockets, "Audit") |
| 5 | its accounting channel, for its `ProxydWildcardName` records (S04-08-records-and-bounds) |

Descriptors 0 and 1 are `/dev/null`. Each of 3 to 5 is one end of an
`AF_UNIX` datagram socketpair. The hand-off sockets aren't among them.
Each comes in a control message of its own, which names the socket's VM
slot, generation and number (S07-20-handoff-sockets, "Identity").

`wb-proxyd` runs its start in this order:

1. Before anything in it opens a descriptor, it records which of
   descriptors 2 to 5 are open and whether 0 and 1 are `/dev/null`. Taking a channel duplicates its descriptor
   into the lowest free number, so without the record a missing
   descriptor would be filled by another channel's duplicate.
2. It refuses an argument with `proxyd-arguments`.
3. It loads the local time zone, so that its log doesn't read a file
   once confined.
4. It resolves its own path. The helper bundle in that path is
   `BUNDLE` ("Profile"). A path other than
   `<dir>/wb-proxyd.app/Contents/MacOS/wb-proxyd` exits with
   `proxyd-bundle-unknown`.
5. It confines itself and runs the deny probe
   (S04-03-self-sandboxing, "Confined first thing in `main`"). A
   failure without a refusal of its own, as on a platform where the
   confinement isn't built, exits with `proxyd-confine-failed`.
6. It checks the descriptors, and exits with
   `proxyd-descriptor-invalid` at the first that is wrong. Any open
   descriptor above 5 is wrong. So is one of 0 and 1 that wasn't
   `/dev/null` at step 1, and one of 2 to 5 that wasn't open then. Descriptor 2 has to be a pipe open for writing, and each of
   3 to 5 a connected `AF_UNIX` datagram socket.
7. It raises its descriptor limit to the bound ("Descriptor limit"),
   or exits with `proxyd-descriptor-limit`.
8. It serves the control channel.

It exits 0 with `proxyd-stopped` only when `wb-hostd` closes the
control channel. Any other end of the control channel is logged with
`proxyd-failed`, and it exits 1. Either way it first closes every
hand-off socket and stream, and then closes the event channel with a
deadline of 3 s. The deadline outlasts the time one write may take
before the channel counts as blocked (S04-08-records-and-bounds, "Event
records"). The records it still holds reach `wb-hostd` within it.

Until the stream pipeline is built (I889), every stream that passes the
hand-off checks of S07-05-stream-hand-off is reset with
`proxyd-pipeline-missing`, and `wb-proxyd` doesn't connect upstream.

### Descriptor limit

The bound is the one S07-20-handoff-sockets, "Who a failure is charged
to", describes, with the receiver's default caps (`handoff.DefaultCaps`):

| Part | Descriptors |
|---|---|
| per VM slot: its hand-off socket | 1 |
| per VM slot: three per open stream, 1024 streams | 3072 |
| per VM slot: one per undecided message, 64 messages | 64 |
| per VM slot: the message being decided, its socket and the duplicate taken while the decider takes it | 2 |
| per VM slot: one message being received | the most one message holds |
| the start interface, descriptors 0 to 5 | 6 |
| one control message | the most one message holds |
| the margin for its own descriptors | 64 |

On macOS the kernel puts at most 254 descriptors of one message in the
receiving process, even when it refuses the message
(S07-05-stream-hand-off, "Message form"). With two slots the bound
is 7110. The margin
covers the payload pipes of control messages not yet run, the
resolver's sockets and the Go runtime's own. `wb-hostd` sends the
control messages, so the margin isn't a cap a `wb-netd` can be charged
with. `wb-proxyd` logs `proxyd-descriptor-limit` with the decision
`allow`, the bound, and the limit it set. A hard limit below the bound
refuses the start.

### Profile

The profile is compiled in, in `internal/proxyd/sandbox`, which
`cmd/wb-proxyd` and the host test of the CA key (C02-streams-and-tls,
"CA key") both use. Its rules are the list of S04-03-self-sandboxing,
"`wb-proxyd` and the secret store on macOS", and no more:

- outbound TCP to any port;
- UDP to port 53, `mDNSResponder`'s socket, the metadata of `/etc` and
  `/var` and the resolver's files;
- `com.apple.trustd.agent` and the metadata of `BUNDLE`;
- `com.apple.securityd.xpc` and `com.apple.ctkd.token-client`.

Measured on macOS 27, the sandbox denied a confined run of the program
shell only what its tests probe: the deny probe, a read outside the
profile, and a listen. The run connected to a local test server. It
doesn't open a stream upstream, and it doesn't measure the resolver or
the system's interface list. I889 measures them with the pipeline. A rule added to the profile is a change to
S04-03-self-sandboxing first.

### No restart yet

Until V1-M6 (I480) `wb-hostd` restarts no daemon, and it starts
`wb-proxyd` itself, without `wb-launcher` (I891).

**Status:** Draft
