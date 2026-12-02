package vm_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	vmdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/vmd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm/vmtest"
)

// checkRecord checks the one record with msg: the work VM, generation 1,
// rule and the OCSF status.
func checkRecord(t *testing.T, h *harness, msg, rule string, status int) {
	t.Helper()
	recs := h.audit.Find(msg)
	if len(recs) != 1 {
		t.Fatalf("%d records %q, want 1 (records %q)", len(recs), msg, h.audit.Messages())
	}
	f := recs[0].Fields()
	if recs[0].Slot != string(vm.SlotWork) || f.Generation != 1 || f.Rule != rule || recs[0].StatusID() != status {
		t.Errorf("%q: slot %s, generation %d, rule %s, status %d; want work, 1, %s, %d",
			msg, recs[0].Slot, f.Generation, f.Rule, recs[0].StatusID(), rule, status)
	}
}

const (
	statusSuccess = 1
	statusFailure = 2
)

// waitStopRecord waits for the stop record, which a run's end adds on
// another goroutine.
func waitStopRecord(t *testing.T, h *harness) {
	const msg = "vm stopped"
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(h.audit.Find(msg)) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no record %q (records %q)", msg, h.audit.Messages())
		}
		time.Sleep(time.Millisecond)
	}
}

// A start and a stop each have their records, in order, with the VM's
// generation (S09-11-audit). The first start makes the data disk first.
func TestAuditStartAndStopRecorded(t *testing.T) {
	h := newHarness(t)
	m := h.manager()
	startAndStop(t, h, m, vm.SlotWork)
	waitStopRecord(t, h)
	want := []string{"data disk made", "vm start", "vm running", "vm stop", "vm stopped"}
	if got := h.audit.Messages(); !slices.Equal(got, want) {
		t.Errorf("records = %q, want %q", got, want)
	}
	checkRecord(t, h, "vm start", string(vm.RuleStart), statusSuccess)
	checkRecord(t, h, "vm stopped", string(vm.RuleStop), statusSuccess)
	if r := h.audit.Find("vm start")[0].Fields().Resources; r == nil || r.CPUCount == 0 || r.MemoryMiB == 0 {
		t.Errorf("start record resources = %+v", r)
	}
	if !h.audit.Find("vm stopped")[0].Stop {
		t.Error("the stopped record isn't marked as a stop record")
	}
}

// A VM that stops without a stop request has a stop record that is a
// failure, with vm-stopped-unexpectedly.
func TestAuditUnexpectedStopRecorded(t *testing.T) {
	h := newHarness(t)
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	h.provider.Last().Publish(1, vmdv1.State_STATE_STOPPED, nil)
	waitStopped(t, m, vm.SlotWork)
	waitStopRecord(t, h)
	checkRecord(t, h, "vm stopped", string(vm.RuleStoppedUnexpectedly), statusFailure)
}

// The writer's refusal refuses a start before any step: no generation,
// no instance, and the refusal's rule logged (S09-11-audit, "Free space
// and failed writes").
func TestAuditRefusesStart(t *testing.T) {
	for _, rule := range []string{audit.RuleFreeSpace, audit.RuleWriteFailed} {
		t.Run(rule, func(t *testing.T) {
			h := newHarness(t)
			m := h.manager()
			h.audit.Refuse(rule, "the audit log can't take records")
			refusal(t, m.Start(t.Context(), vm.SlotWork), vm.Rule(rule))
			if n := len(h.provider.Instances()); n != 0 {
				t.Errorf("%d instances opened", n)
			}
			if s := m.Status(vm.SlotWork); s.Phase != vm.PhaseStopped || s.Generation != 0 {
				t.Errorf("status = %+v", s)
			}
			if !strings.Contains(h.logs.String(), `"rule":"`+rule+`"`) {
				t.Errorf("the refusal isn't logged with %s", rule)
			}
			if len(h.audit.Records()) != 0 {
				t.Errorf("records = %q", h.audit.Messages())
			}
		})
	}
}

// A start whose record can't be written never reaches the provider, and
// the slot can start again once records are written.
func TestAuditStartRecordNotWritten(t *testing.T) {
	h := newHarness(t)
	m := h.manager()
	h.audit.RefuseWrites(audit.RuleWriteFailed, "the record wasn't written")
	r := refusal(t, m.Start(t.Context(), vm.SlotWork), vm.Rule(audit.RuleWriteFailed))
	if r.Generation != 1 {
		t.Errorf("generation = %d, want the start's", r.Generation)
	}
	if n := len(h.provider.Instances()); n != 0 {
		t.Errorf("%d instances opened", n)
	}
	if s := m.Status(vm.SlotWork); s.Phase != vm.PhaseStopped {
		t.Errorf("phase = %s", s.Phase)
	}
	h.audit.RefuseWrites("", "")
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatalf("start after the writer recovered: %v", err)
	}
}

// The writer's forced stop closes the instance without a stop request,
// and the stop's records carry the writer's rule.
func TestAuditForceStop(t *testing.T) {
	h := newHarness(t)
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	inst := h.provider.Last()
	m.ForceStop(string(vm.SlotWork), audit.RuleWriteFailed)
	waitStopped(t, m, vm.SlotWork)
	if !inst.Closed() || len(inst.Stops()) != 0 {
		t.Errorf("closed %v, stops %v: want closed without a stop request", inst.Closed(), inst.Stops())
	}
	waitStopRecord(t, h)
	checkRecord(t, h, "vm stop", audit.RuleWriteFailed, statusSuccess)
	checkRecord(t, h, "vm stopped", audit.RuleWriteFailed, statusSuccess)
	if !strings.Contains(h.logs.String(), `"decision":"stop-vm"`) {
		t.Error("the forced stop isn't logged")
	}
	// A slot without a run is left as it is.
	m.ForceStop(string(vm.SlotIsolated), audit.RuleWriteFailed)
	m.ForceStop("nonsense", audit.RuleWriteFailed)
	if n := len(h.provider.Instances()); n != 1 {
		t.Errorf("%d instances", n)
	}
}

// ForceStopRun stops the slot's run only while it is the generation the
// event receiver named (S09-13-event-senders, "The margin"): a stop for
// another generation leaves the run as it is, and is logged with its
// rule.
func TestAuditForceStopRun(t *testing.T) {
	const cause = "event-budget-ignored"
	h := newHarness(t)
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	inst := h.provider.Last()
	generation := m.Status(vm.SlotWork).Generation
	m.ForceStopRun(string(vm.SlotWork), generation+1, cause)
	m.ForceStopRun(string(vm.SlotWork), generation-1, cause)
	if s := m.Status(vm.SlotWork); s.Phase != vm.PhaseRunning || inst.Closed() {
		t.Fatalf("phase %s, closed %v after a stop of another generation", s.Phase, inst.Closed())
	}
	if !strings.Contains(h.logs.String(), `"msg":"vm stop not needed","rule":"`+cause+`","decision":"none"`) {
		t.Errorf("the stop of another generation isn't logged:\n%s", h.logs.String())
	}
	m.ForceStopRun(string(vm.SlotWork), generation, cause)
	waitStopped(t, m, vm.SlotWork)
	if !inst.Closed() || len(inst.Stops()) != 0 {
		t.Errorf("closed %v, stops %v: want closed without a stop request", inst.Closed(), inst.Stops())
	}
	waitStopRecord(t, h)
	checkRecord(t, h, "vm stop", cause, statusSuccess)
	// A slot without a run is left as it is.
	m.ForceStopRun(string(vm.SlotIsolated), 1, cause)
	if n := len(h.provider.Instances()); n != 1 {
		t.Errorf("%d instances", n)
	}
}

// A provider can't pass on a rule of the audit writer's.
func TestAuditRuleFromProviderRefused(t *testing.T) {
	h := newHarness(t)
	h.provider.OnStart = func(_ context.Context, _ *vmtest.Instance, _ *vmdv1.StartRequest) error {
		return &vm.ProviderRefusal{Rule: audit.RuleWriteFailed}
	}
	m := h.manager()
	refusal(t, m.Start(t.Context(), vm.SlotWork), vm.RuleProviderFailed)
	waitStopRecord(t, h)
	checkRecord(t, h, "vm stopped", string(vm.RuleProviderFailed), statusFailure)
}

// A ForceStop that comes while the start has no run yet ends the start
// once the run is set: the VM never starts, and the start is refused
// with the writer's rule (SEC10-audit).
func TestAuditForceStopDuringBoot(t *testing.T) {
	h := newHarness(t)
	var m *vm.Manager
	h.provider.OnOpen = func(context.Context, vm.Slot) error {
		m.ForceStop(string(vm.SlotWork), audit.RuleWriteFailed)
		return nil
	}
	m = h.manager()
	refusal(t, m.Start(t.Context(), vm.SlotWork), vm.Rule(audit.RuleWriteFailed))
	waitStopped(t, m, vm.SlotWork)
	if inst := h.provider.Last(); !inst.Closed() || len(inst.Starts()) != 0 {
		t.Errorf("closed %v, starts %v: want closed and never started", inst.Closed(), inst.Starts())
	}
	waitStopRecord(t, h)
	checkRecord(t, h, "vm stopped", audit.RuleWriteFailed, statusFailure)
}

// heldStopAudit keeps every record, and holds the Record call of the
// first stop record until release is closed.
type heldStopAudit struct {
	*audittest.Recorder
	once    sync.Once
	held    chan struct{}
	release chan struct{}
}

func (a *heldStopAudit) Record(r audit.Record) {
	a.Recorder.Record(r)
	if r.Message() != "vm stopped" {
		return
	}
	a.once.Do(func() {
		close(a.held)
		<-a.release
	})
}

// A run's stop record is accepted before its slot reads stopped and its
// ended channel closes, so a start that follows the unexpected stop at
// once comes after it in the log. While the run ends, a stop is refused
// with vm-stopping and records nothing (I815).
func TestAuditStopRecordedBeforeSlotStopped(t *testing.T) {
	h := newHarness(t)
	held := &heldStopAudit{Recorder: h.audit, held: make(chan struct{}), release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(held.release) })
	t.Cleanup(release)
	h.cfg.Audit = held
	ended := make(chan (<-chan struct{}), 1)
	h.cfg.OnRunning = func(_ vm.Slot, _ uint64, e <-chan struct{}) { ended <- e }
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	runEnded := <-ended
	h.provider.Last().Publish(1, vmdv1.State_STATE_STOPPED, nil)
	select {
	case <-held.held:
	case <-time.After(5 * time.Second):
		t.Fatalf("no stop record (records %q)", h.audit.Messages())
	}
	if s := m.Status(vm.SlotWork); s.Phase == vm.PhaseStopped {
		t.Error("the slot reads stopped while its stop record is being accepted")
	}
	select {
	case <-runEnded:
		t.Error("the run's ended channel closed while its stop record is being accepted")
	default:
	}
	refusal(t, m.Stop(t.Context(), vm.SlotWork), vm.RuleStopping)
	if n := len(h.audit.Find("vm stop")); n != 0 {
		t.Errorf("%d vm stop records for a run that is ending", n)
	}
	release()
	waitStopped(t, m, vm.SlotWork)
	<-runEnded
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatalf("start after the stop: %v", err)
	}
	want := []string{"data disk made", "vm start", "vm running", "vm stopped", "vm start", "vm running"}
	if got := h.audit.Messages(); !slices.Equal(got, want) {
		t.Errorf("records = %q, want %q", got, want)
	}
}

// A start whose provider can't open an instance, after its start record
// is written, gets a failed stop record.
func TestAuditOpenFailedRecorded(t *testing.T) {
	h := newHarness(t)
	h.provider.OpenErr = errors.New("no wb-vmd")
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err == nil {
		t.Fatal("start accepted")
	}
	got := h.audit.Messages()
	if len(got) < 2 || !slices.Equal(got[len(got)-2:], []string{"vm start", "vm stopped"}) {
		t.Fatalf("records %q, want vm start, vm stopped last", got)
	}
	r := h.audit.Find("vm stopped")[0]
	if r.StatusID() != statusFailure || r.Fields().Rule == "" {
		t.Errorf("stopped record status %d, rule %q", r.StatusID(), r.Fields().Rule)
	}
}
