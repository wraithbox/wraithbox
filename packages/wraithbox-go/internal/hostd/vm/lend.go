package vm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
)

// AdminConnection is an open `wb vm admin` connection to a VM, as the
// Config.AdminConnections hook lists it (S15-05-admin-path).
type AdminConnection struct {
	ID string
	// PID is the process ID of the connection's wb.
	PID int
}

// LendCase is the case of S06-07-slot-admission, "Lending the isolated
// slot", that allowed a lend. Each lend and return is logged with it.
type LendCase string

// The cases of a lend.
const (
	// LendIsolatedStopped: the isolated VM wasn't running. The lend
	// starts and stops nothing.
	LendIsolatedStopped LendCase = "isolated-stopped"
	// LendIsolatedIdle: the isolated VM ran with no session, debug shell
	// or admin connection. The lend stopped it cold.
	LendIsolatedIdle LendCase = "isolated-idle"
	// LendIsolatedStopping: the isolated VM was already stopping, or its
	// run already ending. The lend waited for it to stop.
	LendIsolatedStopping LendCase = "isolated-stopping"
)

// Lease is a lend of the isolated VM's slot to a maintenance VM. It
// holds the slot until Return. The caller calls Return only once the
// maintenance VM's instance is closed, after StartFailed too: the lease
// holds no handle on that VM, and a Return while it still runs lets an
// isolated start run next to it (NFR05-two-macos-vms). A lease is held in
// memory only, so a new wb-hostd has none: the maintenance VM's wb-vmd
// ended with the old wb-hostd's lifeline, and the slot is free again
// (S06-07-slot-admission, "The lent slot is reserved").
type Lease struct {
	m     *Manager
	owner string
	cause LendCase
	since time.Time
	once  sync.Once
}

// Owner is the maintenance VM that holds the slot, such as "image build
// 7".
func (l *Lease) Owner() string { return l.owner }

// Case is the case that allowed the lend.
func (l *Lease) Case() LendCase { return l.cause }

// Lend lends the isolated VM's slot to the maintenance VM owner, a short
// text for refusals such as "image build 7" (S06-07-slot-admission,
// "Lending the isolated slot"). Only the isolated slot is ever lent, and
// nothing here touches the work VM ("The work VM is never moved").
//
// It is refused with maintenance-vm-running while another lease holds
// the slot, and with maintenance-vm-sessions while the isolated VM has a
// session that is starting, running, paused or ending, a debug shell
// included, or an open `wb vm admin` connection. A VM that is starting
// is refused with vm-starting. Without the Sessions or the
// AdminConnections hook it is refused with slot-lend-unchecked: a lend
// goes ahead only once both said the VM is free.
//
// The lend begins under the manager's lock, before any stop, and from
// then every start of the isolated VM is refused with vm-slot-lent ("The
// lent slot is reserved"). A running isolated VM is stopped cold: no call
// saves a VM's state before V1-M6-release-gate, and a cold stop of a VM
// with no session loses no work. Lend returns once the isolated VM is
// stopped, and the isolated VM isn't started again at Return ("The
// return"). A caller that goes away while Lend waits for a VM that was
// already stopping gets ctx's error, and the lease is returned.
//
// SEC08-proj-isolation: a lend moves a slot, never a VM's disks or
// identity. The lease carries no bundle, MAC address or generation of
// the isolated VM.
func (m *Manager) Lend(ctx context.Context, owner string) (*Lease, error) {
	if owner == "" {
		return nil, errors.New("vm: a lend needs the name of its maintenance VM")
	}
	owner = BoundText(owner)
	if r := m.checkRequest(SlotIsolated); r != nil {
		return nil, m.refuse(ctx, "lend", r)
	}
	if m.cfg.Sessions == nil || m.cfg.AdminConnections == nil {
		// Fail closed: without a hook the manager can't tell that the
		// isolated VM is free (S06-07-slot-admission, "Lending the isolated
		// slot").
		return nil, m.refuse(ctx, "lend", &Refusal{
			Rule: RuleLendUnchecked, Slot: SlotIsolated, Owner: owner,
			Message: fmt.Sprintf("can't start %s: wb-hostd can't list the isolated VM's sessions and admin connections, so it doesn't lend the VM's slot", owner),
		})
	}
	l := &Lease{m: m, owner: owner, since: time.Now()}
	stop, ended, ref := m.beginLend(l)
	if ref != nil {
		return nil, m.refuse(ctx, "lend", ref)
	}
	m.log.LogAttrs(ctx, slog.LevelInfo, "slot lend",
		slog.String("decision", "accept"), slog.String("rule", string(RuleSlotLend)),
		slog.String("slot", string(SlotIsolated)), slog.String("owner", owner), slog.String("case", string(l.cause)))
	if stop != nil {
		// A caller that goes away doesn't leave the VM half stopped, as
		// in Stop. The deadlines bound each step.
		m.stopRun(context.WithoutCancel(ctx), stop, stop.generation)
	}
	if ended == nil {
		return l, nil
	}
	select {
	case <-ended:
		return l, nil
	case <-ctx.Done():
		l.Return()
		return nil, ctx.Err()
	}
}

// beginLend takes the isolated slot for l. It returns the run to stop
// cold, with its stop record accepted, or the channel of a run that is already ending, or neither when
// the VM is stopped.
func (m *Manager) beginLend(l *Lease) (*run, <-chan struct{}, *Refusal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.slots[SlotIsolated]
	if rec.lease != nil {
		return nil, nil, maintenanceRunningRefusal(rec, l.owner)
	}
	if r := m.inUseLocked(rec, l.owner); r != nil {
		return nil, nil, r
	}
	switch rec.phase {
	case PhaseStopped:
		l.cause = LendIsolatedStopped
		rec.lease = l
		return nil, nil, nil
	case PhaseStarting:
		return nil, nil, &Refusal{
			Rule: RuleStarting, Slot: SlotIsolated, Phase: rec.phase, Generation: rec.generation, Owner: l.owner,
			Message: fmt.Sprintf("can't start %s: the isolated VM is starting, and its slot is lent only once it runs idle or is stopped. Try again once it runs", l.owner),
		}
	case PhaseStopping:
		l.cause = LendIsolatedStopping
		rec.lease = l
		return nil, rec.run.ended, nil
	case PhaseRunning:
	}
	if rec.run.finishing {
		l.cause = LendIsolatedStopping
		rec.lease = l
		return nil, rec.run.ended, nil
	}
	if r := checkGeneration(SlotIsolated, rec.generation); r != nil {
		r.Phase = rec.phase
		return nil, nil, r
	}
	l.cause = LendIsolatedIdle
	rec.lease = l
	rec.phase = PhaseStopping
	// The run's stop record names the lend, as forceLocked's names its
	// cause.
	rec.run.rule = RuleSlotLend
	// The stop record is accepted under m.mu, as in beginStop: the VM may
	// stop by itself once the lock is free, and its stop record must come
	// after this one (I983).
	m.cfg.Audit.Record(audit.VMStopping(string(SlotIsolated), rec.generation, string(RuleSlotLend), "slot lent to "+l.owner))
	return rec.run, nil, nil
}

// inUseLocked refuses the lend while the isolated VM has a live session,
// a debug shell or an open admin connection. Callers hold m.mu, so the
// hooks' answer and the move to stopping are one decision: session
// admission registers a session before it reads the VM's phase, so a
// session is either listed here or reads stopping and is refused
// (S06-07-slot-admission, "Lending the isolated slot").
func (m *Manager) inUseLocked(rec *slotRecord, owner string) *Refusal {
	sessions := m.cfg.Sessions(SlotIsolated)
	admin := m.cfg.AdminConnections(SlotIsolated)
	if len(sessions) == 0 && len(admin) == 0 {
		return nil
	}
	return maintenanceSessionsRefusal(rec, owner, sessions, admin)
}

// Return ends the lease, and the isolated VM's slot is free again. Call
// it only once the maintenance VM's instance is closed, after StartFailed
// too. The isolated VM isn't started: one stopped cold stays stopped
// until its next session starts it (S06-07-slot-admission, "The return").
// A second Return does nothing.
func (l *Lease) Return() {
	l.once.Do(func() {
		m := l.m
		m.mu.Lock()
		rec := m.slots[SlotIsolated]
		if rec.lease == l {
			rec.lease = nil
		}
		m.mu.Unlock()
		m.log.LogAttrs(context.Background(), slog.LevelInfo, "slot return",
			slog.String("decision", "accept"), slog.String("rule", string(RuleSlotReturn)),
			slog.String("slot", string(SlotIsolated)), slog.String("owner", l.owner), slog.String("case", string(l.cause)),
			slog.Duration("held", time.Since(l.since)))
	})
}

// StartFailed turns the error of the maintenance VM's start into a
// refusal, logged with its rule. A start that failed on the framework's
// limit of running VMs is refused with vm-limit-other-software, as a
// session VM's is (S06-07-slot-admission, "Other software").
func (l *Lease) StartFailed(ctx context.Context, err error) error {
	m := l.m
	if err == nil {
		err = errors.New("the start failed without an error")
	}
	ref := providerRefusal(SlotIsolated, 0, "start", err)
	ref.Owner = l.owner
	ref.Message = fmt.Sprintf("the VM of %s failed to start: %s", l.owner, BoundText(err.Error()))
	if ref.VMError.GetCode() == vzErrorVirtualMachineLimitExceeded {
		m.mu.Lock()
		running := m.runningLocked("")
		m.mu.Unlock()
		ref = limitRefusal(ref, running, "the VM of "+l.owner)
	}
	return m.refuse(ctx, "maintenance-start", ref)
}

// slotLentRefusal refuses a start of the isolated VM while l holds its
// slot (S06-07-slot-admission, "The lent slot is reserved"). A session
// isn't queued.
func slotLentRefusal(rec *slotRecord, l *Lease) *Refusal {
	return &Refusal{
		Rule: RuleSlotLent, Slot: SlotIsolated, Phase: rec.phase, Generation: rec.generation, Owner: l.owner,
		Message: fmt.Sprintf("can't start the isolated VM: %s holds its slot. The start works once %s ends, so try again then", l.owner, l.owner),
	}
}

// maintenanceRunningRefusal refuses a second maintenance VM while one
// holds the slot. A build takes about 7 minutes (X17-image-build).
func maintenanceRunningRefusal(rec *slotRecord, owner string) *Refusal {
	holder := rec.lease.owner
	return &Refusal{
		Rule: RuleMaintenanceRunning, Slot: SlotIsolated, Phase: rec.phase, Generation: rec.generation, Owner: holder,
		Message: fmt.Sprintf("can't start %s: %s holds the isolated VM's slot, and one maintenance VM runs at a time. A build takes about 7 minutes, so try again once %s ends",
			owner, holder, holder),
	}
}

// maintenanceSessionsRefusal names each live session of the isolated VM
// with its state, the process ID of its wb and how it ends, as the
// refusal of `wb vm stop` does, and each open admin connection
// (S06-07-slot-admission, "Refusals").
func maintenanceSessionsRefusal(rec *slotRecord, owner string, sessions []Session, admin []AdminConnection) *Refusal {
	parts := make([]string, 0, len(sessions)+len(admin))
	for _, s := range sessions {
		parts = append(parts, fmt.Sprintf("session %s is %s (wb process %d): %s", s.ID, s.State, s.PID, s.HowItEnds()))
	}
	for _, a := range admin {
		parts = append(parts, fmt.Sprintf("wb vm admin connection %s is open (wb process %d): close it", a.ID, a.PID))
	}
	return &Refusal{
		Rule: RuleMaintenanceSessions, Slot: SlotIsolated, Phase: rec.phase, Generation: rec.generation,
		Sessions: append([]Session(nil), sessions...), Admin: append([]AdminConnection(nil), admin...),
		Message: fmt.Sprintf("can't start %s: it borrows the isolated VM's slot, and the isolated VM is in use: %s. wb sessions lists the sessions",
			owner, strings.Join(parts, "; ")),
	}
}
