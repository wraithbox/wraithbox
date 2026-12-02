//go:build darwin || linux

package sockhangup

import (
	"net"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"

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

// waitResult is one Wait's answer.
type waitResult struct {
	hup bool
	err error
}

// startWait runs Wait on c until stop closes, and returns its answer's
// channel.
func startWait(c *net.UnixConn, stop <-chan struct{}) <-chan waitResult {
	got := make(chan waitResult, 1)
	go func() {
		hup, err := Wait(c, stop)
		got <- waitResult{hup, err}
	}()
	return got
}

// wantNoAnswer checks Wait hasn't returned within a short while.
func wantNoAnswer(t *testing.T, got <-chan waitResult, after string) {
	t.Helper()
	select {
	case r := <-got:
		t.Fatalf("Wait returned %v, %v after %s, want it to wait", r.hup, r.err, after)
	case <-time.After(100 * time.Millisecond):
	}
}

// wantAnswer checks Wait returns hup with no error.
func wantAnswer(t *testing.T, got <-chan waitResult, hup bool) {
	t.Helper()
	select {
	case r := <-got:
		if r.err != nil || r.hup != hup {
			t.Fatalf("Wait = %v, %v, want %v", r.hup, r.err, hup)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Wait didn't return")
	}
}

// TestWait is the blocking wait's contract test on macOS and Linux
// (S12-01-platform-interfaces, "Socket hang-up"; I962): it waits while
// the peer is open, sends bytes no one reads, or shuts down its writes,
// and returns true once the peer closes, also after a half-close and
// with our bytes unread.
func TestWait(t *testing.T) {
	cases := []struct {
		name   string
		before func(t *testing.T, ours, theirs *net.UnixConn)
	}{
		{"open", func(*testing.T, *net.UnixConn, *net.UnixConn) {}},
		{"peer sent bytes no one reads", func(t *testing.T, _, theirs *net.UnixConn) {
			mustWrite(t, theirs)
		}},
		{"peer shut down its writes", func(t *testing.T, _, theirs *net.UnixConn) {
			mustDo(t, theirs.CloseWrite())
		}},
		{"our bytes unread", func(t *testing.T, ours, _ *net.UnixConn) {
			mustWrite(t, ours)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ours, theirs := unixPair(t)
			got := startWait(ours, make(chan struct{}))
			tc.before(t, ours, theirs)
			wantNoAnswer(t, got, tc.name)
			mustWrite(t, ours)
			wantNoAnswer(t, got, "our bytes")
			mustDo(t, theirs.Close())
			wantAnswer(t, got, true)
		})
	}
}

// TestWaitClosedBefore: a peer that closed before the call is a hang-up
// at once.
func TestWaitClosedBefore(t *testing.T) {
	ours, theirs := unixPair(t)
	mustDo(t, theirs.Close())
	wantAnswer(t, startWait(ours, make(chan struct{})), true)
}

// TestWaitStop: closing stop ends the wait with false, and a stop
// closed before the call returns at once.
func TestWaitStop(t *testing.T) {
	ours, _ := unixPair(t)
	stop := make(chan struct{})
	got := startWait(ours, stop)
	wantNoAnswer(t, got, "the call")
	close(stop)
	wantAnswer(t, got, false)
	wantAnswer(t, startWait(ours, stop), false)
}

// TestWaitClosed: a socket that is closed itself is an error, as for
// HungUp.
func TestWaitClosed(t *testing.T) {
	ours, _ := unixPair(t)
	mustDo(t, ours.Close())
	if hup, err := Wait(ours, make(chan struct{})); err == nil {
		t.Fatalf("Wait on a closed socket = %v, nil, want an error", hup)
	}
}

// TestWaitLeavesNothing: once Wait returns, by a hang-up or by stop, the
// duplicate descriptor is closed and its goroutine has ended, so a
// stream's wait holds neither past its end (I962).
func TestWaitLeavesNothing(t *testing.T) {
	for _, byStop := range []bool{false, true} {
		ours, theirs := unixPair(t)
		fds, goroutines := openDescriptors(t), runtime.NumGoroutine()
		stop := make(chan struct{})
		got := startWait(ours, stop)
		wantNoAnswer(t, got, "the call")
		if byStop {
			close(stop)
		} else {
			mustDo(t, theirs.Close())
		}
		wantAnswer(t, got, !byStop)
		if after := openDescriptors(t); after != fds-boolInt(!byStop) {
			t.Errorf("stop %v: %d descriptors open after Wait, want %d", byStop, after, fds-boolInt(!byStop))
		}
		// startWait's own goroutine ends just after it hands the answer
		// over, so the count may take a moment to come down.
		after := runtime.NumGoroutine()
		for end := time.Now().Add(time.Second); after > goroutines && time.Now().Before(end); after = runtime.NumGoroutine() {
			runtime.Gosched()
		}
		if after > goroutines {
			t.Errorf("stop %v: %d goroutines after Wait, %d before", byStop, after, goroutines)
		}
	}
}

// boolInt is 1 for true: the peer's own descriptor, which the test
// closes.
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// openDescriptors counts the process's open descriptors.
func openDescriptors(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}
