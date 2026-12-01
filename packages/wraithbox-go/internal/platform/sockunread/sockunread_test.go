package sockunread

import (
	"io"
	"net"
	"testing"
	"time"
)

// tcpPair returns the two ends of a loopback TCP connection.
func tcpPair(t *testing.T) (ours, theirs *net.TCPConn) {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(); _ = s.Close() })
	ours, okOurs := c.(*net.TCPConn)
	theirs, okTheirs := s.(*net.TCPConn)
	if !okOurs || !okTheirs {
		t.Fatalf("the ends are a %T and a %T", c, s)
	}
	return ours, theirs
}

// waitUnread waits up to 10 seconds for c to hold want unread bytes,
// since sent bytes arrive after the write returns.
func waitUnread(t *testing.T, c *net.TCPConn, want int) {
	t.Helper()
	var n int
	var err error
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		n, err = Unread(c)
		if err != nil || n == want {
			break
		}
	}
	if err != nil || n != want {
		t.Fatalf("Unread = %d, %v, want %d", n, err, want)
	}
}

// TestUnread is the platform contract test, the same on each OS
// (S12-01-platform-interfaces, "Rules"): the count is 0 with nothing
// sent, the bytes sent once they arrive, and 0 again after a full read.
func TestUnread(t *testing.T) {
	ours, theirs := tcpPair(t)
	if n, err := Unread(ours); err != nil || n != 0 {
		t.Fatalf("Unread with nothing sent = %d, %v, want 0", n, err)
	}
	sent := []byte("seventeen bytes!!")
	if _, err := theirs.Write(sent); err != nil {
		t.Fatal(err)
	}
	waitUnread(t, ours, len(sent))
	// The count doesn't read: it is the same when asked again.
	waitUnread(t, ours, len(sent))
	if _, err := io.ReadFull(ours, make([]byte, len(sent))); err != nil {
		t.Fatal(err)
	}
	if n, err := Unread(ours); err != nil || n != 0 {
		t.Fatalf("Unread after a full read = %d, %v, want 0", n, err)
	}
}

// TestUnreadUrgent: the peer sends a TCP urgent byte and then stream
// bytes. A read skips the urgent byte and returns the stream bytes, so
// Unread must not count 0 while they wait. Linux's SIOCINQ counts only up
// to the urgent mark (I950, the security review of PR #959, round 1,
// finding F1).
func TestUnreadUrgent(t *testing.T) {
	ours, theirs := tcpPair(t)
	rc, err := theirs.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var sendErr error
	if err := rc.Control(func(fd uintptr) { sendErr = sendUrgent(fd, []byte("X")) }); err != nil {
		t.Fatal(err)
	}
	if sendErr != nil {
		t.Fatal(sendErr)
	}
	stale := []byte("stale")
	if _, err := theirs.Write(stale); err != nil {
		t.Fatal(err)
	}
	// The stream bytes arrive soon after the write, and from then on a
	// read returns them, so the count must not stay 0.
	var n int
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if n, err = Unread(ours); err != nil || n != 0 {
			break
		}
	}
	if err != nil || n == 0 {
		t.Fatalf("Unread with urgent and stream bytes sent = %d, %v, want more than 0", n, err)
	}
	_ = ours.SetReadDeadline(time.Now().Add(10 * time.Second))
	if got, err := ours.Read(make([]byte, 16)); err != nil || got == 0 {
		t.Fatalf("read after the urgent byte = %d, %v, want the stream bytes", got, err)
	}
}

// TestUnreadClosed: a closed socket is an error, never a count, so a
// caller fails closed.
func TestUnreadClosed(t *testing.T) {
	ours, _ := tcpPair(t)
	_ = ours.Close()
	if n, err := Unread(ours); err == nil {
		t.Fatalf("Unread on a closed socket = %d, want an error", n)
	}
}
