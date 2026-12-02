package handoff

import (
	"errors"
	"io"
	"os"
	"syscall"
	"testing"
	"time"
)

// readEnd reads s.Conn until it returns an error, and returns it.
func readEnd(t *testing.T, s *Stream) error {
	t.Helper()
	if err := s.Conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	for {
		if _, err := s.Conn.Read(buf); err != nil {
			return err
		}
	}
}

// shutWrite shuts down the writes of wb-netd's end of a stream's socket,
// as wb-netd does at the guest's FIN.
func shutWrite(t *testing.T, f *os.File) {
	t.Helper()
	rc, err := f.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var shutErr error
	if err := rc.Control(func(fd uintptr) { shutErr = syscall.Shutdown(int(fd), syscall.SHUT_WR) }); err != nil {
		t.Fatal(err)
	}
	if shutErr != nil {
		t.Fatal(shutErr)
	}
}

// TestStreamPeerClosed is I807 on the receiver's stream sockets, under
// a cap of one stream (S07-20-handoff-sockets, "Stream bounds"). wb-netd's
// half-close reads as io.EOF and the stream keeps its place, so the next
// stream is refused at the cap. wb-netd's close then reads as
// ErrPeerClosed, and once the stream is closed for it, as a relay
// closes it, the next stream passes.
func TestStreamPeerClosed(t *testing.T) {
	h, a, _ := twoVMs(t, Caps{Streams: 1, Pending: 8})
	a.report("a.example.com", wire(1))
	netdEnd := a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	if _, err := netdEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}

	shutWrite(t, netdEnd)
	if err := readEnd(t, s); !errors.Is(err, io.EOF) || errors.Is(err, ErrPeerClosed) {
		t.Fatalf("read after the half-close = %v, want io.EOF", err)
	}
	a.stream(genA, wire(1), 443, 2)
	h.expectEvent("work", RuleStreamHandoffRefused, CheckStreamCap)
	a.expectReset(2)

	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	if err := readEnd(t, s); !errors.Is(err, ErrPeerClosed) {
		t.Fatalf("read after the close = %v, want ErrPeerClosed", err)
	}
	if !s.Close() {
		t.Fatal("the stream had ended before the relay closed it")
	}
	a.stream(genA, wire(1), 443, 3)
	if s := h.expectStream(); s.ID != 3 {
		t.Fatalf("stream = %+v, want stream 3", s)
	}
}

// TestStreamPeerClosedFirst: a close with no half-close before it reads
// as ErrPeerClosed at once, with wb-netd's bytes read first.
func TestStreamPeerClosedFirst(t *testing.T) {
	h, a, _ := twoVMs(t, Caps{Streams: 1, Pending: 8})
	a.report("a.example.com", wire(1))
	netdEnd := a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	if _, err := netdEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(s.Conn, got); err != nil || string(got) != "hello" {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := readEnd(t, s); !errors.Is(err, ErrPeerClosed) {
		t.Fatalf("read after the close = %v, want ErrPeerClosed", err)
	}
}

// waitPeerClosed runs s.WaitPeerClosed and returns its result's channel.
func waitPeerClosed(s *Stream) <-chan error {
	got := make(chan error, 1)
	go func() { got <- s.WaitPeerClosed() }()
	return got
}

// wantWaitEnd checks the wait returned want, or nil when want is nil.
func wantWaitEnd(t *testing.T, got <-chan error, want error) {
	t.Helper()
	select {
	case err := <-got:
		if !errors.Is(err, want) {
			t.Fatalf("WaitPeerClosed = %v, want %v", err, want)
		}
	case <-time.After(wait):
		t.Fatal("WaitPeerClosed didn't return")
	}
}

// TestStreamWaitPeerClosed is I962 on the receiver's stream sockets,
// under a cap of one stream: wb-netd half-closes, the stream's read sees
// the end of file, and the stream keeps its place, so the next stream is
// refused at the cap. wb-netd then closes while no read runs, as when a
// relay waits on a silent upstream. The wait returns ErrPeerClosed, and
// once the stream is closed for it, as a relay closes it, the next
// stream passes (S07-20-handoff-sockets, "Stream bounds";
// SEC13-bounded-resources).
func TestStreamWaitPeerClosed(t *testing.T) {
	h, a, _ := twoVMs(t, Caps{Streams: 1, Pending: 8})
	a.report("a.example.com", wire(1))
	netdEnd := a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	got := waitPeerClosed(s)

	shutWrite(t, netdEnd)
	if err := readEnd(t, s); !errors.Is(err, io.EOF) || errors.Is(err, ErrPeerClosed) {
		t.Fatalf("read after the half-close = %v, want io.EOF", err)
	}
	a.stream(genA, wire(1), 443, 2)
	h.expectEvent("work", RuleStreamHandoffRefused, CheckStreamCap)
	a.expectReset(2)
	select {
	case err := <-got:
		t.Fatalf("WaitPeerClosed = %v after the half-close, want it to wait", err)
	default:
	}

	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	wantWaitEnd(t, got, ErrPeerClosed)
	if !s.Close() {
		t.Fatal("the stream had ended before the relay closed it")
	}
	a.stream(genA, wire(1), 443, 3)
	if s := h.expectStream(); s.ID != 3 {
		t.Fatalf("stream = %+v, want stream 3", s)
	}
}

// TestStreamWaitEnds: the wait returns nil when the stream ends, and
// when our own end shut down its writes, which macOS reports as a
// hang-up whatever wb-netd did. So it never outlives the stream, and
// never ends a stream that is only done sending.
func TestStreamWaitEnds(t *testing.T) {
	h, a, _ := twoVMs(t, Caps{Streams: 2, Pending: 8})
	a.report("a.example.com", wire(1))
	a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	got := waitPeerClosed(s)
	if !s.Reset() {
		t.Fatal("the stream had ended before the reset")
	}
	wantWaitEnd(t, got, nil)

	a.stream(genA, wire(1), 443, 2)
	s = h.expectStream()
	cw, ok := s.Conn.(interface{ CloseWrite() error })
	if !ok {
		t.Fatalf("the stream's connection is a %T", s.Conn)
	}
	if err := cw.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	wantWaitEnd(t, waitPeerClosed(s), nil)
}

// TestStreamEndWaitsForWait: the stream's end frees its place under the
// cap only once a running wait returned, so the wait's duplicate of the
// socket never outlives the place (DescriptorsPerStream;
// SEC13-bounded-resources). The test holds a wait open itself, as a
// wait that hasn't yet seen Done close, and sees the next stream refused
// at the cap until it lets the wait go.
func TestStreamEndWaitsForWait(t *testing.T) {
	h, a, _ := twoVMs(t, Caps{Streams: 1, Pending: 8})
	a.report("a.example.com", wire(1))
	a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	s.waits.Add(1)
	ended := make(chan bool, 1)
	go func() { ended <- s.Reset() }()
	<-s.Done()

	a.stream(genA, wire(1), 443, 2)
	h.expectEvent("work", RuleStreamHandoffRefused, CheckStreamCap)
	a.expectReset(2)
	select {
	case <-ended:
		t.Fatal("the end returned while a wait ran")
	default:
	}

	s.waits.Done()
	select {
	case did := <-ended:
		if !did {
			t.Fatal("the stream had ended before the reset")
		}
	case <-time.After(wait):
		t.Fatal("the end didn't return once the wait did")
	}
	a.stream(genA, wire(1), 443, 3)
	h.expectStream()
}
