package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
)

// testOwn is the build version of the unit tests' writers.
const testOwn = "1.2.3-test"

// syncBuffer is a log the test reads while goroutines write it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func testLog() (*slog.Logger, *syncBuffer) {
	b := &syncBuffer{}
	return slog.New(slog.NewJSONHandler(b, nil)), b
}

// TestDescriptorBound: the bound counts, for each of the two VM slots,
// the hand-off socket, DescriptorsPerStream for each stream under the
// cap, one per undecided message, the message being decided and one full
// message, and adds the start interface, one control message and the
// margin
// (S07-20-handoff-sockets, "Who a failure is charged to").
func TestDescriptorBound(t *testing.T) {
	caps := handoff.DefaultCaps()
	perSlot := uint64(1 + handoff.DescriptorsPerStream*caps.Streams + caps.Pending + decidingDescriptors + fdchan.MaxMessageFDs)
	want := 2*perSlot + 6 + fdchan.MaxMessageFDs + ownDescriptors
	if got := descriptorBound(caps); got != want {
		t.Errorf("descriptorBound(%+v) = %d, want %d", caps, got, want)
	}
	more := caps
	more.Streams++
	if d := descriptorBound(more) - descriptorBound(caps); d != 2*handoff.DescriptorsPerStream {
		t.Errorf("one more stream per socket adds %d descriptors, want %d", d, 2*handoff.DescriptorsPerStream)
	}
	more = caps
	more.Pending++
	if d := descriptorBound(more) - descriptorBound(caps); d != 2 {
		t.Errorf("one more pending message per socket adds %d descriptors, want 2", d)
	}
}

// fakeAccounting is an accounting channel whose reads the test feeds.
type fakeAccounting struct {
	in       chan *fdchan.Message
	closed   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	sent     [][]byte
	deadline time.Time
}

func newFakeAccounting() *fakeAccounting {
	return &fakeAccounting{in: make(chan *fdchan.Message, 4), closed: make(chan struct{})}
}

func (f *fakeAccounting) Send(record []byte, _ syscall.Conn) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case <-f.closed:
		return errors.New("closed")
	default:
	}
	f.sent = append(f.sent, bytes.Clone(record))
	return nil
}

func (f *fakeAccounting) Recv() (*fdchan.Message, error) {
	f.mu.Lock()
	deadline := f.deadline
	f.mu.Unlock()
	var timeout <-chan time.Time
	if !deadline.IsZero() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		timeout = timer.C
	}
	select {
	case m := <-f.in:
		return m, nil
	case <-f.closed:
		return nil, io.EOF
	case <-timeout:
		return nil, os.ErrDeadlineExceeded
	}
}

func (f *fakeAccounting) SetReadDeadline(t time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deadline = t
	return nil
}

func (f *fakeAccounting) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fakeAccounting) records() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.sent...)
}

func mustName(t *testing.T, s string) dnsname.Name {
	t.Helper()
	n, r := dnsname.FromHost(s)
	if r != nil {
		t.Fatal(r)
	}
	return n
}

// write is a RecordWildcardName with handoff's deadline.
func write(t *testing.T, a *accounting) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), handoff.WildcardWriteTimeout)
	defer cancel()
	return a.RecordWildcardName(ctx, "work", mustName(t, "a.wild.example.com"))
}

// TestAccounting: the writer sends its version record first, and a
// ProxydWildcardName wb-hostd accepts once wb-hostd's version record
// passed. Before that a write waits until its deadline.
func TestAccounting(t *testing.T) {
	log, _ := testLog()
	conn := newFakeAccounting()
	a, err := newAccounting(conn, testOwn, log, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if err := write(t, a); err == nil {
		t.Error("a write before wb-hostd's version record succeeded")
	}
	conn.in <- &fdchan.Message{Record: hostversion.Record(testOwn)}
	if err := write(t, a); err != nil {
		t.Fatal(err)
	}
	recs := conn.records()
	if len(recs) != 2 {
		t.Fatalf("%d records sent, want the version record and one more", len(recs))
	}
	if _, err := hostversion.CheckRecord(nil, testOwn, recs[0]); err != nil {
		t.Errorf("the first record isn't the version record: %v", err)
	}
	got, ref := egressmsg.DecodeAccountingRecord(recs[1], false, egressmsg.SenderProxyd)
	if ref != nil || got.Kind != egressmsg.KindProxydWildcardName || got.VM != "work" ||
		got.Name.String() != "a.wild.example.com" {
		t.Errorf("record %+v, %v, want a ProxydWildcardName of work", got, ref)
	}
}

// expectLog checks that the log has a line with each of parts.
func expectLog(t *testing.T, log string, parts ...string) {
	t.Helper()
	for line := range strings.Lines(log) {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(line, p)
		}
		if ok {
			return
		}
	}
	t.Errorf("no log line with %q:\n%s", parts, log)
}

// TestAccountingRefused: what wb-hostd may not send on the accounting
// channel ends it with control-message-refused, and later writes fail
// (S04-08-records-and-bounds, "Accounting and event channels").
func TestAccountingRefused(t *testing.T) {
	for _, tc := range []struct {
		name  string
		feed  func(*fakeAccounting)
		check string
	}{
		{"another version", func(c *fakeAccounting) {
			c.in <- &fdchan.Message{Record: hostversion.Record("9.9.9-other")}
		}, "version-record"},
		{"no version record in time", func(*fakeAccounting) {}, hostversion.RuleTimeout},
		{"a record after the version record", func(c *fakeAccounting) {
			c.in <- &fdchan.Message{Record: hostversion.Record(testOwn)}
			c.in <- &fdchan.Message{Record: []byte{1}}
		}, "no-record-expected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, buf := testLog()
			conn := newFakeAccounting()
			a, err := newAccounting(conn, testOwn, log, 50*time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			tc.feed(conn)
			select {
			case <-a.done:
			case <-time.After(5 * time.Second):
				t.Fatal("the channel didn't end")
			}
			if err := write(t, a); !errors.Is(err, errAccountingEnded) {
				t.Errorf("write after the end: %v, want errAccountingEnded", err)
			}
			expectLog(t, buf.String(), `"rule":"control-message-refused"`, `"decision":"end-channel"`, `"check":"`+tc.check+`"`)
		})
	}
}

// slowEvents is an event channel whose first write takes longer than
// eventchan.BlockAfter.
type slowEvents struct {
	mu     sync.Mutex
	writes int
	sent   int
	closed chan struct{}
	once   sync.Once
}

func (s *slowEvents) Send([]byte, syscall.Conn) error {
	s.mu.Lock()
	s.writes++
	first := s.writes == 1
	s.mu.Unlock()
	if first {
		time.Sleep(eventchan.BlockAfter + 100*time.Millisecond)
		return syscall.ENOBUFS
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent++
	return nil
}

func (s *slowEvents) Recv() (*fdchan.Message, error) {
	<-s.closed
	return nil, io.EOF
}

func (s *slowEvents) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

// TestCloseEventsFlushes: a record whose first write failed after more
// than eventchan.BlockAfter is still written at the end, before the
// channel closes (I888, decision 5 of I512).
func TestCloseEventsFlushes(t *testing.T) {
	log, _ := testLog()
	conn := &slowEvents{closed: make(chan struct{})}
	s, err := eventchan.New(eventchan.Config{Conn: conn, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	vm := eventchan.VM{Slot: auditv1.Slot_SLOT_WORK, Generation: 1}
	s.Emit(vm, &auditv1.Event{
		Class: auditv1.EventClass_EVENT_CLASS_NETWORK_ACTIVITY, Decision: "deny",
		Rule: "stream-handoff-refused", DestinationHost: "example.com", DestinationPort: 443,
	})
	closeEvents(s)
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if conn.sent != 1 {
		t.Errorf("%d records written after %d writes, want 1", conn.sent, conn.writes)
	}
	select {
	case <-conn.closed:
	default:
		t.Error("the event channel is still open")
	}
}
