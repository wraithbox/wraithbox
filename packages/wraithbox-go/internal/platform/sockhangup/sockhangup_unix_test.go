//go:build darwin || linux

package sockhangup

import (
	"net"
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// unixPair returns the two ends of an AF_UNIX SOCK_STREAM socketpair,
// as wb-netd makes for each stream (S07-05-stream-hand-off, "Streams").
func unixPair(t *testing.T) (ours, theirs *net.UnixConn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	return fileConn(t, fds[0], "ours"), fileConn(t, fds[1], "theirs")
}

func fileConn(t *testing.T, fd int, name string) *net.UnixConn {
	t.Helper()
	f := os.NewFile(uintptr(fd), name)
	defer func() { _ = f.Close() }()
	c, err := net.FileConn(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	uc, ok := c.(*net.UnixConn)
	if !ok {
		t.Fatalf("%s is a %T", name, c)
	}
	return uc
}

// TestHungUp is the platform contract test on macOS and Linux
// (S12-01-platform-interfaces, "Rules"): no hang-up while the peer is
// open or has only shut down its writes, with or without bytes waiting,
// and a hang-up once it closed, with or without bytes waiting either
// way.
func TestHungUp(t *testing.T) {
	cases := []struct {
		name string
		act  func(t *testing.T, ours, theirs *net.UnixConn)
		want bool
	}{
		{"open", func(*testing.T, *net.UnixConn, *net.UnixConn) {}, false},
		{"peer shut down its writes", func(t *testing.T, _, theirs *net.UnixConn) {
			mustDo(t, theirs.CloseWrite())
		}, false},
		{"peer sent bytes and shut down its writes", func(t *testing.T, _, theirs *net.UnixConn) {
			mustWrite(t, theirs)
			mustDo(t, theirs.CloseWrite())
		}, false},
		{"peer closed", func(t *testing.T, _, theirs *net.UnixConn) {
			mustDo(t, theirs.Close())
		}, true},
		{"peer shut down its writes and then closed", func(t *testing.T, _, theirs *net.UnixConn) {
			mustDo(t, theirs.CloseWrite())
			mustDo(t, theirs.Close())
		}, true},
		{"peer sent bytes and closed", func(t *testing.T, _, theirs *net.UnixConn) {
			mustWrite(t, theirs)
			mustDo(t, theirs.Close())
		}, true},
		{"peer closed with our bytes unread", func(t *testing.T, ours, theirs *net.UnixConn) {
			mustWrite(t, ours)
			mustDo(t, theirs.Close())
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ours, theirs := unixPair(t)
			tc.act(t, ours, theirs)
			got, err := HungUp(ours)
			if err != nil || got != tc.want {
				t.Fatalf("HungUp = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

// TestHungUpClosed: a socket that is closed itself is an error, not an
// answer, so a caller fails closed.
func TestHungUpClosed(t *testing.T) {
	ours, _ := unixPair(t)
	mustDo(t, ours.Close())
	if got, err := HungUp(ours); err == nil {
		t.Fatalf("HungUp on a closed socket = %v, nil, want an error", got)
	}
}

func mustWrite(t *testing.T, c *net.UnixConn) {
	t.Helper()
	if _, err := c.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestAnswer: POLLHUP and POLLERR, alone or together, are a hang-up, an
// open socket's POLLOUT isn't, and POLLNVAL is an error whatever else
// is set, so a caller fails closed.
func TestAnswer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		revents int16
		want    bool
		wantErr bool
	}{
		{"neither", unix.POLLOUT, false, false},
		{"POLLHUP", unix.POLLHUP, true, false},
		{"POLLERR alone", unix.POLLERR, true, false},
		{"both", unix.POLLHUP | unix.POLLERR, true, false},
		{"POLLNVAL", unix.POLLNVAL, false, true},
		{"POLLNVAL with POLLHUP", unix.POLLNVAL | unix.POLLHUP, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := answer(tc.revents)
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("answer(%#x) = %v, %v, want %v, error %v", tc.revents, got, err, tc.want, tc.wantErr)
			}
		})
	}
}
