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
// is over a budget, before wb-hostd stops the VM: records in one UTC
// minute while it is over either budget, and, while it is over
// audit_vm_bytes_per_day, also the bytes the audit writer counted for
// them in the budget's day (audit.Writer.RecordCounted).
type margin struct {
	records, bytes int
}

// defaultMargin leaves a sender that heeds its notices room for the
// records of work it admitted before the notice: its full queue
// (eventchan.DefaultQueueCap) and as many again in its socket's buffer,
// as stopAllowance does. The bytes are as many records of
// eventchan.MaxRecord bytes each, a bound on a sender's records, not on
// the audit lines the writer makes of them. The count is per sender
// and run, so one sender's overrun never counts toward another's
// margin.
var defaultMargin = margin{
	records: 2 * eventchan.DefaultQueueCap,
	bytes:   2 * eventchan.DefaultQueueCap * eventchan.MaxRecord,
}

// overrun is one sender's records of one VM while the VM is over a
// budget: its bytes in the budget's current minute or day, and its
// records in the current UTC minute.
type overrun struct {
	rule   string
	until  time.Time
	bytes  int
	minute time.Time
	// records is the count in minute.
	records int
}

// recordsWindow is the window of the records count under budget b: the
// budget's own minute under audit_events_per_minute, and the current
// UTC minute under audit_vm_bytes_per_day, so the records count is a
// rate under both rules (S09-13-event-senders, "The margin").
func (h *Hub) recordsWindow(b audit.Budget) time.Time {
	if b.Rule == audit.RuleBytes {
		return h.now().UTC().Truncate(time.Minute)
	}
	return b.Until
}

// passed reports whether o is past m: its records under either budget,
// its bytes under audit_vm_bytes_per_day.
func (m margin) passed(o *overrun) bool {
	return o.records > m.records || o.rule == audit.RuleBytes && o.bytes > m.bytes
}

// countOverrun counts a record of vm that the audit writer counted as
// size bytes while vm is over budget b, and stops vm when the count
// passes the margin (S09-13-event-senders, "The margin"). The bytes
// count starts again when the budget's minute or day turns, and the
// records count when its window turns (recordsWindow). The receiver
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
	if w := h.recordsWindow(b); !o.minute.Equal(w) {
		o.minute, o.records = w, 0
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

// takeDrops returns the audit record of c's drops by sender since the
// last one, for the slot's End, the receiver's exit or the drop timer
// (flushDrops): one record with event-vm-ended and the count, so the log
// says how many records it lacks (S09-13-event-senders, "Late
// records"). It starts the drop count again, and reports false when c
// dropped none. The caller holds hub.mu.
func (c *lateCount) takeDrops(slot auditv1.Slot, sender string) (audit.Record, bool) {
	if c == nil || c.dropped == 0 {
		return audit.Record{}, false
	}
	defer func() { c.dropped = 0 }()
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
// with the rule, and their count is written at the slot's End, at the
// receiver's exit, and each dropEvery while it isn't zero (takeDrops).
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

// writeDrops writes the drop records End, detach or flushDrops
// collected, and logs each with the rule.
func (h *Hub) writeDrops(drops []audit.Record) {
	for _, d := range drops {
		h.log.RecordCounted(d)
		h.logger.Warn("dropped late event records counted in the audit log", "rule", RuleVMEnded, "decision", "drop",
			"slot", d.Slot, "generation", d.Generation, "records", d.Fields().Run.Count)
	}
}

// takeAllDrops returns the drop records of every slot's late records
// the receiver dropped since the last ones (takeDrops).
func (r *Receiver) takeAllDrops() []audit.Record {
	h := r.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	var drops []audit.Record
	for slot, c := range r.late {
		if d, ok := c.takeDrops(slot, r.src.Sender); ok {
			drops = append(drops, d)
		}
	}
	return drops
}

// flushDrops writes the count of the receiver's dropped late records
// each every while it isn't zero, so a slot that doesn't end soon, or a
// receiver that runs on, still has its drops in the log within a
// minute (S09-13-event-senders, "Late records"). It returns once the
// receiver is Done.
func (r *Receiver) flushDrops(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			r.hub.writeDrops(r.takeAllDrops())
		}
	}
}
