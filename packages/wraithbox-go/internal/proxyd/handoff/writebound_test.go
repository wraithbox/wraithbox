package handoff

import (
	"io"
	"net"
	"testing"
	"time"

	netdSide "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
)

// TestStreamWriteTimeoutAfterNetd keeps wb-proxyd's bound on a stream's
// writes longer than wb-netd's on the guest's writes, as
// S07-20-handoff-sockets, "Stream bounds", asks.
func TestStreamWriteTimeoutAfterNetd(t *testing.T) {
	if StreamWriteTimeout <= netdSide.GuestWriteTimeout {
		t.Errorf("StreamWriteTimeout %v isn't longer than wb-netd's GuestWriteTimeout %v",
			StreamWriteTimeout, netdSide.GuestWriteTimeout)
	}
}

// TestBoundWritesRestoresDeadline: once a bounded write finished, the
// connection has the caller's write deadline back, here none, so a
// write the connection makes on its own after the bound passed, as
// crypto/tls answers a KeyUpdate inside a read, still succeeds (I980).
func TestBoundWritesRestoresDeadline(t *testing.T) {
	inner, peer := net.Pipe()
	t.Cleanup(func() { _ = inner.Close(); _ = peer.Close() })
	go func() { _, _ = io.Copy(io.Discard, peer) }()
	const bound = 20 * time.Millisecond
	timedOut := false
	c := BoundWrites(inner, bound, func() { timedOut = true })
	if _, err := c.Write([]byte("frame")); err != nil {
		t.Fatalf("bounded write: %v", err)
	}
	time.Sleep(3 * bound)
	if _, err := inner.Write([]byte("key update")); err != nil {
		t.Errorf("the connection's own write after the bound passed: %v", err)
	}
	if _, err := c.Write([]byte("frame")); err != nil {
		t.Errorf("a later bounded write: %v", err)
	}
	if timedOut {
		t.Error("timedOut ran for writes that finished")
	}
}
