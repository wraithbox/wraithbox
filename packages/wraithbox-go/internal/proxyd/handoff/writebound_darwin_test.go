package handoff

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
)

// fillSocket is more than a darwin AF_UNIX socket buffers, so a write of
// it waits on a peer that doesn't read.
const fillSocket = 1 << 20

// boundedVM starts a harness whose stream writes are bounded by bound,
// with one stream allowed at a time, and a VM whose policy allows
// a.example.com:443 at wire(1).
func boundedVM(t *testing.T, bound time.Duration) (*harness, *netd) {
	t.Helper()
	h := newHarnessWith(t, Config{Caps: Caps{Streams: 1, Pending: 8}, streamWriteTimeout: bound})
	h.start()
	h.policy("work", 1, policyProto(1, endpoint("a.example.com", 443)))
	// bareVM keeps no other descriptor of wb-netd's end, so closing ch
	// closes the socket.
	a := &netd{t: t, ch: h.bareVM("work", genA, lastNumber.Add(1)), vm: "work", gen: genA, next: 1 << 40}
	a.report("a.example.com", wire(1))
	return h, a
}

// TestC02StreamWriteTimeout stops reading a stream's socket as wb-netd
// while wb-proxyd writes to it. The write ends at the bound: wb-netd gets
// a StreamReset and the socket's end, the upstream connection closes, the
// reset is logged and recorded with stream-write-timeout, and the
// stream's place under the cap is free for the next stream
// (S07-20-handoff-sockets, "Stream bounds"; SEC13-bounded-resources).
func TestC02StreamWriteTimeout(t *testing.T) {
	h, a := boundedVM(t, 100*time.Millisecond)
	sock := a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	up, server := net.Pipe()
	t.Cleanup(func() { _ = up.Close(); _ = server.Close() })
	s.CloseOnEnd(up)
	if _, err := s.Conn.Write(make([]byte, fillSocket)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("write = %v, want the bound's deadline", err)
	}
	a.expectReset(1)
	h.expectEvent("work", RuleStreamWriteTimeout, CheckWriteDeadline)
	h.expectLog(`"rule":"stream-write-timeout"`, `"check":"write-deadline"`, `"stream_id":1`, `"decision":"refuse"`)
	expectPeerClosed(t, server)
	for {
		// The socket's end follows what wb-proxyd wrote before the bound.
		if err := sock.SetReadDeadline(time.Now().Add(wait)); err != nil {
			t.Fatal(err)
		}
		if _, err := sock.Read(make([]byte, fillSocket)); err != nil {
			break
		}
	}
	a.stream(genA, wire(1), 443, 2)
	h.expectStream()
}

// TestC02HandoffCloseDuringWrite closes wb-netd's end of the hand-off
// socket while wb-proxyd's write to a stream's socket waits on a wb-netd
// that doesn't read. The close ends the stream at once: the write fails
// well before its bound (S07-20-handoff-sockets, "`wb-proxyd`'s end").
func TestC02HandoffCloseDuringWrite(t *testing.T) {
	h, a := boundedVM(t, time.Hour)
	_ = a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	wrote := make(chan error, 1)
	go func() {
		_, err := s.Conn.Write(make([]byte, fillSocket))
		wrote <- err
	}()
	time.Sleep(50 * time.Millisecond) // let the write fill the socket
	_ = a.ch.Close()
	h.expectEvent("work", RuleHandoffSocketEnded, egressmsg.CheckPeerClosed)
	select {
	case err := <-wrote:
		if err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("the write = %v, want the close's error", err)
		}
	case <-time.After(wait):
		t.Fatal("the hand-off socket's close didn't end the write")
	}
}

// TestC02StreamHalfClose half-closes a stream's socket as a relay does
// when upstream ends. wb-netd's end reads the end of the stream, so it
// can send the guest a FIN, and the other way stays open: a byte from
// wb-netd still arrives and the stream hasn't ended
// (S07-05-stream-hand-off, "Resets"; S07-15-non-http-streams, "Raw TCP
// entries").
func TestC02StreamHalfClose(t *testing.T) {
	h, a := boundedVM(t, StreamWriteTimeout)
	sock := a.stream(genA, wire(1), 443, 1)
	s := h.expectStream()
	cw, ok := s.Conn.(interface{ CloseWrite() error })
	if !ok {
		t.Fatalf("Stream.Conn, a %T, can't half-close", s.Conn)
	}
	if err := cw.CloseWrite(); err != nil {
		t.Fatalf("CloseWrite: %v", err)
	}
	expectEOF(t, sock)
	if _, err := sock.Write([]byte("x")); err != nil {
		t.Fatalf("wb-netd's write after the half-close: %v", err)
	}
	if err := s.Conn.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Conn.Read(make([]byte, 1)); err != nil {
		t.Fatalf("read after the half-close: %v", err)
	}
	select {
	case <-s.Done():
		t.Fatal("the half-close ended the stream")
	default:
	}
}
