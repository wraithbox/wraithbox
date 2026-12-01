// Package sockunread reports how many bytes the kernel holds for a
// connected socket that no read has taken yet (S12-01-platform-interfaces,
// "Socket receive queue"; S07-15-non-http-streams, "Upstream failures").
//
// wb-proxyd asks it after the read of a kept upstream connection timed
// out: a Go read under a deadline that has passed returns before it
// reaches the socket, and nothing else tells a quiet socket from a
// skipped read (I950).
//
// It is in internal/platform because the call is per OS
// (S12-01-platform-interfaces, "Rules"): getsockopt SO_NREAD on macOS,
// ioctl SIOCINQ on Linux and WSAIoctl FIONREAD on Windows, each through
// syscall.RawConn.Control.
package sockunread

import (
	"fmt"
	"syscall"
)

// Unread returns the number of bytes in c's kernel receive queue. It
// never reads, blocks or waits on a deadline. c must be a connected
// stream socket. An error means the count is unknown, and callers fail
// closed on it.
func Unread(c syscall.Conn) (int, error) {
	rc, err := c.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("sockunread: %w", err)
	}
	var n int
	var opErr error
	if err := rc.Control(func(fd uintptr) { n, opErr = unread(fd) }); err != nil {
		return 0, fmt.Errorf("sockunread: %w", err)
	}
	if opErr != nil {
		return 0, fmt.Errorf("sockunread: %w", opErr)
	}
	if n < 0 {
		return 0, fmt.Errorf("sockunread: the kernel reported %d unread bytes", n)
	}
	return n, nil
}
