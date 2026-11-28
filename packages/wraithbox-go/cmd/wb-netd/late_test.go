package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// recordConn is an event channel that keeps every record written, and
// sends no notice.
type recordConn struct {
	mu     sync.Mutex
	sent   [][]byte
	closed chan struct{}
	once   sync.Once
}

func (c *recordConn) Send(record []byte, _ syscall.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, append([]byte(nil), record...))
	return nil
}

func (c *recordConn) Recv() (*fdchan.Message, error) {
	<-c.closed
	return nil, io.EOF
}

func (c *recordConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

// runs returns the count of each rule's runs in the records written.
func (c *recordConn) runs(t *testing.T) map[string]uint64 {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	counts := map[string]uint64{}
	for _, b := range c.sent {
		r := &auditv1.EventRecord{}
		if err := proto.Unmarshal(b, r); err != nil {
			t.Fatal(err)
		}
		if run := r.GetRun(); run != nil {
			counts[run.GetRule()] += run.GetCount()
		}
	}
	return counts
}

// TestLateEvents checks the events of the hand-off Sender and the
// control channel: one raised before build made the event channel is
// logged as not sent, with its rule, and never silently lost. Once set,
// each one is counted in its rule's run on the event channel, and after
// end it is logged as not sent again (S07-20-handoff-sockets, "Audit",
// SEC10-audit).
func TestLateEvents(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	late := newLateEvents(log)
	late.Event(netd.Refuse, netd.RuleHandoffSocketRefused, 1, nil)
	if got := logs.String(); !strings.Contains(got, `"msg":"netd event before the event channel, not sent"`) ||
		!strings.Contains(got, `"rule":"handoff-socket-refused"`) || !strings.Contains(got, `"decision":"refuse"`) {
		t.Fatalf("log %s, want the event logged as not sent with its rule", got)
	}

	conn := &recordConn{closed: make(chan struct{})}
	vm := eventchan.VM{Slot: eventchan.SlotOf("work"), Generation: 4}
	s, err := eventchan.New(eventchan.Config{Conn: conn, Logger: slog.New(slog.DiscardHandler), Own: &vm})
	if err != nil {
		t.Fatal(err)
	}
	late.set(runEvents{s: s, vm: vm})
	logs.Reset()
	late.Event(netd.Reset, netd.RuleHandoffSendFailed, 1, nil)
	late.Event(netd.Reset, netd.RuleHandoffSendFailed, 2, nil)
	late.Event(netd.CloseSocket, netd.RuleHandoffSocketEnded, 1, nil)
	if strings.Contains(logs.String(), "not sent") {
		t.Fatalf("an event after set was logged as not sent:\n%s", logs.String())
	}
	// daemon.close ends lateEvents before the runs end: an event of a
	// stream still closing is logged as not sent, never counted in a run
	// nothing flushes.
	late.end()
	late.Event(netd.Reset, netd.RuleHandoffSendFailed, 3, nil)
	if got := logs.String(); !strings.Contains(got, `"msg":"netd event after the event channel ended, not sent"`) ||
		!strings.Contains(got, `"rule":"handoff-send-failed"`) || !strings.Contains(got, `"decision":"reset"`) {
		t.Fatalf("log %s, want the event after end logged as not sent with its rule", got)
	}
	s.EndVM(vm)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	runs := conn.runs(t)
	if runs[string(netd.RuleHandoffSendFailed)] != 2 || runs[string(netd.RuleHandoffSocketEnded)] != 1 {
		t.Fatalf("runs %v, want 2 of handoff-send-failed and 1 of handoff-socket-ended", runs)
	}
}

// TestCloseEndsLateEvents checks that daemon.close ends lateEvents
// before the VM's runs end: an event raised after close, as by a
// stream still closing, is logged as not sent with its rule and isn't
// in the flushed runs (S07-20-handoff-sockets, "Audit", SEC10-audit).
func TestCloseEndsLateEvents(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	conn := &recordConn{closed: make(chan struct{})}
	vm := eventchan.VM{Slot: eventchan.SlotOf("work"), Generation: 4}
	s, err := eventchan.New(eventchan.Config{Conn: conn, Logger: slog.New(slog.DiscardHandler), Own: &vm})
	if err != nil {
		t.Fatal(err)
	}
	d := &daemon{
		log: log, ch: &channels{}, late: newLateEvents(log), events: s, vm: vm,
		link: &gate{t: newFakeLink()},
	}
	d.late.set(runEvents{s: s, vm: vm})
	d.late.Event(netd.CloseSocket, netd.RuleHandoffSocketEnded, 1, nil)
	d.close()
	d.late.Event(netd.Reset, netd.RuleHandoffSendFailed, 1, nil)

	if got := logs.String(); !strings.Contains(got, `"msg":"netd event after the event channel ended, not sent"`) ||
		!strings.Contains(got, `"rule":"handoff-send-failed"`) {
		t.Fatalf("log %s, want the event after close logged as not sent with its rule", got)
	}
	runs := conn.runs(t)
	if runs[string(netd.RuleHandoffSocketEnded)] != 1 || runs[string(netd.RuleHandoffSendFailed)] != 0 {
		t.Fatalf("runs %v, want 1 of handoff-socket-ended and none of handoff-send-failed", runs)
	}
}

// flushCheckConn is a hand-off socket that notes, when it closes,
// whether the event channel had closed before it.
type flushCheckConn struct {
	*nt.Conn
	events      *recordConn
	afterEvents chan bool
}

func (c *flushCheckConn) Close() error {
	select {
	case <-c.events.closed:
		c.afterEvents <- true
	default:
		c.afterEvents <- false
	}
	return c.Conn.Close()
}

// TestCloseKeepsHandoffUntilFlush checks that daemon.close ends the
// hand-off socket before the VM's runs end, so its handoff-socket-ended
// is in the flushed runs, but closes the socket's descriptor only after
// the event channel's flush. wb-proxyd reports a peer close, and
// wb-hostd ends the wb-netd it is charged to, which would cut the flush
// short (S07-20-handoff-sockets, "Who a failure is charged to").
func TestCloseKeepsHandoffUntilFlush(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	conn := &recordConn{closed: make(chan struct{})}
	vm := eventchan.VM{Slot: eventchan.SlotOf("work"), Generation: 4}
	s, err := eventchan.New(eventchan.Config{Conn: conn, Logger: log, Own: &vm})
	if err != nil {
		t.Fatal(err)
	}
	d := &daemon{log: log, ch: &channels{}, late: newLateEvents(log), events: s, vm: vm, link: &gate{t: newFakeLink()}}
	d.late.set(runEvents{s: s, vm: vm})
	d.sender = handoff.New(handoff.Config{Own: nt.Own, Log: log, Events: d.late})
	hs := &flushCheckConn{Conn: nt.NewConn(), events: conn, afterEvents: make(chan bool, 4)}
	d.sender.Replace(hs, 4, 1)
	d.close()
	if after := <-hs.afterEvents; !after {
		t.Fatal("the hand-off socket closed before the event channel's flush")
	}
	if runs := conn.runs(t); runs[string(netd.RuleHandoffSocketEnded)] != 1 {
		t.Fatalf("runs %v, want 1 of handoff-socket-ended", runs)
	}
}
