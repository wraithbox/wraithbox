package sockunread

import "golang.org/x/sys/unix"

// unread asks with ioctl SIOCINQ, the bytes in a TCP socket's receive
// queue. SIOCINQ counts only up to the urgent mark when urgent data is
// ahead and SO_OOBINLINE is off, so at the mark it returns 0 while a
// read skips the urgent byte and returns the bytes after it. So at the
// mark, asked with ioctl SIOCATMARK, unread reports 1 (I950, the
// security review of PR #959, round 1, finding F1).
func unread(fd uintptr) (int, error) {
	n, err := unix.IoctlGetInt(int(fd), unix.SIOCINQ)
	if err != nil || n != 0 {
		return n, err
	}
	atMark, err := unix.IoctlGetInt(int(fd), unix.SIOCATMARK)
	if err != nil {
		return 0, err
	}
	if atMark != 0 {
		return 1, nil
	}
	return 0, nil
}
