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
