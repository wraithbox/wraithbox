package events

import (
	"slices"
	"strings"
	"sync"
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
	s.log.setWorkBudget(overBudget(time.Now().Add(time.Minute)))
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

const workStop = "work/2 " + RuleBudgetIgnored

// TestBudgetIgnoredStopsVM: a wb-netd that sends past the margin while
// its VM is over a budget has the VM stopped with event-budget-ignored,
// once, with a log line of the rule and the sender. Then its channel is
// held, and its stop releases the hold: the records it sent on are read
// and written once the stop begins, and it isn't ended.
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
	waitFor(t, func() bool { return len(s.log.stopped()) == 1 })
	stillQueued(t, conn, 4)
	r.Stopping()
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
	if n := len(s.log.got()); n != 7 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
	for _, want := range []string{
		"rule=" + RuleBudgetIgnored + " decision=stop-vm sender=wb-netd vm=work/2",
		"rule=" + RuleBudgetIgnored + " decision=hold sender=wb-netd vm=work/2",
	} {
		if !strings.Contains(s.logText(), want) {
			t.Fatalf("log has no %s:\n%s", want, s.logText())
		}
	}
}

// TestStoppedNetdGetsTheAllowance: a wb-netd that sends on after its
// VM's stop is decided gets no more than the stop allowance read, once
// its stop begins and once it is gone, though the stop never takes
// effect and the budget's minute turns. The record past the allowance
// is dropped.
func TestStoppedNetdGetsTheAllowance(t *testing.T) {
	s := marginSetup()
	s.hub.allowance = 2
	conn := newFakeConn()
	r := s.hub.Attach(conn, Netd(work), &ender{})
	send(t, conn, 1, work, 8)
	waitFor(t, func() bool { return len(s.log.stopped()) == 1 })
	s.log.setWorkBudget(overBudget(time.Now().Add(2 * time.Minute)))
	stillQueued(t, conn, 5)
	r.Stopping()
	waitFor(t, func() bool { return len(s.log.got()) == 5 })
	stillQueued(t, conn, 3)
	r.SenderGone()
	waitDone(t, r)
	if n := len(s.log.got()); n != 5 {
		t.Fatalf("%d records written, want the 3 to the stop and the allowance of 2", n)
	}
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
	if !strings.Contains(s.logText(), "rule="+RuleStopAllowance+" decision=drop") {
		t.Fatalf("log has no drop:\n%s", s.logText())
	}
}

// TestBytesMarginStopsVM: over audit_vm_bytes_per_day the margin
// counts the bytes the writer counted for the records, not only their
// number.
func TestBytesMarginStopsVM(t *testing.T) {
	s := newSetup()
	s.hub.margin = margin{records: 1000, bytes: 1}
	s.log.setWorkBudget(audit.Budget{Rule: audit.RuleBytes, Until: time.Now().Add(time.Hour)})
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Netd(work), end)
	send(t, conn, 1, work, 2)
	waitFor(t, func() bool { return len(s.log.stopped()) == 1 })
	r.SenderGone()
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
	s.log.setWorkBudget(overBudget(time.Now().Add(2 * time.Minute)))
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
	rn.SenderGone()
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
// work VM stops the work VM alone, and reads on. Its records of the work
// VM after the stop are late, across the budget's minute turning: the
// stop allowance of them is written, the rest dropped, and the drops
// counted in one record at the work VM's End. The isolated VM's records
// are all written.
func TestProxydPastMarginStopsItsVMOnly(t *testing.T) {
	s := marginSetup()
	s.hub.allowance = 2
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Proxyd(), end)
	seq := send(t, conn, 1, work, 4)
	waitFor(t, func() bool { return len(s.log.got()) == 4 })
	s.log.setWorkBudget(overBudget(time.Now().Add(2 * time.Minute)))
	seq = send(t, conn, seq, work, 3)
	send(t, conn, seq, isolated, 4)
	waitFor(t, func() bool { return len(s.log.got()) == 9 })
	s.hub.End(work)
	close(conn.in)
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) || len(end.got()) != 0 {
		t.Fatalf("stops %v, ends %v", got, end.got())
	}
	got := s.log.got()
	if len(got) != 10 {
		t.Fatalf("%d records, want 9 and the count of the drops", len(got))
	}
	checkDrops(t, got[9], "work", 2)
}

// checkDrops checks that rec counts n dropped late records of slot.
func checkDrops(t *testing.T, rec audit.Record, slot string, n uint64) {
	t.Helper()
	f := rec.Fields()
	if rec.Slot != slot || f.Rule != RuleVMEnded || f.Decision != "drop" || f.Run == nil || f.Run.Count != n {
		t.Fatalf("record %+v, fields %+v, want %d drops of %s", rec, f, n, slot)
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
// wb-proxyd reads on. The next End of the slot writes the count of the
// drops and gives a new allowance, and the receiver's exit writes the
// count of the drops since.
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
	got := s.log.got()
	if len(got) != 7 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", len(got), end.got())
	}
	checkDrops(t, got[3], "work", 2)
	checkDrops(t, got[6], "work", 1)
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

// TestRecordsMarginPerMinuteUnderBytes: over audit_vm_bytes_per_day the
// records count of the margin starts again each UTC minute, so a sender
// that sends a few records a minute isn't stopped over the day, and one
// that passes the margin in one minute is.
//
// The receiver writes a record and then counts it, reading the clock
// for the count (Receiver.accept, countOverrun). So the clock turns the
// minute after the second count, not when the log holds the second
// record: a record already in the log may not be counted yet, and a
// clock moved then would count it in the next minute (#961).
func TestRecordsMarginPerMinuteUnderBytes(t *testing.T) {
	s := newSetup()
	var mu sync.Mutex
	start := time.Date(2026, 11, 1, 12, 0, 10, 0, time.UTC)
	reads := 0
	s.hub.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		reads++
		if reads <= 2 {
			return start
		}
		return start.Add(time.Minute)
	}
	s.hub.margin = margin{records: 2, bytes: 1 << 30}
	s.log.setWorkBudget(audit.Budget{Rule: audit.RuleBytes, Until: start.Add(12 * time.Hour)})
	conn := newFakeConn()
	r := s.hub.Attach(conn, Netd(work), &ender{})
	seq := send(t, conn, 1, work, 4)
	waitFor(t, func() bool { return len(s.log.got()) == 4 })
	if got := s.log.stopped(); len(got) != 0 {
		t.Fatalf("stopped %v with 2 records in each minute", got)
	}
	send(t, conn, seq, work, 1)
	waitFor(t, func() bool { return len(s.log.stopped()) == 1 })
	r.SenderGone()
	waitDone(t, r)
	if got := s.log.stopped(); !slices.Equal(got, []string{workStop}) {
		t.Fatalf("stops %v, want one %q", got, workStop)
	}
	// The stop is logged with the count of the second minute: the fifth
	// record is its third.
	if !strings.Contains(s.logText(), "decision=stop-vm") || !strings.Contains(s.logText(), "records_over=3") {
		t.Fatalf("log has no stop at the third record of a minute:\n%s", s.logText())
	}
}

// dropCount sums the counts of the drop records in recs.
func dropCount(recs []audit.Record) uint64 {
	var n uint64
	for _, rec := range recs {
		if f := rec.Fields(); f.Rule == RuleVMEnded && f.Decision == "drop" && f.Run != nil {
			n += f.Run.Count
		}
	}
	return n
}

// TestLateDropsCountedOnTimer: the count of dropped late records is
// written while the slot doesn't end and the receiver runs on, each
// dropEvery, and each drop is counted once, the receiver's exit
// included.
func TestLateDropsCountedOnTimer(t *testing.T) {
	s := newSetup()
	s.hub.allowance = 2
	s.hub.dropEvery = 5 * time.Millisecond
	s.hub.End(endedWork)
	conn := newFakeConn()
	r := s.hub.Attach(conn, Proxyd(), &ender{})
	send(t, conn, 1, endedWork, 4)
	waitFor(t, func() bool { return dropCount(s.log.got()) == 2 })
	close(conn.in)
	waitDone(t, r)
	time.Sleep(20 * time.Millisecond)
	if n := dropCount(s.log.got()); n != 2 {
		t.Fatalf("%d drops counted, want 2", n)
	}
	if !strings.Contains(s.logText(), "rule="+RuleVMEnded+" decision=drop slot=work") {
		t.Fatalf("the drop record isn't logged with its slot:\n%s", s.logText())
	}
}
