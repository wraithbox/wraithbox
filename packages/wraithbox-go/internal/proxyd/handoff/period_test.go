package handoff

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
)

// The tests of a wildcard report whose ProxydWildcardName write is in
// flight while an ActivePeriodStart applies (#630). wb-hostd's set for
// the active period must hold every name wb-proxyd's second count holds
// for it, or a wb-proxyd restart seeds a count one lower and the second
// layer admits a name past the budget (S07-06-name-mapping, "Wildcard
// budget, second layer").

// hostdSet is wb-hostd's set of one VM's wildcard names for the active
// period, as egress.State keeps it. A new period clears the set before
// wb-proxyd hears of it, in the order of egress.Proxyd.NewActivePeriod.
// A write lands in the set before it returns, or, with a queue, only
// queues the name, as the accounting channel does, and read lands it
// later.
type hostdSet struct {
	mu     sync.Mutex
	names  map[dnsname.Name]bool
	writes int
	// landed, when set, runs in each write after the name landed and
	// before the write returns, with the write's number from 1.
	landed func(n int)
	// queue, when set, holds the names written and not yet read, and
	// read counts the names it landed.
	queue chan dnsname.Name
	read  int
}

func (h *hostdSet) RecordWildcardName(_ context.Context, _ string, name dnsname.Name) error {
	if h.queue != nil {
		h.mu.Lock()
		h.writes++
		h.mu.Unlock()
		h.queue <- name
		// The writer yields after the send, so the reader often lands the
		// name, and a period starts, before the report decides again.
		runtime.Gosched()
		return nil
	}
	h.mu.Lock()
	h.names[name] = true
	h.writes++
	n, landed := h.writes, h.landed
	h.mu.Unlock()
	if landed != nil {
		landed(n)
	}
	return nil
}

// readQueue lands the queued names in the set, as wb-hostd's reader of
// the accounting channel does, until the queue closes.
func (h *hostdSet) readQueue() {
	for n := range h.queue {
		h.mu.Lock()
		h.names[n] = true
		h.read++
		h.mu.Unlock()
	}
}

// caughtUp waits until the reader landed the first n names written.
func (h *hostdSet) caughtUp(n int) {
	for {
		h.mu.Lock()
		done := h.queue == nil || h.read >= n
		h.mu.Unlock()
		if done {
			return
		}
		runtime.Gosched()
	}
}

func (h *hostdSet) writeCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.writes
}

func (h *hostdSet) held() []dnsname.Name {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]dnsname.Name, 0, len(h.names))
	for n := range h.names {
		out = append(out, n)
	}
	return out
}

// syncLog is a log buffer that the report and the test write at once.
type syncLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncLog) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncLog) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// periodRig is a receiver with one VM, "work", whose policy allows
// *.wild.example.com with a wildcard budget, and the VM's socket, whose
// report the tests call from their own goroutines.
type periodRig struct {
	t     *testing.T
	r     *Receiver
	st    *vmState
	sock  *socket
	hostd *hostdSet
	logs  *syncLog
}

// newPeriodRig makes the rig. Its log goes to out, or to g.logs when
// out is nil.
func newPeriodRig(t *testing.T, budget uint32, out io.Writer) *periodRig {
	t.Helper()
	g := &periodRig{t: t, hostd: &hostdSet{names: map[dnsname.Name]bool{}}, logs: &syncLog{}}
	if out == nil {
		out = g.logs
	}
	r, err := NewReceiver(Config{
		Handler: nopHandler{}, Wildcard: g.hostd,
		Log: slog.New(slog.NewJSONHandler(out, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	g.r = r
	g.st = r.vm("work")
	g.st.policy = mustPolicy(t, policyProto(budget, endpoint("*.wild.example.com", 443)))
	g.sock = newSocket(r, g.st, 1, 1, &failConn{})
	g.st.sock = g.sock
	return g
}

// startPeriod starts a new active period as wb-hostd does: it clears
// its set, then wb-proxyd applies the ActivePeriodStart.
func (g *periodRig) startPeriod() {
	g.hostd.mu.Lock()
	g.hostd.names = map[dnsname.Name]bool{}
	g.hostd.mu.Unlock()
	g.r.newActivePeriod("work")
}

// checkCovered fails when wb-proxyd's second count holds a name that
// wb-hostd's set doesn't. The caller calls it while no period start is
// under way, so both are in the same period. The lock holds wb-proxyd's
// count still while wb-hostd's reader lands the names written so far,
// as the invariant holds once wb-hostd has read wb-proxyd's records.
func (g *periodRig) checkCovered() {
	g.t.Helper()
	g.r.mu.Lock()
	defer g.r.mu.Unlock()
	g.hostd.caughtUp(g.hostd.writeCount())
	g.hostd.mu.Lock()
	defer g.hostd.mu.Unlock()
	for n := range g.st.copy.wildcard {
		if !g.hostd.names[n] {
			g.t.Fatalf("wb-proxyd counts %s in the active period and wb-hostd doesn't", n)
		}
	}
}

// counted reports whether wb-proxyd's second count holds name.
func (g *periodRig) counted(name dnsname.Name) bool {
	g.r.mu.Lock()
	defer g.r.mu.Unlock()
	_, ok := g.st.copy.wildcard[name]
	return ok
}

func (g *periodRig) expectLog(parts ...string) {
	g.t.Helper()
	for _, want := range parts {
		if !strings.Contains(g.logs.String(), want) {
			g.t.Fatalf("log lacks %s:\n%s", want, g.logs.String())
		}
	}
}

// TestWildcardReportAcrossActivePeriod holds a report's write after the
// name landed in wb-hostd's set, starts a new active period from the
// test's goroutine while the report's goroutine waits in the write, and
// then lets the write return. wb-proxyd writes the name again and counts
// it in the new period, where wb-hostd holds it too. A wb-proxyd restart
// seeded from wb-hostd's set then refuses a second name past a budget
// of 1.
func TestWildcardReportAcrossActivePeriod(t *testing.T) {
	g := newPeriodRig(t, 1, nil)
	x := mustName(t, "x.wild.example.com")
	landed, release := make(chan struct{}), make(chan struct{})
	g.hostd.landed = func(n int) {
		if n == 1 {
			close(landed)
			<-release
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		g.sock.report(x, synth(1))
	}()
	<-landed
	g.startPeriod()
	close(release)
	<-done

	if got := g.hostd.writeCount(); got != 2 {
		t.Fatalf("ProxydWildcardName writes = %d, want 2: the second in the new period", got)
	}
	if !g.counted(x) {
		t.Fatalf("the name isn't counted after its write in the new period")
	}
	g.checkCovered()
	g.expectLog(`"rule":"wildcard-name-rewritten"`, `"decision":"rewrite"`, `"vm":"work"`)

	// A wb-proxyd restart: ProxydStart seeds the count from wb-hostd's
	// set, and a second name past the budget is refused.
	restarted := newMapping()
	restarted.countWildcard(g.hostd.held())
	a, check := restarted.decideReport(g.st.policy, mustName(t, "y.wild.example.com"), synth(2))
	if a != reportRefuse || check != CheckWildcardBudget {
		t.Fatalf("after a restart a second name = %v %q, want a refusal with wildcard-budget", a, check)
	}
}

// TestWildcardReportPeriodNeverSettles starts a new active period during
// every write of a report. After wildcardWrites writes the report is
// refused with wildcard-budget, which fails closed, and the name is
// neither counted nor mapped.
func TestWildcardReportPeriodNeverSettles(t *testing.T) {
	g := newPeriodRig(t, 1, nil)
	x := mustName(t, "x.wild.example.com")
	g.hostd.landed = func(int) { g.startPeriod() }
	g.sock.report(x, synth(1))

	if got := g.hostd.writeCount(); got != wildcardWrites {
		t.Fatalf("ProxydWildcardName writes = %d, want %d", got, wildcardWrites)
	}
	if g.counted(x) {
		t.Fatalf("a name whose every write a period start crossed is counted")
	}
	g.r.mu.Lock()
	_, mapped := g.st.copy.lookup(synth(1))
	g.r.mu.Unlock()
	if mapped {
		t.Fatalf("a refused name is mapped")
	}
	g.expectLog(`"rule":"name-report-refused"`, `"check":"wildcard-budget"`, `"decision":"refuse"`,
		`"reason":"a new active period started during each wildcard name write"`)
}

// TestWildcardReportsRaceActivePeriods reports new wildcard names from
// one goroutine while another starts active periods, with nothing to
// order them. Each write lands its name in wb-hostd's set before it
// returns.
func TestWildcardReportsRaceActivePeriods(t *testing.T) {
	g := newPeriodRig(t, raceReports, io.Discard)
	// A write yields after its name landed, so a period start often
	// comes in before the report decides again.
	g.hostd.landed = func(int) { runtime.Gosched() }
	g.raceReports()
}

// TestWildcardReportsRaceLateReads is TestWildcardReportsRaceActivePeriods
// with wb-hostd reading the names late: a write only queues the name and
// returns, and another goroutine lands it in the set, as wb-hostd reads
// the accounting channel. A report that took the period after its write
// returned, not before it began, fails it: the reader can land the name
// before a period start that the report then reads as its own.
func TestWildcardReportsRaceLateReads(t *testing.T) {
	g := newPeriodRig(t, raceReports, io.Discard)
	g.hostd.queue = make(chan dnsname.Name, raceReports*wildcardWrites)
	read := make(chan struct{})
	go func() {
		defer close(read)
		g.hostd.readQueue()
	}()
	t.Cleanup(func() {
		close(g.hostd.queue)
		<-read
	})
	g.raceReports()
}

// raceReports is how many names raceReports reports.
const raceReports = 2000

// raceReports reports raceReports new wildcard names from one goroutine
// while this one starts active periods, with nothing to order them.
// Before each period start, while both sides are in the same period,
// wb-hostd's set holds every name wb-proxyd counts. It fails when no
// period start crossed a write, as the two then never raced.
func (g *periodRig) raceReports() {
	t := g.t
	t.Helper()
	names := make([]dnsname.Name, raceReports)
	for i := range names {
		names[i] = mustName(t, "n"+strconv.Itoa(i)+".wild.example.com")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i, n := range names {
			g.sock.report(n, synth(uint32(i+1)))
		}
	}()
	periods := 0
	for running := true; running; periods++ {
		select {
		case <-done:
			running = false
		default:
		}
		g.checkCovered()
		g.startPeriod()
		runtime.Gosched()
	}
	g.checkCovered()
	if periods < 2 {
		t.Fatalf("only %d period starts ran during the reports", periods)
	}
	// Each write past one per report is one that a period start crossed:
	// a run with none never raced the two.
	again := g.hostd.writeCount() - raceReports
	t.Logf("%d period starts, %d writes again", periods, again)
	if again == 0 {
		t.Fatalf("no period start crossed a write in %d reports", raceReports)
	}
}
