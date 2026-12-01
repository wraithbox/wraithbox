package sockunread

import "golang.org/x/sys/unix"

// unread asks with ioctl SIOCINQ, the bytes in a TCP socket's receive
// queue.
func unread(fd uintptr) (int, error) {
	return unix.IoctlGetInt(int(fd), unix.SIOCINQ)
}
