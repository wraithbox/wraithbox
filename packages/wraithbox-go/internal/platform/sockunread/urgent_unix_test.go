//go:build darwin || linux

package sockunread

import "golang.org/x/sys/unix"

// sendUrgent sends b on the socket fd with MSG_OOB, as TCP urgent data.
func sendUrgent(fd uintptr, b []byte) error {
	return unix.Sendto(int(fd), b, unix.MSG_OOB, nil)
}
