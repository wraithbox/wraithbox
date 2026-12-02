package handoff

import (
	"errors"
	"io"
	"net"
	"syscall"
	"testing"
)

// endOfFileAfter returns a hangUpConn over one end of a net.Pipe whose
// other end closed, so its next read is an end of file, with check as
// its hang-up check.
func endOfFileAfter(t *testing.T, check func() (bool, error)) *hangUpConn {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close() })
	_ = b.Close()
	return &hangUpConn{Conn: a, check: check}
}

// TestHangUpEndOfFile: an end of file is ErrPeerClosed when the check
// saw wb-netd hang up, and io.EOF when it didn't. A check that fails is
// taken as a hang-up, so the stream closes rather than staying open on
// an end nobody could tell (fail closed). Once our end shut down its
// writes, an end of file is io.EOF whatever the check says.
func TestHangUpEndOfFile(t *testing.T) {
	failed := errors.New("poll failed")
	for _, tc := range []struct {
		name   string
		hup    bool
		err    error
		shut   bool
		closed bool // the read ends with ErrPeerClosed, not io.EOF
	}{
		{name: "half-close"},
		{name: "close", hup: true, closed: true},
		{name: "the check failed", err: failed, closed: true},
		{name: "our end shut down, close", hup: true, shut: true},
		{name: "our end shut down, the check failed", err: failed, shut: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := endOfFileAfter(t, func() (bool, error) { return tc.hup, tc.err })
			if tc.shut {
				// A pipe can't half-close, but the mark comes first.
				if err := c.CloseWrite(); !errors.Is(err, errNoHalfClose) {
					t.Fatalf("CloseWrite = %v, want errNoHalfClose", err)
				}
			}
			_, err := c.Read(make([]byte, 1))
			wantEnd(t, err, tc.closed, tc.err)
		})
	}
}

// wantEnd checks a read's error is an end of file, ErrPeerClosed when
// closed is true, and naming the check's error checkErr when that isn't
// nil.
func wantEnd(t *testing.T, err error, closed bool, checkErr error) {
	t.Helper()
	switch {
	case !errors.Is(err, io.EOF):
		t.Fatalf("Read = %v, which isn't an end of file", err)
	case errors.Is(err, ErrPeerClosed) != closed:
		t.Fatalf("Read = %v; ErrPeerClosed: %v, want %v", err, !closed, closed)
	case closed && checkErr != nil && !errors.Is(err, checkErr):
		t.Fatalf("Read = %v, which doesn't name the check's error", err)
	}
}

// TestHangUpNotSocket: a connection that isn't a socket can't be
// checked, so its end of file is ErrPeerClosed (fail closed).
func TestHangUpNotSocket(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close() })
	c := WatchHangUp(a)
	_ = b.Close()
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, ErrPeerClosed) || !errors.Is(err, errNotSocket) {
		t.Fatalf("Read = %v, want ErrPeerClosed naming errNotSocket", err)
	}
}

// TestWaitPeerClosedFailsClosed: a connection WatchHangUp didn't return,
// or one that isn't a socket, can't be waited on, so the wait returns
// ErrHangUpWaitFailed naming why, and the relay resets the stream (fail
// closed, I962). It isn't ErrPeerClosed: wb-netd didn't close.
func TestWaitPeerClosedFailsClosed(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	open := make(chan struct{})
	for _, tc := range []struct {
		name string
		c    net.Conn
		want error
	}{
		{"not watched", a, errNotWatched},
		{"not a socket", WatchHangUp(a), errNotSocket},
	} {
		err := WaitPeerClosed(tc.c, open)
		if !errors.Is(err, ErrHangUpWaitFailed) || !errors.Is(err, tc.want) || errors.Is(err, ErrPeerClosed) {
			t.Errorf("%s: WaitPeerClosed = %v, want ErrHangUpWaitFailed naming %v", tc.name, err, tc.want)
		}
	}
}

// TestHangUpPassesReads: bytes and errors other than an end of file
// pass unchanged, and the check doesn't run for them.
func TestHangUpPassesReads(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	c := &hangUpConn{Conn: a, check: func() (bool, error) {
		t.Error("the check ran without an end of file")
		return true, nil
	}}
	go func() { _, _ = b.Write([]byte("x")) }()
	buf := make([]byte, 1)
	if n, err := c.Read(buf); n != 1 || err != nil || buf[0] != 'x' {
		t.Fatalf("Read = %d, %v, %q", n, err, buf[:n])
	}
	_ = a.Close()
	if _, err := c.Read(buf); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("Read after our close = %v, want io.ErrClosedPipe", err)
	}
}

// resetConn is a connection whose reads fail with a reset.
type resetConn struct{ net.Conn }

func (resetConn) Read([]byte) (int, error) {
	return 0, &net.OpError{Op: "read", Net: "unix", Err: syscall.ECONNRESET}
}

// TestHangUpReset: a reset on the stream's socket is ErrPeerClosed,
// naming the reset, even after our end shut down its writes, and the
// check doesn't run for it.
func TestHangUpReset(t *testing.T) {
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	c := &hangUpConn{Conn: resetConn{a}, check: func() (bool, error) {
		t.Error("the check ran for a reset")
		return false, nil
	}}
	_ = c.CloseWrite()
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, ErrPeerClosed) || !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("Read = %v, want ErrPeerClosed naming ECONNRESET", err)
	}
}
