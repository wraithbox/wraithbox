package events

import (
	"strings"
	"testing"
	"time"
)

// The hold of S04-08-records-and-bounds, "Host work the guest can
// cause": while the audit writer holds its cap, a sender is held back,
// never dropped.

func (l *fakeLog) setFull(full chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.full = full
}

// stillQueued checks that conn's records stay unread for a while: the
// receiver holds its reads.
func stillQueued(t *testing.T, conn *fakeConn, want int) {
	t.Helper()
	time.Sleep(50 * time.Millisecond)
	if n := len(conn.in); n != want {
		t.Fatalf("%d records left unread, want %d", n, want)
	}
}

// TestQueueFullHoldsReads: while the writer's queue is at its cap, the
// receiver reads nothing, logs the hold with its rule, and reads on once
// the queue has room. Nothing is dropped and the sender isn't ended.
func TestQueueFullHoldsReads(t *testing.T) {
	s := newSetup()
	full := make(chan struct{})
	s.log.setFull(full)
	conn, end := newFakeConn(), &ender{}
	conn.push(marshal(t, eventRecord(1, work, validEvent())))
	conn.push(marshal(t, eventRecord(2, work, validEvent())))
	r := s.hub.Attach(conn, Netd(work), end)
	stillQueued(t, conn, 2)
	if !strings.Contains(s.logText(), "rule="+RuleQueueFull) || !strings.Contains(s.logText(), "decision=hold") {
		t.Fatalf("log has no hold:\n%s", s.logText())
	}
	s.log.setFull(nil)
	close(full)
	close(conn.in)
	waitDone(t, r)
	if n := len(s.log.got()); n != 2 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
}

// TestQueueFullReleasedWhenSenderGone: a queue that stays full, as while
// writes fail, doesn't keep a VM stop waiting: once the sender is gone
// the receiver reads what it left and stops.
func TestQueueFullReleasedWhenSenderGone(t *testing.T) {
	s := newSetup()
	s.log.setFull(make(chan struct{}))
	conn, end := newFakeConn(), &ender{}
	conn.push(marshal(t, eventRecord(1, work, validEvent())))
	r := s.hub.Attach(conn, Netd(work), end)
	stillQueued(t, conn, 1)
	close(conn.in)
	r.SenderGone()
	r.SenderGone()
	waitDone(t, r)
	if n := len(s.log.got()); n != 1 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
	if !strings.Contains(s.logText(), "decision=drain") {
		t.Fatalf("log has no drain:\n%s", s.logText())
	}
}

// TestStoppingReadsTheAllowance: once the sender's stop begins, a
// receiver held by a full queue reads up to the allowance, holds again
// past it, and after the sender is gone reads no more, with a log line
// of the records left. A sender that ignores the stop can't send past
// the allowance.
func TestStoppingReadsTheAllowance(t *testing.T) {
	s := newSetup()
	s.hub.allowance = 2
	s.log.setFull(make(chan struct{}))
	conn, end := newFakeConn(), &ender{}
	for seq := range uint64(3) {
		conn.push(marshal(t, eventRecord(seq+1, work, validEvent())))
	}
	r := s.hub.Attach(conn, Netd(work), end)
	stillQueued(t, conn, 3)
	r.Stopping()
	r.Stopping()
	waitFor(t, func() bool { return len(s.log.got()) == 2 })
	stillQueued(t, conn, 1)
	r.SenderGone()
	waitDone(t, r)
	if n := len(s.log.got()); n != 2 || len(end.got()) != 0 {
		t.Fatalf("%d records written, ends %v", n, end.got())
	}
	if !strings.Contains(s.logText(), "rule="+RuleStopAllowance+" decision=drop") {
		t.Fatalf("log has no drop past the allowance:\n%s", s.logText())
	}
}

// TestSenderGoneWakesRecv: a receiver that waits in Recv on a sender
// that is gone but whose channel never closed stops all the same.
func TestSenderGoneWakesRecv(t *testing.T) {
	s := newSetup()
	conn, end := newFakeConn(), &ender{}
	r := s.hub.Attach(conn, Netd(work), end)
	conn.push(marshal(t, eventRecord(1, work, validEvent())))
	waitFor(t, func() bool { return len(s.log.got()) == 1 })
	r.SenderGone()
	waitDone(t, r)
	if !conn.isClosed() || len(end.got()) != 0 {
		t.Fatalf("closed %v, ends %v", conn.isClosed(), end.got())
	}
}

// TestHoldLogLimited: a hold that repeats is logged once, then at most
// once a second with the holds since the last line.
func TestHoldLogLimited(t *testing.T) {
	var l holdLog
	at := time.Unix(1000, 0)
	steps := []struct {
		after time.Duration
		holds int
		log   bool
	}{
		{0, 1, true},
		{100 * time.Millisecond, 0, false},
		{200 * time.Millisecond, 0, false},
		{time.Second, 3, true},
		{holdLogEvery, 1, true},
	}
	for i, step := range steps {
		at = at.Add(step.after)
		n, ok := l.due(at)
		if n != step.holds || ok != step.log {
			t.Fatalf("step %d: due = %d, %v, want %d, %v", i, n, ok, step.holds, step.log)
		}
	}
}
