package events

import (
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
)

// The margin of S09-13-event-senders, and the late records of
// a VM whose events ended (S07-21-vm-end, "When `wb-proxyd` may name a
// generation"). Both keep one VM's sender from costing another VM its
// network through wb-proxyd's shared channel (T14-shared-proxyd;
// SEC13-bounded-resources, "limits, per VM").

// margin is how far one sender's records of one VM may go while the VM
// is over a budget, before wb-hostd stops the VM: records while it is
// over audit_events_per_minute, and record bytes, as they came on the
// channel, while it is over audit_vm_bytes_per_day.
type margin struct {
	records, bytes int
}

// defaultMargin leaves a sender that heeds its notices room for the
// records of work it admitted before the notice: its full queue
// (eventchan.DefaultQueueCap) and as many again in its socket's buffer,
// as stopAllowance does, each up to eventchan.MaxRecord bytes. The
// count is per sender, so one sender's overrun never counts against
// another's records of the same VM.
var defaultMargin = margin{
	records: 2 * eventchan.DefaultQueueCap,
	bytes:   2 * eventchan.DefaultQueueCap * eventchan.MaxRecord,
}

// overrun is one sender's records of one VM while the VM is over a
// budget, in the budget's current minute or day.
type overrun struct {
	rule           string
	until          time.Time
	records, bytes int
	// stopped is set once the receiver stopped the VM for this count.
	stopped bool
}

// passed reports whether o is past m for its budget's rule.
func (m margin) passed(o *overrun) bool {
	if o.rule == audit.RuleBytes {
		return o.bytes > m.bytes
	}
	return o.records > m.records
}

// countOverrun counts a record of size bytes from the sender of vm
// while vm is over budget b, and stops vm when the count passes the
// margin (S09-13-event-senders, "The margin"). The count starts again
// when the budget's minute or day turns. The receiver reads on: it
// never holds a channel for one VM's budget. It stops vm once per
// count, and only while vm runs.
func (r *Receiver) countOverrun(vm eventchan.VM, b audit.Budget, size int) {
	if b.Rule == "" {
		return
	}
	h := r.hub
	h.mu.Lock()
	o := r.overruns[vm]
	if o == nil || o.rule != b.Rule || !o.until.Equal(b.Until) {
		o = &overrun{rule: b.Rule, until: b.Until}
		r.overruns[vm] = o
	}
	o.records++
	o.bytes += size
	stop := !o.stopped && h.margin.passed(o) && h.live[vm]
	if stop {
		o.stopped = true
	}
	records, bytes := o.records, o.bytes
	h.mu.Unlock()
	if !stop {
		return
	}
	// The VM manager stops the slot's current run. The VM was live just
	// now, and a new generation of the slot starts only after this
	// one's End, so the stop reaches this VM.
	slot := eventchan.SlotName(vm.Slot)
	h.logger.Warn("vm stopped, its event sender ignores the budget", "rule", RuleBudgetIgnored, "decision", "stop-vm",
		"sender", r.src.Sender, "vm", vm.String(), "budget_rule", b.Rule, "until", b.Until.UTC().Format(time.RFC3339),
		"records_over", records, "bytes_over", bytes)
	h.log.ForceStop(slot, RuleBudgetIgnored)
}

// lateCount is one receiver's records of a slot's ended VMs since the
// slot's last End.
type lateCount struct {
	ended   uint64
	records int
}

// writeLate handles a record from wb-proxyd of a VM whose events ended:
// the VM stopped while wb-proxyd still held records of it. It isn't a
// crash of wb-proxyd, so the other VM keeps its network
// (S07-21-vm-end, "When `wb-proxyd` may name a generation"). The record
// is written as its own record, after the VM's stop record, and gets no
// notice and no margin count: its VM doesn't run. At most the stop
// allowance of them is written per End of the slot. Past it they fail
// closed for that VM only: each is dropped, and the drops are logged
// with the rule.
func (r *Receiver) writeLate(from audit.From, vm eventchan.VM, rec *auditv1.EventRecord) {
	ended := r.hub.endedOf(vm.Slot)
	c := r.late[vm.Slot]
	if c == nil || c.ended != ended {
		c = &lateCount{ended: ended}
		r.late[vm.Slot] = c
	}
	c.records++
	decision, msg, limit := "record", "event record of a stopped VM written as its own record", &r.lateLog
	if c.records > r.hub.allowance {
		decision, msg, limit = "drop", "event record of a stopped VM dropped, past the stop allowance", &r.dropLog
	} else {
		r.write(from, vm, rec)
	}
	if n, ok := limit.due(time.Now()); ok {
		r.hub.logger.Warn(msg, "rule", RuleVMEnded, "decision", decision, "sender", r.src.Sender,
			"vm", vm.String(), "sequence", from.Sequence, "records", n, "allowance", r.hub.allowance)
	}
}
