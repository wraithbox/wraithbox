# S09-13 - Event Senders

**Purpose:** How `wb-hostd` tells the senders of event records about the
audit budgets, what it holds back, and when it stops a VM for its
records.

**Requirements:** SEC10-audit, SEC13-bounded-resources

## Design

### Budget notices

`wb-netd` and `wb-proxyd` send their records over the event channel
(S04-08-records-and-bounds, "Event records"). When a record puts a VM
over a budget (S09-11-audit, "Budgets"), `wb-hostd` sends each sender
of that VM a budget notice with the rule and when it ends. The senders
refuse new work until then. A notice that doesn't arrive is sent again
with the next record.

### The hold

`wb-hostd` stops reading a sender's channel while the audit writer
holds its cap of records, and none of the sender's records is dropped.
The sender's writes then fail, and it refuses new work with
`event-channel-blocked`. That is the only hold. A budget never holds a
channel.

Each sender queues its records until a write succeeds, and drops none.
The queue holds at most 4096 records of up to 4 KiB each, so 16 MiB. At
that cap the sender stops reading guest input, and refuses new work
with `event-channel-blocked`, until the queue is empty. Only work the
sender admitted adds records, so the per-VM caps on lookups,
connections, streams and requests bound what fills the queue
(S07-02-packet-path, "Events and rate limits" and "Per-VM caps").

The one exception to the cap is the close of a VM's hand-off socket
in `wb-proxyd`: a socket end, a replacement, a reported close, or a
stop (S07-20-handoff-sockets, S07-21-vm-end). At a close, each stream's
handler queues one last record past the cap and counts anything more in
a run. A stop adds one record for each of the VM's open runs and one
`stream-end-unrecorded` count. The per-VM caps on streams and the rules
that make runs bound them.

### The margin

A sender that ignores the notice has its VM stopped. `wb-hostd` counts
each sender's records of a VM over a budget on their own, apart from
the other senders' records of that VM. Over the events budget it
counts the records, and over the bytes budget their bytes. The count
starts again when the budget's minute or day turns.

The margin leaves room for the records of work the sender admitted
before the notice: its full queue, and as many again in its socket's
buffer. So the margin is 8192 records, or 32 MiB over the bytes budget. When
one sender's count passes it, `wb-hostd` stops the VM at once with
`event-budget-ignored` ("Stops for the audit log"), and logs the rule
with the sender and the VM.

`wb-hostd` writes every record it reads, the ones past the margin too.
So one sender's overrun never counts against another sender's records
of the same VM. A `wb-netd` that ignores its notices can't hold
`wb-proxyd`, which serves every VM (T14-shared-proxyd).

### Stops for the audit log

`wb-hostd` stops a VM at once for its audit log with one of these
rules:

- `audit-write-failed` or `audit-free-space`: a record of the VM can't
  be written, or its data disk grew while the log's volume is below
  the floor (S09-11-audit, "Free space and failed writes");
- `event-budget-ignored`: one sender of the VM passed the margin.

It closes the VM's run without a stop request the guest could delay,
and the VM's sessions are lost. It logs the stop with the rule. Such a
stop isn't an exit of `wb-netd` or `wb-proxyd`, so it counts toward no
restart limit (S04-07-supervision, "Restarting a daemon"). `wb-proxyd`
isn't ended or held for it, and the other VM keeps its network.

### At a VM's stop

Once a VM's stop begins, `wb-hostd` reads its `wb-netd`'s channel past
the hold, up to a bound, and once the sender exits it reads what it
left, up to the same bound. So the stop record gets the runs `wb-netd`
flushes at its close, and a VM stop doesn't wait for the queue
(S04-08-records-and-bounds, "Host work the guest can cause").

The bound is the stop allowance, one of two exceptions to holding
records back without a drop. A sender that keeps sending after its stop
began has the records past the bound left unread, and `wb-hostd` logs
that with `event-stop-allowance`.

At a VM's stop, `wb-hostd` reads `wb-proxyd`'s channel the same way, up
to the last record of the VM that `wb-proxyd` names at the VM's end
(S07-21-vm-end, "Events in band"). That read's bound adds the records
the closes of every VM's sockets may queue past the cap.

### Late records

A record from `wb-proxyd` of a VM whose events already ended is late.
It isn't a crash of `wb-proxyd`, because ending `wb-proxyd` would cost
every other VM its network. `wb-hostd` writes it as its own record,
after the VM's stop record, and logs it with `event-vm-ended`.

Per end of the VM's slot, `wb-hostd` writes at most the stop allowance
of late records. Past that it drops each late record of that slot, the
other exception, and logs the drops with `event-vm-ended`. So a late
record fails closed for its own VM only (S07-21-vm-end, "When
`wb-proxyd` may name a generation").

### Invalid records

`wb-hostd` ends a sender whose record is malformed, or names a VM the
sender may not name, with the rule `event-record-invalid`. `wb-netd`
may name only its own VM. `wb-proxyd` may name a VM that runs or whose
events ended, but not one that never ran. A read of the channel that
fails otherwise ends it with `event-channel-failed`.

## Decisions

### Stop the VM, never hold the shared channel

- **Why:** a hold of `wb-proxyd`'s channel for one VM's budget would
  refuse every VM's streams and requests (T14-shared-proxyd). Counting
  the margin per sender keeps one sender's overrun from counting
  against another's records, and stopping the VM bounds what the
  overrun writes.
- **Rejected:** hold the channel of the last record's VM past a margin
  of all its senders' records (PR740). A `wb-netd` that ignores its
  notices then holds `wb-proxyd` for every VM.
- **Decided:** I741 (2026-11-10).

**Status:** Draft
