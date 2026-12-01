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
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	sc, ok := c.(syscall.Conn)
	if !ok {
		t.Fatalf("the connection is a %T", c)
	}
	if got, err := HungUp(sc); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("HungUp = %v, %v, want errors.ErrUnsupported", got, err)
	}
}
