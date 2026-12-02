// Package sockhangup reports whether the peer of a connected AF_UNIX
// stream socket closed its end outright, rather than only shutting
// down its writes (S12-01-platform-interfaces, "Socket hang-up";
// S07-20-handoff-sockets, "Stream bounds").
//
// Both ends read as end of file to Go's net package. wb-proxyd asks it
// when the read of a stream's socket from wb-netd ends: a half-close is
// the guest's FIN and keeps the stream open, while a close ends the
// stream and its upstream connection (I807).
//
// Wait blocks until the peer closes, for a close that no read sees:
// after wb-netd's half-close, while the relay waits on upstream, or
// while the relay's write upstream blocks (I962).
//
// It is in internal/platform because the call is per OS
// (S12-01-platform-interfaces, "Rules"): poll for POLLOUT with no wait
// on macOS and Linux, through syscall.RawConn.Control, which reports
// POLLHUP once the peer closed. Wait asks the same poll each time Go's
// network poller reports a duplicate of the socket readable, which it
// does when bytes arrive, at a half-close and at a close. Windows
// refuses with errors.ErrUnsupported until Windows hosts hand off
// streams.
package sockhangup

import (
	"fmt"
	"syscall"
)

// HungUp reports whether the peer of c closed its end outright. It never
// reads, blocks or waits on a deadline. c must be a connected AF_UNIX
// stream socket whose own end hasn't shut down its writes: once it has,
// macOS reports a hang-up whatever the peer did, so the caller decides
// that case itself. An error means the answer is unknown, and callers
// fail closed on it.
func HungUp(c syscall.Conn) (bool, error) {
	rc, err := c.SyscallConn()
	if err != nil {
		return false, fmt.Errorf("sockhangup: %w", err)
	}
	var hup bool
	var opErr error
	if err := rc.Control(func(fd uintptr) { hup, opErr = hungUp(fd) }); err != nil {
		return false, fmt.Errorf("sockhangup: %w", err)
	}
	if opErr != nil {
		return false, fmt.Errorf("sockhangup: %w", opErr)
	}
	return hup, nil
}

// Wait blocks until the peer of c closed its end outright, and then
// returns true, or until stop closes, and then returns false. It asks
// the kernel as HungUp does, and has HungUp's conditions on c: once c's
// own end has shut down its writes, macOS reports a hang-up whatever the
// peer did. It never reads c, so it can run while another goroutine
// reads or writes c. It waits on a close-on-exec duplicate of c's
// descriptor, and holds that descriptor and one goroutine only while it
// runs: both are gone when it returns. While the duplicate is open, a
// Close of c doesn't close the socket. An error means the answer is
// unknown, and callers fail closed on it.
func Wait(c syscall.Conn, stop <-chan struct{}) (bool, error) {
	select {
	case <-stop:
		return false, nil
	default:
	}
	rc, err := c.SyscallConn()
	if err != nil {
		return false, fmt.Errorf("sockhangup: %w", err)
	}
	hup, err := wait(rc, stop)
	if err != nil {
		return false, fmt.Errorf("sockhangup: %w", err)
	}
	return hup, nil
}
