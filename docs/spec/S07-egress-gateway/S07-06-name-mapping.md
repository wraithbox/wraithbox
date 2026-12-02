# S07-06 - Name Mapping

**Purpose:** How `wb-proxyd` keeps its own checked copy of the names
`wb-netd` gave synthetic addresses: name reports, releases, replay,
lifetime, the second count of the wildcard budget, and the copy
`wb-hostd` keeps.

## Design

Each VM's copy of the name mapping arrives over the VM's hand-off
socket, in the messages of S07-05-stream-hand-off. A stream to an
address the copy doesn't hold is refused there.

### Name reports

For each `A` answer with a synthetic address, `wb-netd` sends the name
and the address on the VM's hand-off socket before the answer leaves.
With the ordering property of S07-05-stream-hand-off ("Transport"),
the report arrives before any stream to that address. A report doesn't
hold a descriptor.

`wb-proxyd` adds the pair to its copy of the VM's mapping only when
all of these hold:

- the name is in canonical form, lowercase and without a trailing dot,
  and passes the name form rule (S07-03-dns);
- the VM's effective policy allows the name;
- the address is in the synthetic range;
- the copy doesn't hold the address for another name;
- a name allowed only by a wildcard entry fits the wildcard budget
  ("Wildcard budget, second layer").

Otherwise it drops the report. It logs it with the rule
`name-report-refused` and the check that failed: `message-form`,
`name-form`, `not-allowed`, `synthetic-range`, `address-conflict` or
`wildcard-budget`.

#### Malformed reports

A report or release that fails the message form, the name form or the
synthetic range is malformed, and so is a stream message of the wrong
form (S07-05-stream-hand-off, "Streams"). An honest `wb-netd` never sends one,
because `wb-hostd` checks the same entry first. For a malformed
message, `wb-proxyd` also:

1. closes the VM's hand-off socket, and every stream that came on it;
2. tells `wb-hostd` with a `HandoffSocketClosed` that names the
   socket, the rule `name-report-malformed`, and the check that failed:
   `message-form`, `name-form` or `synthetic-range`.

`wb-hostd` then ends that `wb-netd`, and counts the exit toward the
restart limit, as for a malformed accounting record
(S04-08-records-and-bounds, "Accounting and event channels").
S07-20-handoff-sockets ("Closing a socket") has this for every rule,
and how a notice for another socket is ignored.

#### Address conflicts

A report whose address the copy holds for another name means
`wb-netd` gave out an address it hadn't released. `wb-proxyd` then:

- removes the old entry too;
- closes every open stream to that address.

Streams to it are then refused until a later report is accepted.

A report that repeats an entry the copy holds, such as a replay,
doesn't change the copy.

### Releases

An entry stays in the copy until `wb-netd` releases its address.
`wb-netd` sends the release when the entry expires: once its TTL
plus the guard interval has passed since its last answer and no
connection to it is open. It doesn't wait until another name needs
the address (S07-03-dns, "Synthetic pool").

So `wb-netd`'s clock governs. `wb-proxyd` doesn't expire entries on a
clock of its own. A stream already open keeps the name it got at
hand-off.

- A release for an address the copy doesn't hold is logged and
  ignored.
- If a release can't be sent, `wb-netd` keeps the address out of the
  pool. It sends the release again, in order, before any later report.

The copy holds at most the 131,072 addresses of the pool
(SEC13-bounded-resources).

### Replay

On each new hand-off socket, `wb-netd` first sends a name report for
every live entry of its mapping. It sends them in order, and before
any other message. A replay send that fails with `ENOBUFS` is retried
in order, so no later message overtakes it.

`wb-proxyd` checks each report as in "Name reports", with the bounds
that `wb-hostd` puts on mapping entries:

- at most one entry per address of the pool;
- the name in canonical form;
- the address in the synthetic range.

After a `wb-proxyd` restart the replay rebuilds its copy.

After a `wb-netd` restart, the new `wb-netd` holds the mapping that
`wb-hostd` kept from its accounting records
(S04-08-records-and-bounds, "Accounting and event channels", and
S04-07-supervision, "Restarting a daemon"). Its replay matches the
copy `wb-proxyd` kept.

### Lifetime

The copy belongs to the VM. `wb-proxyd` keeps it across a save and
restore, as `wb-netd`'s mapping is kept (S04-architecture). Time while
the VM is saved counts as it does for that mapping.

The copy and `wb-netd`'s mapping are both cleared only at a start that
isn't a restore. Otherwise releases alone remove entries. So a VM that
idles and is saved and restored keeps the answers its guest cached.

`wb-proxyd` learns of such a start from a *fresh* `HandoffSocket`
(S07-05-stream-hand-off, "From `wb-hostd`"). `wb-hostd` sets its
`fresh` field on each `HandoffSocket` after such a start until
`wb-proxyd` acknowledges one. So the first socket `wb-proxyd`
acknowledges after the start is fresh, also when an earlier one failed
or `wb-proxyd` restarted in between. It sends that message before the run's first
`PolicyChange`. `wb-netd` refuses a `HandoffSocket` that sets `fresh`
with `message-form`, since its own start clears its mapping.

`wb-proxyd` checks a fresh message like any other. It then closes the
VM's old socket and every stream that came on it, so no message of the
previous run reaches the cleared state. Then it clears the copy and
the wildcard names, and drops the VM's effective policy and sequence.
It keeps the generation, and logs the clear with the rule
`vm-fresh-start`.

Until the run's first `PolicyChange`, `wb-proxyd` doesn't hold a policy for
the VM, so every report and stream is refused (SEC05-default-deny).
That `PolicyChange` may start at sequence 1 again. A new `wb-netd`
gives out addresses the previous run held, and none of them conflicts
with an entry of that run.

### Wildcard budget, second layer

`wb-netd` debits the wildcard budget before it answers (S07-03-dns).
`wb-proxyd` keeps a second count against the same budget: the distinct
names it accepted only under a wildcard entry, per VM and active
period. A replayed or repeated name isn't counted again.

Before it accepts a name that adds to the count, `wb-proxyd` writes
the name to `wb-hostd` as an accounting record, `ProxydWildcardName`
(S04-08-records-and-bounds, "Accounting and event channels"). A write
that fails, or that blocks for more than 100 ms, counts as failed. The
report is then refused with the rule `name-report-refused` and the
check `wildcard-budget`.

`wb-hostd` keeps the set per VM and active period, and gives it to a
new `wb-proxyd` at start, in the payload of its `ProxydStart` message. A `wb-proxyd` restart thus keeps the count.

At the start of a new active period (S07-01-per-vm-policy), `wb-hostd`
clears its set for the VM, then sends `wb-proxyd` an
`ActivePeriodStart` that names the VM and doesn't hold a descriptor.
`wb-proxyd` clears its count for the VM and logs it with the rule
`active-period-start`. The copy keeps its entries, as `wb-netd`'s
mapping does. `wb-proxyd` doesn't acknowledge the message. It decides
the control messages about a VM in order (S07-21-vm-end), so the
acknowledgment of a later message about the VM says this one applied. A fresh `HandoffSocket` clears the count too
("Lifetime").

Once `wb-hostd` has read `wb-proxyd`'s records, its set for the active
period holds every name `wb-proxyd` counts in it. A restart thus never
seeds a count lower than the one `wb-proxyd` held. A write may be in
flight when a period starts: `wb-hostd` may count the name in the
period that ended and clear it with that period.

So `wb-proxyd` counts a name only when no `ActivePeriodStart` for the
VM applied during its write. Otherwise it writes the name again and
decides the report once more, and logs each write after the first with
the rule `wildcard-name-rewritten`. After 3 writes that a period start
crossed, it refuses the report with `name-report-refused` and the check
`wildcard-budget`. A fresh `HandoffSocket` during the write closes the
socket the report came on, and the report is dropped: the name is
neither counted nor mapped.

A name in `wb-hostd`'s set that `wb-proxyd` then refuses fails closed
for egress: the second layer only admits fewer names. The budget is at
most 65,534 names, one below the 65,535 that `wb-hostd` keeps per VM,
which leaves room for one such name in a full set ("Kept by
`wb-hostd`"). Two or more in one period, with the budget within that
many of its largest, still end `wb-proxyd` for every VM (I1001).

Refused lookups never reach `wb-proxyd`, so its count is at most
`wb-netd`'s.

### Kept by `wb-hostd`

`wb-hostd` builds a copy of each VM's mapping from `wb-netd`'s
accounting records, with the checks of S04-08-records-and-bounds
("Mapping entries are checked"). It also refuses an entry whose name or
address the VM holds for another, with `mapping-entry-invalid` and the
check `mapping-conflict`. An entry the VM holds already is a renewal,
which moves its receipt time. A new entry past the count of 131,072
has the check `entry-count`.

A release of an address the VM doesn't hold is logged with
`mapping-release-unheld`, rate-limited, and leaves the copy unchanged.

The other records are malformed (`accounting-record-malformed`) when:

- the VM is one `wb-hostd` never started (`vm-not-served`). Records a
  stopped VM's daemons left in the channel are still kept;
- a mapping entry comes from `wb-proxyd`;
- a debit or a `ProxydWildcardName` goes past 65,535 names per VM
  (`wildcard-count`). A repeated one counts once.

The wildcard budget is at most 65,534, one below that bound. A policy
file with a larger one is refused with `policy-value-invalid`, and an
effective policy with `policy-bound`.

`wb-hostd`'s set can hold a name its daemon didn't count: a debit
written across a period start (S07-03-dns, "Wildcard budget"), or a
name `wb-proxyd` refused after `wb-hostd` kept it ("Wildcard budget,
second layer"). More than one can land between `wb-hostd`'s clear of
the set and the daemon applying `ActivePeriodStart`. The cap leaves
room for one uncounted name at a full budget, so one doesn't end
`wb-netd` or `wb-proxyd` (SEC13-bounded-resources,
SEC08-proj-isolation). Two or more in one period pass the bound and
end the daemon when the budget is within that many of its largest
(I1001). A name past the bound is still malformed.

`wb-proxyd` can write a `ProxydWildcardName` just before a VM stops or
restarts, and `wb-hostd` reads it after. Ending `wb-proxyd` for it
would stop the other VMs too (SEC08-proj-isolation). So a name for a
VM that is stopped, or whose hand-off socket `wb-proxyd` hasn't
acknowledged since its start, is logged with `proxyd-name-unserved`,
rate-limited. `wb-hostd` keeps the name while the VM is stopped and
after a restore, because it counts against the period the VM goes on
with. After a start that cleared the VM's counts, `wb-hostd` drops it.
The name came from the previous run, and `wb-proxyd`'s count for the
new run doesn't hold it.

A channel that fails ends its sender with `accounting-channel-failed`,
but a sender that closes its own channel isn't ended.

Once `wb-netd` has exited, `wb-hostd` reads what is left in its
accounting channel until the socket is empty, and then stops reading
(S04-08-records-and-bounds, "Accounting records"). A copy of
`wb-netd`'s end that is still open doesn't keep the read going, such
as one `wb-netd` sent over another socket that nobody reads. So a VM
stop doesn't wait for it (SEC13-bounded-resources).

Each record read then is checked and kept as one read before the
exit. The read after the exit is bounded at more records than the
socket's buffer holds, so only a writer other than the exited
`wb-netd` can reach the bound. The records past it, and every write
after the stop, are refused unread. Each stop of the read after the
exit is logged with `accounting-sender-gone`, whether the socket was
empty, the sender's end was closed, or the bound was reached.

The decision behind this design, I68, is on S07-05-stream-hand-off.

**Status:** Draft
