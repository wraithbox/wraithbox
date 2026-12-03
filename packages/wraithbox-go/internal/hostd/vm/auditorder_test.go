package vm_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	vmdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/vmd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm/vmtest"
)

// A start whose provider can't open an instance writes its failed stop
// record before the slot reads stopped, so a start that follows at once
// comes after it in the log (I983).
func TestAuditFailedStartRecordedBeforeSlotStopped(t *testing.T) {
	h := newHarness(t)
	held := &heldStopAudit{Recorder: h.audit, held: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(held.release) })
	t.Cleanup(release)
	h.cfg.Audit = held
	h.provider.OpenErr = errors.New("no wb-vmd")
	m := h.manager()
	failed := make(chan error, 1)
	go func() { failed <- m.Start(t.Context(), vm.SlotWork) }()
	select {
	case <-held.held:
	case <-time.After(5 * time.Second):
		t.Fatalf("no stop record (records %q)", h.audit.Messages())
	}
	if s := m.Status(vm.SlotWork); s.Phase != vm.PhaseStarting {
		t.Errorf("the slot reads %s while its stop record is being accepted, want starting", s.Phase)
	}
	release()
	if err := <-failed; err == nil {
		t.Fatal("start accepted without an instance")
	}
	h.provider.OpenErr = nil
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatalf("start after the failed start: %v", err)
	}
	want := []string{"data disk made", "vm start", "vm stopped", "vm start", "vm running"}
	if got := h.audit.Messages(); !slices.Equal(got, want) {
		t.Errorf("records = %q, want %q", got, want)
	}
}

// lockCheckAudit keeps every record. At each vm running and vm stop
// record it notes whether the manager's lock is held. At a vm stop
// record it has the VM stop by itself before it keeps the record: the
// moment where a record accepted outside the lock would land after the
// run's stop record.
type lockCheckAudit struct {
	*audittest.Recorder
	provider *vmtest.Provider
	m        *vm.Manager

	mu      sync.Mutex
	locked  []bool
	running []bool
}

func (a *lockCheckAudit) Record(r audit.Record) {
	if r.Message() == "vm running" {
		locked := vm.Locked(a.m)
		a.mu.Lock()
		a.running = append(a.running, locked)
		a.mu.Unlock()
	}
	if r.Message() == "vm stop" {
		locked := vm.Locked(a.m)
		a.mu.Lock()
		a.locked = append(a.locked, locked)
		a.mu.Unlock()
		a.provider.Last().Publish(r.Fields().Generation, vmdv1.State_STATE_STOPPED, nil)
	}
	a.Recorder.Record(r)
}

func (a *lockCheckAudit) stops() []bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.locked)
}

func (a *lockCheckAudit) runs() []bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.running)
}

// stopAndRestart starts slot's VM under a lockCheckAudit, stops it with
// stop, waits for the slot to read stopped and starts it again.
func stopAndRestart(t *testing.T, slot vm.Slot, stop func(*testing.T, *vm.Manager, *fakeNetwork)) (*harness, *lockCheckAudit) {
	t.Helper()
	h := lendHarness(t)
	network := &fakeNetwork{}
	h.cfg.Network = network
	a := &lockCheckAudit{Recorder: h.audit, provider: h.provider}
	h.cfg.Audit = a
	m := h.manager()
	a.m = m
	if err := m.Start(t.Context(), slot); err != nil {
		t.Fatal(err)
	}
	stop(t, m, network)
	waitStopped(t, m, slot)
	if err := m.Start(t.Context(), slot); err != nil {
		t.Fatalf("start after the stop: %v", err)
	}
	return h, a
}

// Each way a run is stopped accepts its vm stop record while it holds
// the manager's lock, in the decision that moves the slot to stopping.
// A VM that stops by itself just then can't put its stop record, or the
// next run's start record, before the vm stop record. The vm running
// record is accepted under the lock too, with the move to running, so a
// stop can't put its vm stop record before it (I983).
func TestAuditStopAcceptedWithTheDecision(t *testing.T) {
	cases := []struct {
		name string
		slot vm.Slot
		stop func(t *testing.T, m *vm.Manager, n *fakeNetwork)
	}{
		{"stop", vm.SlotWork, func(t *testing.T, m *vm.Manager, _ *fakeNetwork) {
			if err := m.Stop(t.Context(), vm.SlotWork); err != nil {
				t.Fatal(err)
			}
		}},
		{"force-stop", vm.SlotWork, func(_ *testing.T, m *vm.Manager, _ *fakeNetwork) {
			m.ForceStop(string(vm.SlotWork), audit.RuleWriteFailed)
		}},
		{"force-stop-run", vm.SlotWork, func(_ *testing.T, m *vm.Manager, _ *fakeNetwork) {
			m.ForceStopRun(string(vm.SlotWork), 1, audit.RuleWriteFailed)
		}},
		{"netd-exited", vm.SlotWork, func(t *testing.T, _ *vm.Manager, n *fakeNetwork) {
			n.last(t).exit()
		}},
		{"lend", vm.SlotIsolated, func(t *testing.T, m *vm.Manager, _ *fakeNetwork) {
			lend(t, m).Return()
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, a := stopAndRestart(t, c.slot, c.stop)
			if got := a.stops(); !slices.Equal(got, []bool{true}) {
				t.Errorf("vm stop records accepted with the lock held: %v, want [true]", got)
			}
			if got := a.runs(); !slices.Equal(got, []bool{true, true}) {
				t.Errorf("vm running records accepted with the lock held: %v, want [true true]", got)
			}
			want := []string{"data disk made", "vm start", "vm running", "vm stop", "vm stopped", "vm start", "vm running"}
			if got := h.audit.Messages(); !slices.Equal(got, want) {
				t.Errorf("records = %q, want %q", got, want)
			}
		})
	}
}
