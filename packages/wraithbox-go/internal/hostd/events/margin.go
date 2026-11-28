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
// over either budget, and, while it is over audit_vm_bytes_per_day,
// also the bytes the audit writer counted for them
// (audit.Writer.RecordCounted).
type margin struct {
	records, bytes int
}

// defaultMargin leaves a sender that heeds its notices room for the
// records of work it admitted before the notice: its full queue
// (eventchan.DefaultQueueCap) and as many again in its socket's buffer,
// as stopAllowance does. The bytes are as many records of
// eventchan.MaxRecord bytes each, a bound on a sender's records, not on
// the audit lines the writer makes of them. The count is per sender, so
// one sender's overrun never counts against another's records of the
// same VM.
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
}

// passed reports whether o is past m: its records under either budget,
// its bytes under audit_vm_bytes_per_day.
func (m margin) passed(o *overrun) bool {
	return o.records > m.records || o.rule == audit.RuleBytes && o.bytes > m.bytes
}

// countOverrun counts a record of vm that the audit writer counted as
// size bytes while vm is over budget b, and stops vm when the count
// passes the margin (S09-13-event-senders, "The margin"). The count
// starts again when the budget's minute or day turns. The receiver
// never holds wb-proxyd's channel for one VM's budget. Once the stop is
// decided, the hub keeps that until vm's End, across the windows:
// wb-netd's channel is held (holdStopped), and wb-proxyd's records of
// vm are late (writeLate), so a sender that sends on after the stop is
// bounded even when the stop doesn't take effect.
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
	stop := !h.stopped[vm] && h.margin.passed(o) && h.live[vm]
	if stop {
		h.stopped[vm] = true
	}
	records, bytes := o.records, o.bytes
	h.mu.Unlock()
	if !stop {
		return
	}
	// The VM manager stops the slot's run only while it is this
	// generation, so a stop decided as vm ended never reaches the
	// slot's next run (vm.Manager.ForceStopRun).
	slot := eventchan.SlotName(vm.Slot)
	h.logger.Warn("vm stopped, its event sender ignores the budget", "rule", RuleBudgetIgnored, "decision", "stop-vm",
		"sender", r.src.Sender, "vm", vm.String(), "budget_rule", b.Rule, "until", b.Until.UTC().Format(time.RFC3339),
		"records_over", records, "bytes_over", bytes)
	h.log.ForceStopRun(slot, vm.Generation, RuleBudgetIgnored)
}

// holdStopped holds the channel of a wb-netd whose VM's stop is decided
// (countOverrun) until the stop releases it: the sender's stop began and
// the stop allowance isn't spent, or the sender is gone. A wb-netd
// serves one VM, so the hold costs no other VM its records. It logs the
// hold with the rule, at most once a second.
func (r *Receiver) holdStopped() {
	if r.src.VM == nil || r.released() || !r.hub.isStopped(*r.src.VM) {
		return
	}
	if n, ok := r.stopLog.due(time.Now()); ok {
		r.hub.logger.Warn("event channel held, its VM's stop is decided", "rule", RuleBudgetIgnored, "decision", "hold",
			"sender", r.src.Sender, "vm", r.src.VM.String(), "holds", n, "after_sequence", r.last)
	}
	select {
	case <-r.gone:
	case <-r.stopWake():
	}
}

// lateCount is one receiver's late records of a slot since the slot's
// last End, and the ones it dropped past the stop allowance. Guarded by
// hub.mu.
type lateCount struct {
	records int
	dropped uint64
	// first and last are when the first and the last drop happened,
	// and generation and sequence name the last dropped record.
	first, last          time.Time
	generation, sequence uint64
}

// dropRecord is the audit record of c's drops by sender, for the slot's
// End or the receiver's exit: one record with event-vm-ended and the
// count, so the log says how many records it lacks (S09-13-event-senders,
// "Late records"). It reports false when c dropped none.
func (c *lateCount) dropRecord(slot auditv1.Slot, sender string) (audit.Record, bool) {
	if c == nil || c.dropped == 0 {
		return audit.Record{}, false
	}
	// The window is the seconds from the first drop to the last, counted
	// up, from 1 to the longest window a run may name.
	window := uint32(eventchan.MaxRunWindow)
	if secs := int64(c.last.Sub(c.first)/time.Second) + 1; secs >= 1 && secs < eventchan.MaxRunWindow {
		window = uint32(secs)
	}
	from := audit.From{Slot: eventchan.SlotName(slot), Generation: c.generation, Sender: sender, Sequence: c.sequence}
	return audit.RunFromChannel(from, audit.ChannelRun{
		ClassUID: audit.ClassDetectionFinding, Decision: "drop", Rule: RuleVMEnded,
		Count: c.dropped, WindowSeconds: window,
	}), true
}

// writeLate handles a record from wb-proxyd of a VM whose events ended,
// or whose stop is decided: the VM stopped while wb-proxyd still held
// records of it, or wb-proxyd sends on past the margin. It isn't a
// crash of wb-proxyd, so the other VM keeps its network (S07-21-vm-end,
// "When `wb-proxyd` may name a generation"). The record is written as
// its own record and gets no notice and no margin count. At most the
// stop allowance of them is written per End of the slot. Past it they
// fail closed for that VM only: each is dropped, the drops are logged
// with the rule, and their count is written at the slot's End or the
// receiver's exit (dropRecord).
func (r *Receiver) writeLate(from audit.From, vm eventchan.VM, rec *auditv1.EventRecord) {
	h := r.hub
	now := time.Now()
	h.mu.Lock()
	c := r.late[vm.Slot]
	if c == nil {
		c = &lateCount{}
		r.late[vm.Slot] = c
	}
	c.records++
	drop := c.records > h.allowance
	if drop {
		if c.dropped == 0 {
			c.first = now
		}
		c.dropped++
		c.last, c.generation, c.sequence = now, vm.Generation, from.Sequence
	}
	h.mu.Unlock()
	decision, msg, limit := "record", "event record of a stopped VM written as its own record", &r.lateLog
	if drop {
		decision, msg, limit = "drop", "event record of a stopped VM dropped, past the stop allowance", &r.dropLog
	} else {
		r.write(from, vm, rec)
	}
	if n, ok := limit.due(now); ok {
		h.logger.Warn(msg, "rule", RuleVMEnded, "decision", decision, "sender", r.src.Sender,
			"vm", vm.String(), "sequence", from.Sequence, "records", n, "allowance", h.allowance)
	}
}

// writeDrops writes the drop records End or detach collected, and logs
// each with the rule.
func (h *Hub) writeDrops(drops []audit.Record) {
	for _, d := range drops {
		h.log.RecordCounted(d)
		h.logger.Warn("dropped late event records counted in the audit log", "rule", RuleVMEnded, "decision", "drop",
			"vm", d.Slot, "generation", d.Generation, "records", d.Fields().Run.Count)
	}
}
