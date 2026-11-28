package events

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
)

// The margin of S09-13-event-senders: each sender's
// records of a VM over a budget are counted on their own, and the VM of
// the sender that passes the margin is stopped. No channel is held for
// a budget.

// testMargin is the margin the tests set: a sender's third record over
// the budget, or the record that brings its bytes to 1 KiB, passes it.
var testMargin = margin{records: 2, bytes: 1<<10 - 1}

// overBudget is the work VM over audit_events_per_minute until the
// minute turns.
func overBudget(until time.Time) audit.Budget {
	return audit.Budget{Rule: audit.RuleBudget, Until: until, EventsPerMinute: 100, BytesPerDay: 1 << 30}
}

// marginSetup is a hub with testMargin, and the work VM over its budget.
func marginSetup() *setup {
	s := newSetup()
	s.hub.margin = testMargin
	s.log.setSlotBudget("work", overBudget(time.Now().Add(time.Minute)))
	return s
}

// send pushes n events of vm from seq on, and returns the next sequence.
func send(t *testing.T, conn *fakeConn, seq uint64, vm eventchan.VM, n int) uint64 {
	t.Helper()
	for range n {
		conn.push(marshal(t, eventRecord(seq, vm, validEvent())))
		seq++
	}
	return seq
}

const workStop = "work " + RuleBudgetIgnored

// TestBudgetIgnoredStopsVM: a wb-netd that sends past the margin while
// its VM is over a budget has the VM stopped with event-budget-ignored,
// once, with a log line of the rule and the sender. Its channel isn't
// held: every record it sends is read and written, and it isn't ended.
func TestBudgetIgnoredStopsVM(t *testing.T) {
	s := marginSetup()
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Netd(work), end)
	send(t, conn, 1, work, 2)
	waitFor(t, func() bool { return len(s.log.got()) == 2 })
	if got := s.log.stopped(); len(got) != 0 {
		t.Fatalf("stopped %v within the margin", got)
	}
	send(t, conn, 3, work, 5)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
	if n := len(s.log.got()); n != 7 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
	for _, want := range []string{"rule=" + RuleBudgetIgnored, "decision=stop-vm", "sender=wb-netd", "vm=work/2"} {
		if !strings.Contains(s.logText(), want) {
			t.Fatalf("log has no %s:\n%s", want, s.logText())
		}
	}
}

// TestBytesMarginStopsVM: over audit_vm_bytes_per_day the margin
// counts the bytes of the records, not their number.
func TestBytesMarginStopsVM(t *testing.T) {
	s := newSetup()
	s.hub.margin = margin{records: 1000, bytes: 1}
	s.log.setSlotBudget("work", audit.Budget{Rule: audit.RuleBytes, Until: time.Now().Add(time.Hour)})
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Netd(work), end)
	send(t, conn, 1, work, 2)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
}

// TestUnderBudgetCountsNothing: records of a VM that isn't over a budget
// never count toward the margin.
func TestUnderBudgetCountsNothing(t *testing.T) {
	s := newSetup()
	s.hub.margin = testMargin
	conn := newFakeConn()
	r := s.hub.Attach(conn, Netd(work), &ender{})
	send(t, conn, 1, work, 10)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); len(got) != 0 {
		t.Fatalf("stops %v", got)
	}
}

// TestMarginRestartsWithTheWindow: the count starts again when the
// budget's minute turns, so records spread over two minutes, each
// within the margin, stop nothing.
func TestMarginRestartsWithTheWindow(t *testing.T) {
	s := marginSetup()
	conn := newFakeConn()
	r := s.hub.Attach(conn, Netd(work), &ender{})
	seq := send(t, conn, 1, work, 2)
	waitFor(t, func() bool { return len(s.log.got()) == 2 })
	s.log.setSlotBudget("work", overBudget(time.Now().Add(2*time.Minute)))
	send(t, conn, seq, work, 2)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); len(got) != 0 {
		t.Fatalf("stops %v", got)
	}
}

// TestMarginPerSender: wb-netd's flood of the work VM counts against
// wb-netd alone. wb-proxyd's records of the work VM, within its own
// margin, stop nothing, and the stop names wb-netd. wb-proxyd's records
// of the isolated VM are read on: its channel is neither held nor ended
// for the work VM's budget.
func TestMarginPerSender(t *testing.T) {
	s := marginSetup()
	proxyd, proxydEnd := newFakeConn(), &ender{}
	rp := s.hub.Attach(proxyd, Proxyd(), proxydEnd)
	seq := send(t, proxyd, 1, work, 1)
	waitFor(t, func() bool { return len(s.log.got()) == 1 })

	netd := newFakeConn()
	rn := s.hub.Attach(netd, Netd(work), &ender{})
	send(t, netd, 1, work, 3)
	waitFor(t, func() bool { return len(s.log.stopped()) == 1 })

	seq = send(t, proxyd, seq, isolated, 5)
	send(t, proxyd, seq, work, 1)
	waitFor(t, func() bool { return len(s.log.got()) == 10 })
	close(proxyd.in)
	close(netd.in)
	waitDone(t, rp)
	waitDone(t, rn)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
	if strings.Contains(s.logText(), "sender=wb-proxyd vm=work/2 budget_rule") || len(proxydEnd.got()) != 0 {
		t.Fatalf("wb-proxyd ends %v, log:\n%s", proxydEnd.got(), s.logText())
	}
	if !strings.Contains(s.logText(), "sender=wb-netd vm=work/2 budget_rule") {
		t.Fatalf("the stop doesn't name wb-netd:\n%s", s.logText())
	}
}

// TestProxydPastMarginStopsItsVMOnly: wb-proxyd past the margin for the
// work VM stops the work VM alone, and reads on.
func TestProxydPastMarginStopsItsVMOnly(t *testing.T) {
	s := marginSetup()
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Proxyd(), end)
	seq := send(t, conn, 1, work, 4)
	send(t, conn, seq, isolated, 4)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) || len(end.got()) != 0 || len(s.log.got()) != 8 {
		t.Fatalf("stops %v, ends %v, %d records", got, end.got(), len(s.log.got()))
	}
}

// TestStopWithProxydQueued: the work VM stops while wb-proxyd still has
// records of it queued, held by a full audit queue. Once read, they are
// written as their own records with event-vm-ended, and wb-proxyd isn't
// ended, so the isolated VM keeps its network: its records are read on
// (S07-21-vm-end, "When `wb-proxyd` may name a generation").
func TestStopWithProxydQueued(t *testing.T) {
	s := newSetup()
	full := make(chan struct{})
	s.log.setFull(full)
	conn, end := newFakeConn(), &ender{}
	seq := send(t, conn, 1, work, 2)
	conn.push(marshal(t, runRecord(seq, work, true)))
	r := s.hub.Attach(conn, Proxyd(), end)
	stillQueued(t, conn, 3)
	s.hub.End(work)
	s.log.setFull(nil)
	close(full)
	send(t, conn, seq+1, isolated, 2)
	close(conn.in)
	waitDone(t, r)
	got := s.log.got()
	if len(got) != 5 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", len(got), end.got())
	}
	if !got[2].Fields().Run.Open {
		t.Fatal("the late open run isn't written as its own record")
	}
	if runs := s.hub.End(work); len(runs) != 0 {
		t.Fatalf("%d late open runs held", len(runs))
	}
	if !strings.Contains(s.logText(), "rule="+RuleVMEnded+" decision=record") {
		t.Fatalf("log has no late record:\n%s", s.logText())
	}
}

// TestLateRecordsPastAllowanceDropped: past the stop allowance, late
// records of a stopped VM are dropped and logged with the rule, and
// wb-proxyd reads on. The next End of the slot gives a new allowance.
func TestLateRecordsPastAllowanceDropped(t *testing.T) {
	s := newSetup()
	s.hub.allowance = 2
	s.hub.End(endedWork)
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Proxyd(), end)
	seq := send(t, conn, 1, endedWork, 4)
	waitFor(t, func() bool { return strings.Contains(s.logText(), "decision=drop") })
	if n := len(s.log.got()); n != 2 {
		t.Fatalf("%d late records written, want the allowance of 2", n)
	}
	seq = send(t, conn, seq, isolated, 1)
	waitFor(t, func() bool { return len(s.log.got()) == 3 })
	s.hub.End(work)
	send(t, conn, seq, work, 3)
	close(conn.in)
	waitDone(t, r)
	if n := len(s.log.got()); n != 5 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
	if !strings.Contains(s.logText(), "rule="+RuleVMEnded+" decision=drop") {
		t.Fatalf("log has no drop:\n%s", s.logText())
	}
}

// TestLateRecordsCountNoMargin: a late record of a stopped VM over its
// budget stops nothing, though the slot's budget is over: the stop
// would reach the slot's next run.
func TestLateRecordsCountNoMargin(t *testing.T) {
	s := marginSetup()
	s.hub.End(work)
	conn := newFakeConn()
	r := s.hub.Attach(conn, Proxyd(), &ender{})
	send(t, conn, 1, work, 5)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); len(got) != 0 {
		t.Fatalf("stops %v", got)
	}
}
