# S07-15 - Non-HTTP Streams

**Purpose:** How `wb-proxyd` checks the protocol of each stream, and
what it does with SSH, other protocols and raw TCP.

## Design

A guest can send SSH, or any other protocol, to port 443 of an allowed
host. So `wb-proxyd` checks the first bytes of each stream against the
protocol policy expects on that host and port. It resets a stream that
is neither TLS nor HTTP, unless policy names that host and port for
raw TCP. SEC05-default-deny and SEC06-repo-writes hold as written.

Client certificates, ECH and tunnels are on S07-16-tls-and-tunnels.

### One protocol per host and port

Each host and port that the effective policy allows
(S07-01-per-vm-policy) expects one protocol:

| Port | Protocol |
|---|---|
| 80, when policy names `host:80` | plain HTTP, inspected (S07-07-hosts-and-modes, "Modes, per host") |
| a port that a raw TCP entry names ("Raw TCP entries") | raw TCP |
| every other allowed port | TLS, inspected or passed by the host's mode |

A policy file whose rules give one host and port two of these is
refused at load. In the union it is a conflict that refuses the
joining session (S07-01-per-vm-policy, "Conflicts refuse the joining session"). Both errors name the host, the port, and both sources
(NFR06-explained-refusals).

TCP to a port that policy doesn't name for the host is reset by
`wb-netd`, with the rule `port-not-allowed` (S07-02-packet-path, "Connections").

### First bytes

On a TLS or plain HTTP port, `wb-proxyd` reads the first bytes of the
stream before it resolves or connects upstream. So no byte of a
refused stream leaves the host.

- **On a TLS port** the stream must start with a TLS handshake record
  that holds a ClientHello. It is read by the ClientHello parser of
  S07-07-hosts-and-modes, "Name binding". The parser reassembles a
  ClientHello split across more than one record.
- **On port 80** the stream must start with an HTTP/1.1 or HTTP/1.0
  request line. An HTTP/2 connection preface is reset, because
  S07-08-requests-and-credentials (S07-08-requests-and-credentials, "Request form") parses HTTP/2 only
  inside TLS.
- **The byte cap.** The check reads at most a byte count fixed in code
  (SEC13-bounded-resources). A stream that doesn't match by then, or
  whose bytes are another protocol, is reset with the rule
  `stream-protocol-mismatch`.
- **The deadline.** A deadline fixed in code runs from the moment
  `wb-netd` hands the stream over to the decision. A stream that isn't
  decided by then is reset with the rule `stream-first-bytes-timeout`.
  That holds whether its client didn't send or sent too slowly.

In a server-first protocol, such as SMTP or MySQL, the client waits
for the server's greeting, which never comes. Without the deadline,
the stream would hang instead of failing with a reason.

#### Logging a reset

Each reset is a refusal in the audit log (SEC10-audit). It holds the
VM, the host, the port, the rule, and the protocol the first bytes
looked like: `ssh`, `tls`, `http`, `http2` or `unknown`. It never
holds the bytes themselves.

- Resets and refusals are rate-limited per rule, like the other events
  the guest can trigger (S07-02-packet-path, "Events and rate limits").
- `wb policy explain` shows the refusal with its rule, and the policy
  change that would allow it, if any (NFR06-explained-refusals).
- The guest sees a TCP reset.

A stream that passes its checks is logged too, once, with the rule
that let it on. That rule is `inspect-allowed` when the stream goes to
the HTTP checks of S07-08-requests-and-credentials, `pass-allowed`
when a pass relay sends its ClientHello upstream, and
`raw-tcp-allowed` when a raw TCP relay connects. A pass and a raw TCP record also name the policy
entry's source and reason. Each relay logs its end, with the bytes
it relayed each way.

A stream's end is logged once, by what ended it. When a recompute
(S07-01-per-vm-policy, "Open streams"), an address conflict or the
hand-off socket's end resets a stream, `wb-proxyd` stops its checks
and its dial and logs nothing more for it. A connection that opens
after that is closed before any byte goes upstream.

### Inside TLS on an inspected host

`wb-proxyd` offers only the ALPN protocol `http/1.1`, until I499 adds
`h2`. `wb-proxyd` resets a ClientHello whose ALPN list is non-empty
and leaves `http/1.1` out with `stream-protocol-mismatch`, before the
handshake completes.
A client with no ALPN list gets HTTP/1.1.

- **The handshake** runs under the deadline that runs from the
  hand-off, as on a plain port. A handshake that fails resets the
  stream:
  - a received `ech_required` alert with `tls-ech-refused`
    (S07-16-tls-and-tunnels, "Encrypted ClientHello");
  - any other alert from the client, or the client's close after the
    server's flight and before its first request byte, with
    `tls-client-rejected-leaf`. The record holds the name, the port,
    and the alert's description or `closed`. It names FR08-no-proxy-config,
    whose known gap is the usual cause: a client that doesn't trust
    the VM's CA (S09-08-guest-trust, "Fails closed");
  - the deadline with `stream-first-bytes-timeout`, and anything else,
    such as a malformed record, with `stream-protocol-mismatch`.
- **After the handshake** the bytes must start with an HTTP/1.1 or
  HTTP/1.0 request line. The byte cap applies, and the same deadline
  runs on. Only then does `wb-proxyd` hand the stream to the HTTP
  checks, which resolve and connect upstream at the first request
  that passes them.
- **Each request** on the stream has a deadline fixed in code, from its
  first byte to the end of its headers. For the first request it runs
  from the hand-over to the HTTP checks. A request past it ends the
  stream with the rule `http-header-timeout`
  (SEC13-bounded-resources). The other bounds of an HTTP/1.1 stream
  are in "HTTP/1.1 connections", below.
- **Protocol switches.** An upstream `101 Switching Protocols` answer
  resets the stream with the rule `http-tunnel`. The exception is a
  WebSocket upgrade that the host's policy allowed, answered with
  `Upgrade: websocket`. It relays both ways unchanged. Each
  policy recompute checks it again ("HTTP/1.1 connections").

### HTTP/1.1 connections

On an inspected HTTP/1.1 stream `wb-proxyd` opens the upstream connection at the
first request that passes the steps of S07-08-requests-and-credentials,
"Order of the steps", and keeps it for the stream's
later requests. A stream whose requests are all refused opens none.
These bounds are fixed in code (SEC13-bounded-resources):

| Bound | Value | On expiry |
| ----- | ----- | --------- |
| A request's head, from its first byte | 10 s | reset, `http-header-timeout` |
| From a response's end to the next request | 2 min | close, `http-idle-timeout` |
| The read of the kept connection before a later request goes upstream | 1 ms | the request goes upstream, or `502`, `upstream-request-failed` ("Upstream failures") |
| Each pause inside a request body | 30 s | reset, `http-body-timeout` |
| The first write upstream on plain HTTP, the first request head | 5 s | `502`, `upstream-request-failed` |
| Each later write upstream | 30 s | `502`, `upstream-request-failed` |
| From a request's end to its response head | 10 min | `502`, `upstream-request-failed` |
| Each pause inside a response body | 5 min | reset, `upstream-request-failed` |

Each recompute checks the request whose response is in flight, a
WebSocket relay or a server-sent event stream included, and resets the
stream when the new policy no longer allows it (S07-01-per-vm-policy,
"Open streams"). Between requests there is nothing to check, because
the next request passes the steps under the policy in effect when it
arrives. Once a later request passed the steps, the check runs on it
once more under the policy in effect, so a recompute that landed while
the steps ran still resets the stream.

The policy step gives this check, and without one every request gets
`http-step-missing` and none goes upstream. A nil check fails as
`http-open-check-missing`, and the stream is reset with
`policy-recomputed`. The step that holds a request's binding, the
injection step, must also fail the check when that binding is gone or
changed. This page only states that contract.

A body has no total cap: it streams through with constant memory. A
response head, with the interim answers before it, is capped at 1 MiB,
and one over the cap gets a `502` with `upstream-request-failed`.

A refusal answers with a short `text/plain` body that names the rule
and the host, never the guest's bytes, and `Connection: close`. The
stream ends after it, and the refusal is logged with its rule.

#### Upstream failures

An upstream connection that fails to open gets a `502` that names its
rule (S07-07-hosts-and-modes). The answer never holds the error's
text, which can hold names from the server's certificate. When the
upstream fails before its response began, the guest gets a `502` with the
rule `upstream-request-failed`. A response body that breaks off resets
the stream, so the guest can't take it for whole.

A kept connection that the server closed before any byte of the
response is the exception: `wb-proxyd` closes the stream to the guest
with no answer, as a server's idle close would, and logs it with
`upstream-idle-close`. The client retries on a new stream.

`wb-proxyd` reads the kept connection while the stream waits for the
next request. The server's close then closes the stream at once,
unless the next request's first byte has arrived. From that byte the
server's close no longer ends the stream at once: the request's
handling does, and a refusal keeps its answer and its record.

Before a later request goes upstream, pipelined or not, `wb-proxyd` reads
the connection once more for at most 1 ms, which the request waits when
the server didn't send a byte. Bytes in the socket that the read sees get
the request a `502` with `upstream-request-failed`, and it doesn't go
upstream. A read that times out can have returned before it reached the
socket, when `wb-proxyd` waited to run past its deadline. So after a
timeout `wb-proxyd` asks the kernel how many bytes the socket holds
unread (S12-01-platform-interfaces, "Socket receive queue"). With none,
the request goes. With some, the read is made again, a bounded number
of times, and then the request gets that `502` with the detail "unread
bytes in the kept connection's socket". A count that fails gets the
request the same `502`. Bytes that reach the socket after the count, or
the rest of a TLS record that the TLS layer already holds, are read as
the start of the response: nothing tells them apart.

The response goes to the guest with HTTP/1.1, the reason phrase of its
status code, the server's fields without the hop-by-hop ones, through
the response step, and with the framing `wb-proxyd` sends the body
with. Interim `1xx` answers other than `101` are dropped, at most 16 of
them. An upstream `Connection: close`, a body that runs to the
connection's end, or a body the guest can't read the end of, such as an
unframed body to an HTTP/1.0 client, closes the guest's stream after
the response.

### SSH

SSH to a git forge is refused.

SSH reaches a host only through a raw TCP entry. Every other allowed
port expects TLS or HTTP, and SSH fails the first-byte check there.

These are guarded hosts, which can't have a raw TCP entry ("Raw TCP
entries"):

- a forge that a built-in kind or a project's remote names;
- the SSH hosts of the built-in kinds, such as `ssh.github.com`
  (S07-11-http-policy, "git hosting").

The guest doesn't need SSH:

- It has no SSH keys (SEC04-no-guest-secrets).
- The guest's clone gets each SSH remote rewritten to
  `https://host/path` (S08-01-into-the-guest, "Remote URLs").

So every push to a forge that a built-in kind or a project's remote
names goes over HTTPS through the git hosting profile.
SEC06-repo-writes holds for it.

A forge that nothing names, reached through a raw TCP entry the user
added, is a T01-allowed-channels channel like any raw TCP entry.

### Other protocols on allowed ports

A database protocol, SMTP, or any other protocol sent to a TLS or HTTP
port is reset as above.

A protocol that starts in plain text and switches to TLS is reset too.
Examples are PostgreSQL's `SSLRequest` and SMTP's `STARTTLS`.

A user who needs such a host adds a raw TCP entry.

### Raw TCP entries

A raw TCP entry names one host and one port. The entry allows that
host and port by itself.

- The host doesn't need another rule. Its name resolves for the guest
  once an entry names it.
- `wb-proxyd` resolves the host itself. It connects to that port under
  S07-07-hosts-and-modes, "Upstream address".
- It relays bytes both ways unchanged, with no first-byte check. A
  server-first protocol works there.

An entry is in the same class as a pass host, with the same
restrictions (S07-07-hosts-and-modes, "pass"):

- *One named host.* The entry names one exact host and one port. A
  wildcard host, an IP literal (S07-03-dns, "IP literals") or a port
  range is refused at load. The hostname comes from the synthetic
  address, which is the only name binding a raw stream has.
- *Only the user sets it.* Only the global policy or a project's
  network policy on the host adds one (S09-policy-credentials-audit).
  Repository configuration, an approval, `wb allow`, and learn mode
  never do (SEC09-host-policy, S07-17-approvals-and-learning).
- *A reason for each.* An entry without a reason is refused at load.
  `wb policy explain` lists every raw TCP entry with its host, port,
  file and reason.
- *Never on a guarded host.* A guarded host can't have a raw TCP entry
  on any port (S07-07-hosts-and-modes, "Guarded hosts"). The same
  checks as for a pass host apply: at load, at every recompute over
  the union, and when a binding is added later. So git hosting, the
  model API and the package registries are reached only over
  inspected TLS (SEC06-repo-writes, SEC07-dep-gate).
- *Audited.* Each policy change that adds a raw TCP entry is a Device
  Config State Change (5019) event, with the host, the port, the file
  and the reason (SEC10-audit).
- *Residual channel.* `wb-proxyd` can't read the bytes of a raw
  stream. So each entry is a T01-allowed-channels channel, as a pass
  host is.

S07-01-per-vm-policy lists the raw TCP cases of a conflict, of a
change while sessions run, and of a session end. S07-01-per-vm-policy, "Open streams" closes a raw relay whose entry is gone.

## Decisions

### Check the first bytes of every stream

`wb-proxyd` resets a stream that is neither TLS nor HTTP, unless
policy names its host and port for raw TCP.

- **Why:** a guest can send SSH, or any other protocol, to port 443 of
  an allowed host.
- **Decided:** I47 (B47-non-http-streams).

**Status:** Draft
