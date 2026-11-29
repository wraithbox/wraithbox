package handoff

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
)

// rig is one open stream on a hand-off socket of its own. Both are
// net.Pipe and fakes, so the tests run on every OS.
type rig struct {
	s *Stream
	// netd is wb-netd's end of the stream's socket.
	netd net.Conn
	// handoff keeps what wb-proxyd sends on the hand-off socket.
	handoff *ctlConn
	sock    *socket
	audit   *eventLog
	logs    *syncBuf
}

// newRig returns an open stream whose writes are bounded by bound.
func newRig(t *testing.T, bound time.Duration) *rig {
	t.Helper()
	x := &rig{handoff: &ctlConn{}, audit: &eventLog{}, logs: &syncBuf{}}
	r, err := NewReceiver(Config{
		Handler: nopHandler{}, Wildcard: nopWildcard{}, Audit: x.audit,
		Log: slog.New(slog.NewJSONHandler(x.logs, nil)), LogWindow: time.Nanosecond,
		streamWriteTimeout: bound,
	})
	if err != nil {
		t.Fatal(err)
	}
	vm := &vmState{slot: "work", copy: newMapping()}
	x.sock = newSocket(r, vm, 1, 1, x.handoff)
	vm.sock = x.sock
	c, peer := net.Pipe()
	t.Cleanup(func() { _ = c.Close(); _ = peer.Close() })
	x.netd = peer
	x.s = &Stream{VM: "work", Generation: 1, ID: 7, sock: x.sock}
	x.s.Conn = BoundWrites(c, bound, func() { x.s.writeTimedOut(bound) })
	x.sock.streams[x.s] = struct{}{}
	return x
}

// upstream registers one end of a net.Pipe as the stream's upstream
// connection, and returns the server's end, which nobody reads unless
// the test does.
func (x *rig) upstream(t *testing.T) (client, server net.Conn) {
	t.Helper()
	client, server = net.Pipe()
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	if !x.s.CloseOnEnd(client) {
		t.Fatal("CloseOnEnd refused an open stream's connection")
	}
	return client, server
}

// resets returns the stream ids of the StreamResets sent on the hand-off
// socket.
func (x *rig) resets(t *testing.T) []uint64 {
	t.Helper()
	x.handoff.mu.Lock()
	defer x.handoff.mu.Unlock()
	var out []uint64
	for _, b := range x.handoff.sent {
		id, ref := egressmsg.DecodeProxydMessage(b, false)
		if ref != nil {
			t.Fatalf("wb-proxyd sent a message wb-netd refuses: %v", ref)
		}
		out = append(out, id)
	}
	return out
}

// open reports whether the socket still counts the stream under its cap.
func (x *rig) open() bool {
	x.sock.r.mu.Lock()
	defer x.sock.r.mu.Unlock()
	_, ok := x.sock.streams[x.s]
	return ok
}

// eventLog is an Audit that keeps each event.
type eventLog struct {
	mu     sync.Mutex
	events []Event
}

func (a *eventLog) Refused(e Event) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, e)
}

func (a *eventLog) all() []Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Event(nil), a.events...)
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// expectPeerClosed checks that the peer of a closed connection reads
// its end. A net.Pipe refuses a deadline once its other end closed, so
// that error is ignored and the read is what the test checks.
func expectPeerClosed(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read: %d, %v, want EOF", n, err)
	}
}

// returnsAtOnce runs f and fails when it takes longer than a second.
func returnsAtOnce(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatalf("%s waited", what)
	}
}

// TestSendWhileOpenEnded checks that once a stream has ended,
// SendWhileOpen runs no send and returns ErrEnded (I598).
func TestSendWhileOpenEnded(t *testing.T) {
	s := newRig(t, StreamWriteTimeout).s
	if !s.Close() {
		t.Fatal("Close didn't end the stream")
	}
	ran := false
	err := s.SendWhileOpen(func() { ran = true }, func() error { ran = true; return nil })
	if !errors.Is(err, ErrEnded) || ran {
		t.Errorf("SendWhileOpen after the end = %v, record or send ran %v; want ErrEnded and neither", err, ran)
	}
}

// TestSendWhileOpenRecordInStep checks that the record step runs under
// the lock an end takes, so no end comes between the check and the
// record, and that an end that comes during the record step lands after
// it: the allowed record never follows the reset's (S07-15-non-http-
// streams, "Logging a reset"). The send then runs without the lock.
func TestSendWhileOpenRecordInStep(t *testing.T) {
	x := newRig(t, StreamWriteTimeout)
	up, _ := x.upstream(t)
	reset := make(chan bool, 1)
	err := x.s.SendWhileOpen(func() {
		if x.s.endMu.TryLock() {
			x.s.endMu.Unlock()
			t.Error("the record step ran without the end's lock")
		}
		go func() { reset <- x.s.Reset() }()
	}, func() error {
		<-x.s.Done() // the reset from the record step ends the stream
		_, err := up.Write([]byte("hello"))
		return err
	})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("the send after the reset = %v, want the closed upstream's error", err)
	}
	if !<-reset {
		t.Error("the reset during the record step didn't end the stream")
	}
}

// TestCloseWriteForwarded half-closes a bounded socket: the half-close
// reaches the socket under it, so wb-netd reads the end, and a socket
// that can't half-close says so (S07-05-stream-hand-off, "Resets").
func TestCloseWriteForwarded(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		accepted <- c
	}()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	peer := <-accepted
	if peer == nil {
		t.Fatal("no connection accepted")
	}
	t.Cleanup(func() { _ = c.Close(); _ = peer.Close() })
	bounded := BoundWrites(c, time.Minute, func() { t.Error("the bound passed") })
	cw, ok := bounded.(interface{ CloseWrite() error })
	if !ok {
		t.Fatal("a bounded socket has no CloseWrite")
	}
	if err := cw.CloseWrite(); err != nil {
		t.Fatalf("CloseWrite: %v", err)
	}
	expectPeerClosed(t, peer)
	if _, err := peer.Write([]byte("x")); err != nil {
		t.Fatalf("the other way after the half-close: %v", err)
	}
	if _, err := io.ReadFull(bounded, make([]byte, 1)); err != nil {
		t.Fatalf("read after the half-close: %v", err)
	}

	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	pipe, ok := BoundWrites(a, time.Minute, func() {}).(interface{ CloseWrite() error })
	if !ok {
		t.Fatal("a bounded pipe has no CloseWrite")
	}
	if err := pipe.CloseWrite(); !errors.Is(err, errNoHalfClose) {
		t.Errorf("CloseWrite on a pipe = %v, want %v", err, errNoHalfClose)
	}
}

// TestEndDuringSend ends a stream while a send writes to an
// upstream connection nobody reads. The end returns at once, as it
// closes the upstream connection first, so the write fails and sends
// nothing. A send after the end doesn't run (S07-20-handoff-sockets,
// "`wb-proxyd`'s end"; I598).
func TestEndDuringSend(t *testing.T) {
	x := newRig(t, StreamWriteTimeout)
	up, _ := x.upstream(t)
	writing := make(chan struct{})
	sent := make(chan error, 1)
	go func() {
		sent <- x.s.SendWhileOpen(nil, func() error {
			close(writing)
			_, err := up.Write([]byte("hello"))
			return err
		})
	}()
	<-writing
	returnsAtOnce(t, "Close during a send", func() {
		if !x.s.Close() {
			t.Error("Close didn't end the stream")
		}
	})
	select {
	case err := <-sent:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("the send = %v, want the closed connection's error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the send didn't end with the stream")
	}
	if !isClosed(x.s.Done()) {
		t.Error("Done isn't closed after the end")
	}
	if err := x.s.SendWhileOpen(nil, func() error { return nil }); !errors.Is(err, ErrEnded) {
		t.Errorf("SendWhileOpen after the end = %v, want ErrEnded", err)
	}
}

// TestCloseOnEndAfterEnd closes a connection registered after the
// stream ended at once, and reports it.
func TestCloseOnEndAfterEnd(t *testing.T) {
	x := newRig(t, StreamWriteTimeout)
	x.s.Reset()
	up, server := net.Pipe()
	t.Cleanup(func() { _ = up.Close(); _ = server.Close() })
	if x.s.CloseOnEnd(up) {
		t.Error("CloseOnEnd took a connection after the end")
	}
	expectPeerClosed(t, server)
}

// TestSendWhileOpenError returns the send's own error.
func TestSendWhileOpenError(t *testing.T) {
	s := newRig(t, StreamWriteTimeout).s
	want := errors.New("write failed")
	if err := s.SendWhileOpen(nil, func() error { return want }); !errors.Is(err, want) {
		t.Errorf("SendWhileOpen = %v, want %v", err, want)
	}
}

// TestStreamWriteTimeout writes to a stream whose wb-netd stops reading.
// The write ends at the bound, the stream is reset, its upstream
// connection closed and its place under the cap freed, and the reset is
// logged and given to the audit hook with stream-write-timeout
// (S07-20-handoff-sockets, "Stream bounds"; SEC13-bounded-resources).
func TestStreamWriteTimeout(t *testing.T) {
	const bound = 50 * time.Millisecond
	x := newRig(t, bound)
	_, server := x.upstream(t)
	began := time.Now()
	_, err := x.s.Conn.Write([]byte("from upstream"))
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write = %v, want the deadline", err)
	}
	if took := time.Since(began); took < bound {
		t.Errorf("the write ended after %v, before the bound %v", took, bound)
	}
	if !isClosed(x.s.Done()) {
		t.Error("the stream didn't end")
	}
	expectPeerClosed(t, server)
	if x.open() {
		t.Error("the stream still holds its place under the cap")
	}
	if got := x.resets(t); len(got) != 1 || got[0] != x.s.ID {
		t.Errorf("StreamResets = %v, want one for %d", got, x.s.ID)
	}
	want := Event{VM: "work", Generation: 1, Rule: RuleStreamWriteTimeout, Check: CheckWriteDeadline}
	if got := x.audit.all(); len(got) != 1 || got[0] != want {
		t.Errorf("audit events = %+v, want %+v", got, want)
	}
	for _, part := range []string{`"rule":"stream-write-timeout"`, `"check":"write-deadline"`, `"decision":"refuse"`, `"stream_id":7`} {
		if !strings.Contains(x.logs.String(), part) {
			t.Errorf("log lacks %s:\n%s", part, x.logs.String())
		}
	}
}

// TestCallerDeadlineFirst sets a write deadline before the bound. The
// write ends at it with the deadline's error, the stream stays open,
// and nothing is recorded: the caller's deadline is the caller's to
// handle. Cleared again, a write the peer reads goes through.
func TestCallerDeadlineFirst(t *testing.T) {
	x := newRig(t, 10*time.Second)
	if err := x.s.Conn.SetWriteDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := x.s.Conn.Write([]byte("x")); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write = %v, want the caller's deadline", err)
	}
	if isClosed(x.s.Done()) || len(x.audit.all()) != 0 {
		t.Fatalf("the caller's deadline ended the stream: events %+v", x.audit.all())
	}
	if err := x.s.Conn.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = x.netd.Read(make([]byte, 1)) }()
	if _, err := x.s.Conn.Write([]byte("y")); err != nil {
		t.Fatalf("write after the deadline was cleared: %v", err)
	}
}

// TestWriteWithinBound writes to a wb-netd that reads: the write goes
// through, and a caller's later deadline doesn't lift the bound.
func TestWriteWithinBound(t *testing.T) {
	x := newRig(t, 50*time.Millisecond)
	if err := x.s.Conn.SetWriteDeadline(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = x.netd.Read(make([]byte, 4)) }()
	if _, err := x.s.Conn.Write([]byte("data")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := x.s.Conn.Write([]byte("more")); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("unread write = %v, want the bound", err)
	}
	if got := x.audit.all(); len(got) != 1 || got[0].Rule != RuleStreamWriteTimeout {
		t.Errorf("audit events = %+v, want one stream-write-timeout", got)
	}
}

// TestCloseEndsBlockedWrite closes a stream while a write to its socket
// is blocked. The close returns at once and the write fails with it,
// not with the bound, which records nothing (S07-20-handoff-sockets,
// "`wb-proxyd`'s end").
func TestCloseEndsBlockedWrite(t *testing.T) {
	x := newRig(t, 10*time.Second)
	wrote := make(chan error, 1)
	go func() {
		_, err := x.s.Conn.Write([]byte("blocked"))
		wrote <- err
	}()
	time.Sleep(20 * time.Millisecond) // let the write block on the pipe
	returnsAtOnce(t, "Reset during a write", func() { x.s.Reset() })
	select {
	case err := <-wrote:
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("the write = %v, want the close's error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the write didn't end with the stream")
	}
	for _, e := range x.audit.all() {
		if e.Rule == RuleStreamWriteTimeout {
			t.Errorf("a close was recorded as %s", e.Rule)
		}
	}
}

// TestSocketCloseDuringWrites closes a hand-off socket while one of its
// streams writes upstream in a send and another writes to its socket,
// and nobody reads either. The close returns at once, and both writes
// fail (S07-20-handoff-sockets, "`wb-proxyd`'s end": a wb-netd that
// stops reading can't make the control loop wait).
func TestSocketCloseDuringWrites(t *testing.T) {
	x := newRig(t, 10*time.Second)
	up, _ := x.upstream(t)
	writes := make(chan error, 2)
	writing := make(chan struct{})
	go func() {
		writes <- x.s.SendWhileOpen(nil, func() error {
			close(writing)
			_, err := up.Write([]byte("upstream"))
			return err
		})
	}()
	go func() {
		_, err := x.s.Conn.Write([]byte("to wb-netd"))
		writes <- err
	}()
	<-writing
	returnsAtOnce(t, "the socket's close", x.sock.close)
	for range 2 {
		select {
		case err := <-writes:
			if err == nil {
				t.Error("a write went through after the socket closed")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a write didn't end with the socket")
		}
	}
}
