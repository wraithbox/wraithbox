package sockunread

import "golang.org/x/sys/unix"

// unread asks with getsockopt SO_NREAD rather than ioctl FIONREAD: a
// Seatbelt profile that denies everything still allows it on the
// process's own sockets (TestUnreadConfined).
func unread(fd uintptr) (int, error) {
	return unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_NREAD)
}
