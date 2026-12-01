# S04-02 - VM Provider and Streams

**Purpose:** How `wb-vmd` hands guest connections and the NIC endpoint to other
processes, the fixed device set of a VM, and where `wb-proxyd` takes
a stream's identity from.

## Design

### The VM provider passes descriptors, not bytes

`wb-vmd` opens host-guest socket connections and creates the NIC
endpoint. Then it hands the descriptors (handles on Windows) to
`wb-hostd`. `wb-hostd` passes the NIC endpoint on to that VM's
`wb-netd` (S07-egress-gateway).

Guest bytes stay out of `wb-vmd`'s code path. It does not relay or
parse guest traffic, so the native code has the smallest possible
exposure to guest input.

The device set of a VM is fixed in `wb-vmd`'s code. No device type is
ever taken from the contract ("The device set is fixed and checked",
below).

### Hand-off on macOS

On macOS (X18-vsock-handoff):

- A vsock connection's descriptor is a Unix stream socket to
  Virtualization's own service process, which moves the bytes to the
  device. The receiver can't read the vsock ports from it, so `wb-vmd`
  sends them along.
- The hand-off channel is a socketpair that `wb-hostd` passes to
  `wb-vmd` at spawn, with no path. Its type is `SOCK_DGRAM`, because macOS
  has no `SOCK_SEQPACKET` for Unix domain sockets
  (S07-05-stream-hand-off, "Transport"). There is one for each VM's
  `wb-vmd` (S04-03-self-sandboxing, "Each host daemon is self-sandboxed").
- Each message carries exactly one descriptor, and these fields: kind
  (a guest connection, or the packet transport of S06-06-devices-and-warm-start,
  "Network device per slot"), request id, VM generation, direction,
  source port and destination port. The message is `HandoffMessage` in
  `proto/wraithbox/vmd/v1/vmd.proto` (S04-08-records-and-bounds).
- The receiver refuses a message it didn't ask for, or with a wrong
  descriptor count or socket type. It closes any descriptor in it, and
  logs the refusal. `HandoffMessage`'s comments list every rule.

`wb-hostd`'s receiver is `internal/platform/vmhandoff`. It reads
through the channel of `internal/platform/fdchan`, which refuses a
record over 256 bytes or truncated (`fdchan-record-size`,
`fdchan-control-truncated`) and two or more descriptors
(`fdchan-fd-count`). It treats each record as untrusted input, because
`wb-vmd` runs framework code on the guest's behalf, and refuses each
case the comment on `HandoffMessage` lists with the rule it names there.
A refused record ends the open request it names. A request of a newer
generation ends every open request of the older one.

Records go both ways on the channel. The receiver answers each record
that decodes, accepted or refused, with a `HandoffAck` once `recvmsg`
has returned. `wb-vmd` keeps its copy of each descriptor it sent until
that acknowledgment, or for the connect timeout of 5 s at most, as
S04-12-descriptor-passing asks. It checks each acknowledgment as input,
refuses one of the wrong form (`handoff-ack-malformed`) or for a
descriptor it doesn't keep (`handoff-ack-unexpected`), and reads on. It
logs a deadline that passes (`handoff-ack-timeout`) and a failed receive
it skips (`handoff-ack-receive-failed`). Its reader ends, logged
`handoff-ack-channel-ended`, only as S04-12-descriptor-passing says.
`wb-hostd` logs an acknowledgment it can't send
(`handoff-ack-send-failed`). `HandoffAck`'s comments list these rules.

### The host opens every connection

The host opens every host-guest connection (B29-vsock-handoff).

- `wb-vmd` doesn't register a host vsock listener, so nothing in the
  guest can dial the host. The static check of "What only the code
  keeps out" refuses the listener class in the sources.
- `wb-hostd` asks `wb-vmd` to connect to `wb-guestd`: at boot, after
  each restore, and after `wb-guestd` restarts.
- `wb-hostd` routes a connection only on its destination port. That is
  the guest port it asked `wb-vmd` to connect to.
- `wb-hostd` asks only for the ports in a fixed table in its code, all
  below 1024. In V1-M2-walking-skeleton the table holds `wb-guestd`'s
  port. Any other port is refused with `guest-port-unrouted` before
  `wb-vmd` is asked.
- S15-05-admin-path adds `wb-guestroot`'s port to the table.
  `wb-hostd` asks for it only for `wb vm admin`, and refuses any other
  ask for it with `admin-port-unrequested`.
- Each connection is for one VM generation. A connection that opens
  after its generation's run ended is closed at once.

A connection the guest opened would say nothing trustworthy about who
opened it. Every process in the guest that can open `AF_VSOCK` can
dial, and it picks its own source port.

### Requests from the guest

Requests that start in the guest, from `git-remote-wb` and guest
events, go to `wb-guestd` over a local Unix socket. There the peer
user ID names the project user (S13-guest-confinement).

`wb-guestd` sends them to `wb-hostd` on a connection the host opened.
That is either multiplexed on an existing connection, or a further
connection the host opens at `wb-guestd`'s request. Each request names
the project it came from. The stream framing on that connection is a
parser of guest bytes with a fuzz target (C11-host-daemons).

Attribution fails closed (SEC08-proj-isolation, SEC10-audit):

- `wb-guestd` refuses a peer user ID that isn't an active, unlocked
  project user of this VM. Root, system accounts, user IDs created at
  runtime, and a locked project user are all refused.
- `wb-hostd` refuses a request for a project that isn't in the VM's
  effective policy.
- Both log each refusal with the rule.

Root in the guest can still pose as any project user.
T11-shared-vm-grants and the isolated slot cover that.

### Guest ports below 1024

A project user can't pose as `wb-guestd` (X27-vsock-confinement). On
guests that use vsock (macOS and Linux, S06-vm-lifecycle):

- `wb-guestd` listens on a port below 1024, and every guest port
  `wb-hostd` connects to is below 1024.
- The guest kernel lets only root bind those ports. So no project
  process can take one while `wb-guestd` restarts, inside the Seatbelt
  profile or outside it.
- The session profile also denies `AF_VSOCK` sockets
  (S13-guest-confinement).

From 1024 up, any guest user can bind a free port. In
X27-vsock-confinement one answered the host as `wb-guestd` for 21.7 s
while launchd restarted the daemon.

`wb-guestd` logs and skips a failed `accept`, and never stops listening
because of one. On macOS 27.0.1 a guest process that connects to the
guest's own CID makes `accept` fail with `ECONNABORTED`
(X27-vsock-confinement). On 27.2 a guest-side operation stopped the
guest's kernel, cause open in I615 (T22-guest-kernel-panic).

A guest process can repeat that connect in a loop: `connect` has no port check, and each one takes a slot in the
listen queue until the `accept` fails. So the listener bounds what a
flood costs it (SEC13-bounded-resources):

- It closes a connection from any CID but the host's, because only the
  host may talk to `wb-guestd`.
- It logs failed accepts and refused peers at most once per 10 seconds
  for each kind. Each record carries the count it held back since the
  last one.
- After an error other than an aborted connection, such as running out
  of descriptors, it pauses before the next `accept`, longer each time,
  up to a second.

A restart can find the port still held by the old process. Then
`wb-guestd` retries `bind` with a backoff from 100 ms that doubles up
to 2 s, and logs each try with its errno. It doesn't exit: launchd
would start it again only after its throttle of 10 s, and the project
processes stay stopped while the link is down (S13-01-process-hardening,
"When the link drops"). Any other bind error, `EACCES` included, makes
it exit non-zero with the errno logged, because such an error means the
install is broken.

### Caps and closing

- `wb-vmd` caps the connects it has started and whose connection it
  hasn't closed, at a value in its code (8), so a passed connection
  counts until `wb-vmd` closes its copy. Beyond the cap, `ConnectGuest`
  is refused with `connect-cap`. A connect that timed out keeps its
  place until the framework completes it, and its connection is closed.
- `wb-hostd` caps live connections per VM (`guest-conn-cap-vm`) and per
  project (`guest-conn-cap-project`), and the connections it opens to
  one VM in a minute (`guest-reconnect-rate`,
  S06-11-reconnect-and-recovery, "Reconnect"), at values in its code.
  Over a cap a connection is refused, never queued.
- Both log each refusal (SEC13-bounded-resources), `wb-hostd` at most
  once per rule per VM in a window, with the count it held back.
- Every connection of a VM closes when its run ends, so before its
  generation changes. A copy `wb-vmd` keeps closes up to 5 s later.
- `wb-vmd` answers `ConnectGuest` after it passed the descriptor, and
  keeps its copy until `wb-hostd` holds it ("Hand-off on macOS"). The
  descriptor then works while `wb-vmd` is stopped too.

`ConnectGuest` also refuses, each with its rule: a guest port of 1024
or more (`guest-port-not-reserved`), request ID 0 (`vm-request-id`), a
generation that is 0 or not the current one (`vm-generation`), and a VM
that isn't running (`vm-not-running`). A connect that fails or takes
longer than a timeout in code is refused with `vm-connect-failed` or
`vm-connect-timeout`, and a record that can't be sent with
`handoff-send-failed`. After each of these refusals, `wb-vmd` hasn't
sent a record, and has closed any connection it opened.

On the host, `internal/vmdlink` refuses a guest port of 0 or of 1024
or more itself (`guest-port-invalid`) before it asks `wb-vmd`. It gives
the `ConnectGuest` call a deadline of its own, longer than `wb-vmd`'s
connect timeout, so a `wb-vmd` that doesn't answer can't hold the caller.
Once the call returns, it waits a short time for the record
(`handoff-missing`).

### Restore

A restore ends every connection. The saved VM's descriptors read EOF
when it stops. The guest sees EOF on its old connections when the
restored VM resumes.

A frame written to the old network descriptor raises no error and draws
no answer. So before `resume`, `wb-hostd`:

1. starts a new `wb-netd` on the new descriptor (S04-09-netd-start, I590);
2. resets that VM's TCP flows and their `wb-proxyd` streams.

It doesn't reset the guest's DHCP lease or the synthetic DNS name
mapping that goes with it. Cached answers in the resumed guest then
still work.

Each restore starts a new VM generation. Hand-off messages and audit
entries carry it, and a message from an older generation is refused.
`wb-hostd` connects to `wb-guestd` again after every restore.

### The device set is fixed and checked

A VM's devices are the ones in S06-06-devices-and-warm-start,
"Devices", fixed in `wb-vmd`'s code (X25-vmd-sandbox,
SEC02-no-host-fs-share, SEC05-default-deny).

- **Check before start.** Before every start and restore, `wb-vmd`
  checks its own description of the configuration against that set. It
  does that before it creates any Virtualization device or attachment
  object. It refuses any other device, any other attachment, a second
  network device, and a disk or serial port file outside the VM's
  bundle. The network device per slot is in S06-06-devices-and-warm-start,
  "Network device per slot". Each refusal is logged with its rule, and
  returns the rule in the gRPC error.
- **Why first.** Creating a disk attachment on a path the profile
  denies ends the confined process in an uncaught exception
  (X25-vmd-sandbox).
- **Profile.** On macOS, `wb-vmd`'s sandbox profile also refuses a
  shared directory, host audio input, and a disk or serial port file
  outside the bundle. It denies the lookup of the host clipboard
  service.

### What only the code keeps out

The profile can't refuse these, so only `wb-vmd`'s code keeps them out:

- a NAT network, which Apple's Virtualization service provides and
  which would bypass `wb-netd` and `wb-proxyd`;
- a disk in the bundle;
- a device on a descriptor `wb-vmd` holds.

A bridged network failed both ways in X25-vmd-sandbox. Confined, the
framework offered no host interface to bridge to. Unconfined, it
refused the attachment without the `com.apple.vm.networking`
entitlement, which `wb-vmd` isn't signed with.

Three checks verify the parts the profile doesn't enforce:

1. a unit test of the check (C11-host-daemons);
2. an in-guest conformance check that the guest has one network
   interface, with its lease from `wb-netd` (C01-network-and-dns);
3. a static check in CI, the SwiftLint custom rule
   `vmd_refused_device_class` in `.swiftlint.yml`. It rejects at least
   these in the Swift package's sources outside its tests:
   `VZNATNetworkDeviceAttachment`, `VZBridgedNetworkDeviceAttachment`,
   `VZSharedDirectory`, `VZVirtioFileSystemDeviceConfiguration`,
   `VZHostAudioInputStreamSource`, `VZSpiceAgentPortAttachment` and
   `VZVirtioSoundDeviceInputStreamConfiguration`. It also names the
   classes of the other kinds the check refuses with a rule of their
   own (network, share, audio input, console and storage), and of USB
   passthrough and custom virtio devices. It refuses the host vsock
   listener too: `VZVirtioSocketListener`, its delegate protocol, and
   `setSocketListener` ("The host opens every connection").

The static check excepts one file,
`Sources/wb-dev-bundle/ProvisionBoot.swift`: the NAT network that test
guests in the spike cache get on their first boot. It is in
`wb-dev-bundle`, test tooling that is never in the app bundle
(S10-tech-stack, "Test tooling"), and `wb-vmd` doesn't link it. A
second rule, `dev_bundle_refused_device_class`, checks that file
against every other class, so it can add only the NAT network.

### `wb-proxyd` takes a stream's identity from the connection, not from `wb-netd`

This serves SEC04-no-guest-secrets and SEC08-proj-isolation.

`wb-hostd` creates a hand-off socket for each VM at each start and
restore, and at the restarts of S04-07-supervision, "Restarting a daemon". It passes one end to `wb-proxyd`, naming the VM, and the
other to that VM's `wb-netd`.

- A stream's VM comes from the socket it arrived on. So do its policy,
  credential bindings and CA.
- Its name comes from the name reports that `wb-proxyd` checked and
  kept.
- What `wb-netd` writes with a stream can only narrow.

So a compromised `wb-netd` can't label a stream as another VM's, or as
the stream of a project that has no session in the VM
(S07-05-stream-hand-off).

**Status:** Draft
