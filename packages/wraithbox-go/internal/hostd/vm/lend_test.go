package vm_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	vmdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/vmd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/startup"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm/vmtest"
)

const build = "image build 7"

// lendHarness is a harness whose Sessions and AdminConnections hooks
// are set and list none: Lend refuses without them.
func lendHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.cfg.Sessions = func(vm.Slot) []vm.Session { return nil }
	h.cfg.AdminConnections = func(vm.Slot) []vm.AdminConnection { return nil }
	return h
}

// lend lends the isolated slot to build, and fails the test on a
// refusal.
func lend(t *testing.T, m *vm.Manager) *vm.Lease {
	t.Helper()
	l, err := m.Lend(t.Context(), build)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// instances lists the provider's instances of slot.
func instances(p *vmtest.Provider, slot vm.Slot) []*vmtest.Instance {
	var out []*vmtest.Instance
	for _, i := range p.Instances() {
		if i.Slot() == slot {
			out = append(out, i)
		}
	}
	return out
}

// A lend with the isolated VM stopped starts nothing and stops nothing,
// and the lend and its return are logged with the case that allowed it
// (S06-07-slot-admission, "Lending the isolated slot", "The return").
func TestC11LendWithIsolatedStopped(t *testing.T) {
	h := lendHarness(t)
	m := h.manager()
	l := lend(t, m)
	if l.Case() != vm.LendIsolatedStopped || l.Owner() != build {
		t.Errorf("lease = %s for %q", l.Case(), l.Owner())
	}
	if n := len(h.provider.Instances()); n != 0 {
		t.Errorf("%d instances opened, want none", n)
	}
	l.Return()
	l.Return()
	if n := len(h.provider.Instances()); n != 0 {
		t.Errorf("%d instances opened after the return, want none", n)
	}
	logs := h.logs.String()
	for _, want := range []string{
		`"rule":"slot-lend"`, `"rule":"slot-return"`, `"case":"isolated-stopped"`, `"owner":"image build 7"`,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("the log doesn't hold %s:\n%s", want, logs)
		}
	}
	if n := strings.Count(logs, `"rule":"slot-return"`); n != 1 {
		t.Errorf("%d returns logged, want 1", n)
	}
}

// startBoth starts the work VM and the isolated VM.
func startBoth(t *testing.T, m *vm.Manager) {
	t.Helper()
	for _, s := range vm.Slots() {
		if err := m.Start(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
}

// endedOnce waits for the one end OnEnded sends to ends, and checks no
// second end follows. OnEnded is called after the run's ended channel
// closes (Config.OnEnded), so Lend can return before it is called.
func endedOnce(t *testing.T, ends <-chan vm.End) vm.End {
	t.Helper()
	var end vm.End
	select {
	case end = <-ends:
	case <-time.After(5 * time.Second):
		t.Fatal("the isolated VM's run didn't end")
	}
	select {
	case <-ends:
		t.Error("the isolated VM's run ended twice")
	case <-time.After(50 * time.Millisecond):
	}
	return end
}

// A lend with the isolated VM running and no session stops it cold
// before Lend returns, and records the stop with slot-lend
// (S06-07-slot-admission, "Lending the isolated slot").
func TestC11LendStopsIdleIsolatedCold(t *testing.T) {
	h := lendHarness(t)
	ends := make(chan vm.End, 4)
	h.cfg.OnEnded = func(slot vm.Slot, _ uint64, end vm.End) {
		if slot == vm.SlotIsolated {
			ends <- end
		}
	}
	m := h.manager()
	startBoth(t, m)
	l := lend(t, m)
	defer l.Return()
	if l.Case() != vm.LendIsolatedIdle {
		t.Errorf("case = %s", l.Case())
	}
	if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseStopped {
		t.Fatalf("the isolated VM is %s when Lend returned, want stopped", s.Phase)
	}
	isolated := instances(h.provider, vm.SlotIsolated)
	if len(isolated) != 1 || !isolated[0].Closed() || len(isolated[0].Stops()) == 0 {
		t.Errorf("the isolated VM's instance wasn't stopped and closed")
	}
	if !endedOnce(t, ends).Cold {
		t.Error("the isolated VM's run didn't end cold")
	}
	stopping := h.audit.Find("vm stop")
	if len(stopping) != 1 || stopping[0].Fields().Rule != string(vm.RuleSlotLend) {
		t.Errorf("stop records = %v, want one with slot-lend", stopping)
	}
	var isolatedStopped []string
	for _, rec := range h.audit.Find("vm stopped") {
		if rec.Slot == string(vm.SlotIsolated) {
			isolatedStopped = append(isolatedStopped, rec.Fields().Rule)
		}
	}
	if len(isolatedStopped) != 1 || isolatedStopped[0] != string(vm.RuleSlotLend) {
		t.Errorf("the isolated VM's stopped records have rules %v, want one slot-lend", isolatedStopped)
	}
}

// An isolated VM the lend stopped cold stays stopped after Return, and
// the work VM is never touched (S06-07-slot-admission, "The return",
// "The work VM is never moved").
func TestC11LendReturnLeavesIsolatedStopped(t *testing.T) {
	h := lendHarness(t)
	m := h.manager()
	startBoth(t, m)
	lend(t, m).Return()
	if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseStopped {
		t.Errorf("the isolated VM is %s after the return, want it left stopped", s.Phase)
	}
	if n := len(instances(h.provider, vm.SlotIsolated)); n != 1 {
		t.Errorf("%d isolated instances after the return, want 1", n)
	}
	work := instances(h.provider, vm.SlotWork)
	if s := m.Status(vm.SlotWork); s.Phase != vm.PhaseRunning || len(work[0].Stops()) != 0 {
		t.Errorf("the work VM is %s with %d stops, want it left running", s.Phase, len(work[0].Stops()))
	}
}

// A lend while the isolated VM has a session, a debug shell or an open
// admin connection is refused with maintenance-vm-sessions, which lists
// each, and the VM is left running (S06-07-slot-admission, "Refusals").
func TestC11LendRefusedWithSessions(t *testing.T) {
	h := lendHarness(t)
	h.cfg.Sessions = func(slot vm.Slot) []vm.Session {
		if slot != vm.SlotIsolated {
			return nil
		}
		return []vm.Session{
			{ID: "s-1", State: vm.SessionRunning, PID: 4242},
			{ID: "shell-2", State: vm.SessionStarting, PID: 4343},
		}
	}
	h.cfg.AdminConnections = func(slot vm.Slot) []vm.AdminConnection {
		if slot != vm.SlotIsolated {
			return nil
		}
		return []vm.AdminConnection{{ID: "a-1", PID: 4444}}
	}
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Fatal(err)
	}
	_, err := m.Lend(t.Context(), build)
	r := refusal(t, err, vm.RuleMaintenanceSessions)
	for _, want := range []string{
		"image build 7",
		"session s-1 is running (wb process 4242): close its terminal",
		"session shell-2 is starting (wb process 4343): wait for its deadline",
		"wb vm admin connection a-1 is open (wb process 4444): close it",
	} {
		if !strings.Contains(r.Message, want) {
			t.Errorf("message %q doesn't say %q", r.Message, want)
		}
	}
	if len(r.Sessions) != 2 || len(r.Admin) != 1 {
		t.Errorf("sessions = %v, admin = %v", r.Sessions, r.Admin)
	}
	if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseRunning {
		t.Errorf("the isolated VM is %s, want it left running", s.Phase)
	}
	if len(h.provider.Last().Stops()) != 0 {
		t.Error("the provider was asked to stop")
	}
	if !strings.Contains(h.logs.String(), `"rule":"maintenance-vm-sessions"`) {
		t.Errorf("the refusal isn't logged with its rule:\n%s", h.logs)
	}
	// Each alone refuses the lend too: an admin connection with no
	// session, and with the VM stopped.
	h.cfg.Sessions = func(vm.Slot) []vm.Session { return nil }
	m2 := h.manager()
	_, err = m2.Lend(t.Context(), build)
	r = refusal(t, err, vm.RuleMaintenanceSessions)
	if len(r.Admin) != 1 || len(r.Sessions) != 0 {
		t.Errorf("sessions = %v, admin = %v", r.Sessions, r.Admin)
	}
}

// A second lend is refused with maintenance-vm-running, naming the
// build that holds the slot. During the lend, every start of the
// isolated VM is refused with vm-slot-lent, and a start of the work VM
// isn't. After Return the isolated VM starts (S06-07-slot-admission,
// "The lent slot is reserved").
func TestC11LentSlotIsReserved(t *testing.T) {
	h := lendHarness(t)
	m := h.manager()
	l := lend(t, m)
	_, err := m.Lend(t.Context(), "image build 8")
	r := refusal(t, err, vm.RuleMaintenanceRunning)
	if r.Owner != build || !strings.Contains(r.Message, "image build 7 holds") || !strings.Contains(r.Message, "7 minutes") {
		t.Errorf("refusal %q (owner %q) doesn't name the build and its length", r.Message, r.Owner)
	}
	// A session's, a debug shell's and a recovery's start all reach the
	// manager through StartRun, and `wb vm start`'s through Start.
	for name, start := range map[string]func() error{
		"StartRun (a session, a debug shell, a recovery)": func() error {
			_, err := m.StartRun(t.Context(), vm.SlotIsolated)
			return err
		},
		"Start (wb vm start)": func() error { return m.Start(t.Context(), vm.SlotIsolated) },
	} {
		r := refusal(t, start(), vm.RuleSlotLent)
		if r.Owner != build || !strings.Contains(r.Message, "works once image build 7 ends") {
			t.Errorf("%s: refusal %q (owner %q) doesn't name the build", name, r.Message, r.Owner)
		}
	}
	if n := len(instances(h.provider, vm.SlotIsolated)); n != 0 {
		t.Errorf("%d isolated instances opened during the lend, want none", n)
	}
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Errorf("the work VM's start during the lend: %v", err)
	}
	l.Return()
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Errorf("the isolated VM's start after the return: %v", err)
	}
	// A new lease after a return is a new lend.
	l2 := lend(t, m)
	l.Return()
	refusal(t, m.Start(t.Context(), vm.SlotIsolated), vm.RuleSlotLent)
	l2.Return()
}

// A lend while the isolated VM is starting is refused with vm-starting:
// the start's result decides whether it runs idle.
func TestLendWhileIsolatedStarts(t *testing.T) {
	h := lendHarness(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	h.provider.OnStart = func(_ context.Context, i *vmtest.Instance, req *vmdv1.StartRequest) error {
		close(entered)
		<-release
		i.Publish(req.GetGeneration(), vmdv1.State_STATE_RUNNING, nil)
		return nil
	}
	m := h.manager()
	done := make(chan error, 1)
	go func() { done <- m.Start(context.WithoutCancel(t.Context()), vm.SlotIsolated) }()
	<-entered
	_, err := m.Lend(t.Context(), build)
	refusal(t, err, vm.RuleStarting)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	lend(t, m).Return()
}

// A lend while the isolated VM stops waits for the stop, and returns
// once the VM is stopped.
func TestLendWhileIsolatedStops(t *testing.T) {
	h := lendHarness(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	h.provider.OnStop = func(_ context.Context, i *vmtest.Instance, req *vmdv1.StopRequest) error {
		close(entered)
		<-release
		i.Publish(req.GetGeneration(), vmdv1.State_STATE_STOPPED, nil)
		return nil
	}
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- m.Stop(context.WithoutCancel(t.Context()), vm.SlotIsolated) }()
	<-entered
	lent := make(chan *vm.Lease, 1)
	go func() {
		l, err := m.Lend(context.WithoutCancel(t.Context()), build)
		if err != nil {
			t.Error(err)
		}
		lent <- l
	}()
	time.Sleep(10 * time.Millisecond)
	select {
	case <-lent:
		t.Fatal("Lend returned while the isolated VM was stopping")
	default:
	}
	refusal(t, m.Start(t.Context(), vm.SlotIsolated), vm.RuleSlotLent)
	close(release)
	l := <-lent
	if l == nil {
		t.FailNow()
	}
	if l.Case() != vm.LendIsolatedStopping {
		t.Errorf("case = %s", l.Case())
	}
	if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseStopped {
		t.Errorf("the isolated VM is %s when Lend returned", s.Phase)
	}
	if err := <-stopped; err != nil {
		t.Error(err)
	}
	l.Return()
}

// Concurrent lends and starts of the isolated VM never leave the
// isolated VM running while a lease holds its slot. Run with -race.
func TestC11LendRacesIsolatedStarts(t *testing.T) {
	h := lendHarness(t)
	var held atomic.Bool
	var violations atomic.Int32
	h.cfg.OnRunning = func(slot vm.Slot, _ uint64, _ <-chan struct{}) {
		if slot == vm.SlotIsolated && held.Load() {
			violations.Add(1)
		}
	}
	m := h.manager()
	for range 30 {
		raceRound(t, m, &held, &violations)
	}
	if n := violations.Load(); n != 0 {
		t.Errorf("the isolated VM ran %d times while its slot was lent", n)
	}
}

// raceRound runs one start and one lend of the isolated VM at once,
// counts the isolated VM found not stopped while the lease is held, and
// leaves the slot stopped and free.
func raceRound(t *testing.T, m *vm.Manager, held *atomic.Bool, violations *atomic.Int32) {
	t.Helper()
	var wg sync.WaitGroup
	var lease *vm.Lease
	wg.Go(func() { _ = m.Start(t.Context(), vm.SlotIsolated) })
	wg.Go(func() {
		l, err := m.Lend(t.Context(), build)
		if r, ok := errors.AsType[*vm.Refusal](err); err != nil && (!ok || r.Rule != vm.RuleStarting) {
			t.Errorf("lend: %v", err)
		}
		if l != nil {
			held.Store(true)
			lease = l
		}
	})
	wg.Wait()
	if lease != nil {
		if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseStopped {
			violations.Add(1)
		}
		held.Store(false)
		lease.Return()
	}
	if m.Status(vm.SlotIsolated).Phase == vm.PhaseRunning {
		if err := m.Stop(t.Context(), vm.SlotIsolated); err != nil {
			t.Fatal(err)
		}
	}
}

// A maintenance VM's start that fails on the framework's limit of
// running VMs is refused with vm-limit-other-software, as a session VM's
// is (S06-07-slot-admission, "Other software").
func TestC11MaintenanceStartOnLimit(t *testing.T) {
	h := lendHarness(t)
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	l := lend(t, m)
	defer l.Return()
	limit := &vmdv1.VMError{Code: 6, Description: "The number of virtual machines exceeds the limit."}
	err := l.StartFailed(t.Context(), &vm.ProviderRefusal{Rule: "vm-start-failed", Detail: limit.GetDescription(), VMError: limit})
	r := refusal(t, err, vm.RuleLimitOtherSoftware)
	if len(r.Running) != 1 || r.Running[0].Slot != vm.SlotWork {
		t.Errorf("running = %+v, want the work VM", r.Running)
	}
	for _, want := range []string{"the VM of image build 7 can't start", "outside Wraith Box", "the work VM (running"} {
		if !strings.Contains(r.Message, want) {
			t.Errorf("message %q doesn't say %q", r.Message, want)
		}
	}
	other := l.StartFailed(t.Context(), errors.New("boom"))
	r = refusal(t, other, vm.RuleProviderFailed)
	if !strings.Contains(r.Message, "image build 7") {
		t.Errorf("message %q doesn't name the build", r.Message)
	}
	// A nil error doesn't panic wb-hostd, and is still a refusal.
	refusal(t, l.StartFailed(t.Context(), nil), vm.RuleProviderFailed)
}

// A lend without the Sessions or the AdminConnections hook is refused
// with slot-lend-unchecked, logged, and the running isolated VM is left
// as it is: the lend fails closed (S06-07-slot-admission, "Lending the
// isolated slot").
func TestLendRefusedWithoutHooks(t *testing.T) {
	for name, unset := range map[string]func(*vm.Config){
		"sessions": func(c *vm.Config) { c.Sessions = nil },
		"admin":    func(c *vm.Config) { c.AdminConnections = nil },
	} {
		t.Run(name, func(t *testing.T) {
			h := lendHarness(t)
			unset(&h.cfg)
			m := h.manager()
			if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
				t.Fatal(err)
			}
			_, err := m.Lend(t.Context(), build)
			refusal(t, err, vm.RuleLendUnchecked)
			if s := m.Status(vm.SlotIsolated); s.Phase != vm.PhaseRunning {
				t.Errorf("the isolated VM is %s, want it left running", s.Phase)
			}
			if !strings.Contains(h.logs.String(), `"rule":"slot-lend-unchecked"`) {
				t.Errorf("the refusal isn't logged with its rule:\n%s", h.logs)
			}
		})
	}
}

// fakeAdmission is session admission's two steps, as hostservice runs
// them: register the session, then read the VM's phase, and admit it
// only into a running VM.
type fakeAdmission struct {
	mu       sync.Mutex
	sessions []vm.Session
}

func (a *fakeAdmission) list(vm.Slot) []vm.Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]vm.Session(nil), a.sessions...)
}

func (a *fakeAdmission) register(s vm.Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions = append(a.sessions, s)
}

// A session that registers after the Sessions hook answered, and before
// the lend moves the VM to stopping, isn't admitted: the hooks and the
// move are one decision under the manager's lock, so its read of the
// phase comes after the move. The admission runs from inside the
// AdminConnections hook, which is inside that window (security review
// F1 of #996).
func TestLendSessionAdmittedInLendWindow(t *testing.T) {
	h := lendHarness(t)
	adm := &fakeAdmission{}
	h.cfg.Sessions = adm.list
	var m *vm.Manager
	phase := make(chan vm.Phase, 1)
	h.cfg.AdminConnections = func(vm.Slot) []vm.AdminConnection {
		adm.register(vm.Session{ID: "late", State: vm.SessionStarting, PID: 4545})
		go func() { phase <- m.Status(vm.SlotIsolated).Phase }()
		return nil
	}
	m = h.manager()
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Fatal(err)
	}
	l, err := m.Lend(t.Context(), build)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Return()
	if p := <-phase; p == vm.PhaseRunning {
		t.Error("the session read a running VM inside the lend's window, and would be admitted into a VM the lend stops")
	}
}

// A caller that goes away while Lend waits for a VM that was already
// stopping gets its context's error, and the slot isn't held.
func TestLendCancelledWhileWaiting(t *testing.T) {
	h := lendHarness(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	h.provider.OnStop = func(_ context.Context, i *vmtest.Instance, req *vmdv1.StopRequest) error {
		close(entered)
		<-release
		i.Publish(req.GetGeneration(), vmdv1.State_STATE_STOPPED, nil)
		return nil
	}
	m := h.manager()
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- m.Stop(context.WithoutCancel(t.Context()), vm.SlotIsolated) }()
	<-entered
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Lend(ctx, build); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	close(release)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if err := m.Start(t.Context(), vm.SlotIsolated); err != nil {
		t.Errorf("the isolated VM's start after the cancelled lend: %v", err)
	}
}

// A lend is refused in refusing mode, and needs an owner.
func TestLendRefusingModeAndOwner(t *testing.T) {
	h := lendHarness(t)
	m := h.manager()
	if _, err := m.Lend(t.Context(), ""); err == nil {
		t.Error("a lend without an owner was accepted")
	}
	h.cfg.Generations, h.cfg.MACAddresses = nil, nil
	h.cfg.Refusing = &startup.Refusing{Rule: string(state.RuleNewer), Detail: "the state database is version 9"}
	m = h.manager()
	_, err := m.Lend(t.Context(), build)
	refusal(t, err, vm.Rule(state.RuleNewer))
}
