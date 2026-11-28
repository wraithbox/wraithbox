// Package events is wb-hostd's end of the event channel: it reads the
// records wb-netd and wb-proxyd send, checks them, writes them to the
// audit log, and tells the senders when a VM is over an audit budget
// (S04-08-records-and-bounds, "Event records"; S09-11-audit, "Budgets";
// SEC10-audit).
//
// Each sender has its own channel, an internal/platform/fdchan socket of
// records up to eventchan.MaxRecord bytes. A record that fdchan refuses,
// that doesn't decode or breaks a bound, that names a VM the sender may
// not name, that skips or repeats a sequence number, or that carries a
// descriptor is a crash of the sender: the receiver logs it with its
// rule, ends the sender through its Ender and reads no more. The guest
// can shape what a sender reports, so every record is treated as
// adversarial.
//
// A sender is held back while the audit writer holds its cap of
// records, never dropped (S04-08-records-and-bounds, "Host work the
// guest can cause"; SEC13-bounded-resources). The receiver stops
// reading its channel, the sender's writes then fail, and it refuses
// new work with event-channel-blocked. Once the sender's stop begins,
// the receiver reads a bounded allowance past the hold, so the stop
// record gets the runs the sender flushes.
//
// A sender that ignores its budget notices isn't held: the receiver
// counts each sender's records of a VM while the VM is over a budget,
// and once one sender's count passes the margin it stops that VM with
// event-budget-ignored (margin.go). So one VM's sender never holds
// wb-proxyd's channel, which every VM shares (T14-shared-proxyd).
package events

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// The receiver's rules. A refusal of fdchan ends the sender with
// fdchan's own rule.
const (
	// RuleRecordInvalid: a record broke the contract of
	// proto/wraithbox/audit/v1, or carried a descriptor.
	RuleRecordInvalid = "event-record-invalid"
	// RuleChannelFailed: reading the channel failed with an error that is
	// neither a refusal nor the sender's exit.
	RuleChannelFailed = "event-channel-failed"
	// RuleQueueFull: the receiver stopped reading while the audit
	// writer's queue is at its cap.
	RuleQueueFull = "event-queue-full"
	// RuleBudgetIgnored: one sender's records of a VM passed the margin
	// while the VM is over a budget, so the sender ignored the notice,
	// and wb-hostd stopped the VM.
	RuleBudgetIgnored = "event-budget-ignored"
	// RuleStopAllowance: the receiver read past its hold for a sender
	// whose stop began, up to stopAllowance records.
	RuleStopAllowance = "event-stop-allowance"
	// RuleVMEnded: wb-proxyd sent a record of a VM whose events ended
	// (Hub.End). It is written as its own record, up to the stop
	// allowance per end, and dropped past it.
	RuleVMEnded = "event-vm-ended"
)

// maxOpenRuns bounds the open runs the hub holds for one VM's stop
// record. A run past it is written as its own record.
const maxOpenRuns = 64

// Log is the audit writer.
type Log interface {
	Record(r audit.Record)
	Budget(slot string) audit.Budget
	// Room is closed while the writer's queue is below its cap.
	Room() <-chan struct{}
	// ForceStop stops slot's VM at once, without waiting for it, for a
	// sender of the VM past the margin (audit.Writer.ForceStop).
	ForceStop(slot, cause string)
}

// Ender ends a sender process: wb-hostd's restart rules decide what
// follows (M3.11c, #480).
type Ender interface {
	End(rule string)
}

// Source is a sender: wb-netd of one VM, or wb-proxyd, which serves both.
type Source struct {
	Sender string
	// VM is wb-netd's VM, and nil for wb-proxyd.
	VM *eventchan.VM
}

// Netd is the source of the wb-netd of vm.
func Netd(vm eventchan.VM) Source { return Source{Sender: "wb-netd", VM: &vm} }

// Proxyd is the source of wb-proxyd.
func Proxyd() Source { return Source{Sender: "wb-proxyd"} }

// serves reports whether src takes notices for vm.
func (s Source) serves(vm eventchan.VM) bool { return s.VM == nil || *s.VM == vm }

// Hub holds the VMs that run and the receivers of their senders.
type Hub struct {
	log    Log
	logger *slog.Logger
	// allowance is stopAllowance, and margin the margins of margin.go,
	// both smaller in tests.
	allowance int
	margin    margin

	mu       sync.Mutex
	live     map[eventchan.VM]bool
	openRuns map[eventchan.VM][]audit.OpenRun
	// ended is the highest generation of each slot whose events ended.
	ended     map[auditv1.Slot]uint64
	receivers map[*Receiver]bool
}

// NewHub returns a hub that writes to log, and stops a VM through it.
func NewHub(log Log, logger *slog.Logger) *Hub {
	return &Hub{
		log: log, logger: logger, allowance: stopAllowance, margin: defaultMargin,
		live: map[eventchan.VM]bool{}, openRuns: map[eventchan.VM][]audit.OpenRun{},
		ended: map[auditv1.Slot]uint64{}, receivers: map[*Receiver]bool{},
	}
}

// Begin marks vm as running, so wb-proxyd may name it.
func (h *Hub) Begin(vm eventchan.VM) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.live[vm] = true
}

// End marks vm as stopped and returns the runs its senders sent as
// open, for its stop record (S09-11-audit, "Runs with a count"). It
// forgets the notices sent for vm and its senders' margin counts. The
// caller first waits for the VM's wb-netd receiver to be Done, and for
// wb-proxyd's open runs of the VM. An open run that arrives after End
// is written as its own record. A record wb-proxyd sends of vm after
// End is late, not a crash of wb-proxyd (margin.go, writeLate).
func (h *Hub) End(vm eventchan.VM) []audit.OpenRun {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.live, vm)
	h.ended[vm.Slot] = max(h.ended[vm.Slot], vm.Generation)
	runs := h.openRuns[vm]
	delete(h.openRuns, vm)
	for r := range h.receivers {
		delete(r.sent, vm)
		delete(r.overruns, vm)
	}
	return runs
}

func (h *Hub) isLive(vm eventchan.VM) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live[vm]
}

// hasRun reports whether vm runs, or ran and its events ended: the VMs
// wb-proxyd may name (S07-21-vm-end, "When `wb-proxyd` may name a
// generation"). Generations of a slot only grow, so a generation at or
// below the last that ended has ended too.
func (h *Hub) hasRun(vm eventchan.VM) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live[vm] || vm.Generation <= h.ended[vm.Slot]
}

func (h *Hub) endedOf(slot auditv1.Slot) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.ended[slot]
}

// Receiver reads one sender's channel.
type Receiver struct {
	hub  *Hub
	conn Conn
	src  Source
	end  Ender
	last uint64
	done chan struct{}
	// gone is closed once the sender has exited, see SenderGone, and
	// stopping once its stop began, see Stopping.
	gone     chan struct{}
	goneOnce sync.Once
	stopping chan struct{}
	stopOnce sync.Once
	// spent is the records read since the sender's stop began, against
	// stopAllowance. The loop's own, as are the log limits and late.
	spent                      int
	queueLog, lateLog, dropLog holdLog
	// late counts the records of ended VMs, by slot (writeLate).
	late map[auditv1.Slot]*lateCount

	// sent is the last notice sent for each VM, and overruns the
	// sender's count of each VM's records while the VM is over a
	// budget (margin.go). Both are guarded by hub.mu.
	sent     map[eventchan.VM]audit.Budget
	overruns map[eventchan.VM]*overrun
}

// Attach starts a receiver of src on conn. end ends the sender when a
// record is refused.
func (h *Hub) Attach(conn Conn, src Source, end Ender) *Receiver {
	r := &Receiver{
		hub: h, conn: conn, src: src, end: end, done: make(chan struct{}),
		gone: make(chan struct{}), stopping: make(chan struct{}),
		late: map[auditv1.Slot]*lateCount{},
		sent: map[eventchan.VM]audit.Budget{}, overruns: map[eventchan.VM]*overrun{},
	}
	h.mu.Lock()
	h.receivers[r] = true
	h.mu.Unlock()
	go r.loop()
	return r
}

// Done is closed once the receiver stops: the sender closed its end, or
// a record ended it.
func (r *Receiver) Done() <-chan struct{} { return r.done }

func (r *Receiver) loop() {
	defer close(r.done)
	defer r.detach()
	for {
		r.holdQueue()
		if r.isGone() {
			r.drain()
			return
		}
		m, err := r.conn.Recv()
		if errors.Is(err, os.ErrDeadlineExceeded) && r.isGone() {
			r.drain()
			return
		}
		if err != nil {
			r.failed(err)
			return
		}
		if r.isStopping() {
			r.spent++
		}
		if !r.accept(m) {
			return
		}
	}
}

func (r *Receiver) detach() {
	_ = r.conn.Close()
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	delete(r.hub.receivers, r)
}

// failed handles an error of Recv: the sender's exit, or a refusal that
// ends it.
func (r *Receiver) failed(err error) {
	var ref *fdchan.Refusal
	switch {
	case errors.Is(err, io.EOF):
		r.hub.logger.Info("event channel closed by its sender", "sender", r.src.Sender, "records", r.last)
	case errors.As(err, &ref):
		r.endSender(string(ref.Rule), err.Error())
	default:
		r.endSender(RuleChannelFailed, err.Error())
	}
}

func (r *Receiver) endSender(rule, reason string) {
	r.hub.logger.Error("event sender ended", "rule", rule, "decision", "end-sender",
		"sender", r.src.Sender, "after_sequence", r.last, "reason", reason)
	r.end.End(rule)
}

// accept checks one message and writes its record. It reports whether
// the receiver reads on.
func (r *Receiver) accept(m *fdchan.Message) bool {
	if m.File != nil {
		_ = m.Close()
		r.endSender(RuleRecordInvalid, "a record carries a descriptor")
		return false
	}
	rec, vm, bad := check(m.Record, r.src, r.last, r.hub.hasRun)
	if bad != nil {
		r.endSender(RuleRecordInvalid, bad.reason)
		return false
	}
	r.last = rec.GetSequence()
	from := audit.From{
		Slot: eventchan.SlotName(vm.Slot), Generation: vm.Generation, Sender: r.src.Sender, Sequence: rec.GetSequence(),
	}
	// check lets wb-proxyd name a VM whose events ended, and such a
	// record is late. wb-netd names its own VM only, and its receiver
	// is Done before its VM's End.
	if r.src.VM == nil && !r.hub.isLive(vm) {
		r.writeLate(from, vm, rec)
		return true
	}
	r.write(from, vm, rec)
	r.countOverrun(vm, r.hub.notify(vm, from.Slot), len(m.Record))
	return true
}

// write writes one checked record to the audit log.
func (r *Receiver) write(from audit.From, vm eventchan.VM, rec *auditv1.EventRecord) {
	if run := rec.GetRun(); run != nil {
		r.writeRun(from, vm, run)
		return
	}
	r.hub.log.Record(audit.EventFromChannel(from, channelEvent(rec.GetEvent())))
}

// writeRun writes a run, or holds an open one for the VM's stop record.
func (r *Receiver) writeRun(from audit.From, vm eventchan.VM, run *auditv1.Run) {
	if run.GetOpen() {
		h := r.hub
		h.mu.Lock()
		held := h.live[vm] && len(h.openRuns[vm]) < maxOpenRuns
		if held {
			h.openRuns[vm] = append(h.openRuns[vm], audit.OpenRun{
				Sender: from.Sender, ClassUID: int(run.GetClass()), Decision: run.GetDecision(), Rule: run.GetRule(),
				Count: run.GetCount(), WindowSeconds: run.GetWindowSeconds(),
			})
		}
		h.mu.Unlock()
		if held {
			return
		}
	}
	r.hub.log.Record(audit.RunFromChannel(from, audit.ChannelRun{
		ClassUID: int(run.GetClass()), Decision: run.GetDecision(), Rule: run.GetRule(),
		Count: run.GetCount(), WindowSeconds: run.GetWindowSeconds(), Open: run.GetOpen(),
	}))
}

func channelEvent(e *auditv1.Event) audit.ChannelEvent {
	l := e.GetGuestLabel()
	return audit.ChannelEvent{
		ClassUID: int(e.GetClass()), Decision: e.GetDecision(), Rule: e.GetRule(),
		Host: e.GetDestinationHost(), Port: e.GetDestinationPort(),
		Method: e.GetHttpMethod(), Path: e.GetHttpPath(), BytesIn: e.GetBytesIn(), BytesOut: e.GetBytesOut(),
		Label: audit.GuestLabel{Project: l.GetProject(), Session: l.GetSession(), User: l.GetUser(), Program: l.GetProgram()},
	}
}

// notify sends each sender of vm a BudgetNotice when vm is over a budget
// and the sender hasn't had this one yet (S09-11-audit, "Budgets"). A
// send that fails is logged and tried again with the next record. It
// returns the VM's budget.
func (h *Hub) notify(vm eventchan.VM, slot string) audit.Budget {
	b := h.log.Budget(slot)
	if b.Rule == "" {
		return b
	}
	msg := &auditv1.BudgetNotice{Vm: &auditv1.VM{Slot: vm.Slot, Generation: vm.Generation}, UntilUnix: b.Until.Unix()}
	msg.Rule = auditv1.BudgetRule_BUDGET_RULE_EVENTS_PER_MINUTE
	if b.Rule == audit.RuleBytes {
		msg.Rule = auditv1.BudgetRule_BUDGET_RULE_BYTES_PER_DAY
	}
	data, err := proto.Marshal(msg)
	if err != nil {
		h.logger.Error("budget notice not sent", "rule", b.Rule, "decision", "skip", "error", err.Error())
		return b
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for r := range h.receivers {
		last := r.sent[vm]
		if !r.src.serves(vm) || last.Rule == b.Rule && last.Until.Equal(b.Until) {
			continue
		}
		if err := r.conn.Send(data, nil); err != nil {
			h.logger.Warn("budget notice not sent, retried with the next record", "rule", b.Rule, "decision", "retry",
				"sender", r.src.Sender, "vm", vm.String(), "error", err.Error())
			continue
		}
		r.sent[vm] = b
		h.logger.Info("budget notice sent", "rule", b.Rule, "decision", "refuse-new-work",
			"sender", r.src.Sender, "vm", vm.String(), "until", b.Until.UTC().Format(time.RFC3339),
			"events_this_minute", b.EventsThisMinute, "bytes_today", b.BytesToday)
	}
	return b
}
