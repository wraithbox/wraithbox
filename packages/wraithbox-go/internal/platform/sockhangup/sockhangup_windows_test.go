package sockhangup

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

// TestHungUpUnsupported: Windows refuses with errors.ErrUnsupported,
// which callers fail closed on (S12-01-platform-interfaces, "Socket
// hang-up").
func TestHungUpUnsupported(t *testing.T) {
	sc := tcpConn(t)
	if got, err := HungUp(sc); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("HungUp = %v, %v, want errors.ErrUnsupported", got, err)
	}
}

// TestWaitUnsupported: the blocking wait refuses too, at once, so every
// raw or pass relay on Windows ends as soon as it starts, reset with
// stream-hangup-wait-failed (S12-01-platform-interfaces, "Socket
// hang-up").
func TestWaitUnsupported(t *testing.T) {
	sc := tcpConn(t)
	if got, err := Wait(sc, make(chan struct{})); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("Wait = %v, %v, want errors.ErrUnsupported", got, err)
	}
}

// tcpConn returns one end of a loopback TCP connection, closed when the
// test ends.
func tcpConn(t *testing.T) syscall.Conn {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	sc, ok := c.(syscall.Conn)
	if !ok {
		t.Fatalf("the connection is a %T", c)
	}
	return sc
}
