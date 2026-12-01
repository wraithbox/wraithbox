package sockunread

import "golang.org/x/sys/unix"

// unread asks with ioctl SIOCINQ, the bytes in a TCP socket's receive
// queue. SIOCINQ counts only up to the urgent mark when urgent data is
// ahead and SO_OOBINLINE is off, so at the mark it returns 0 while a
// read skips the urgent byte and returns the bytes after it. So unread
// first asks ioctl SIOCATMARK and reports 1 at the mark (I950, the
// security review of PR #959, round 1, finding F1). SIOCATMARK goes
// first because the two calls aren't atomic: an urgent segment landing
// between them can move the mark, and a later SIOCATMARK would miss the
// first one. The kernel never takes an urgent pointer before rcv_nxt, so
// a 0 from SIOCINQ after "not at the mark" means nothing was unread
// when the count began (round 2, finding F4).
func unread(fd uintptr) (int, error) {
	atMark, err := unix.IoctlGetInt(int(fd), unix.SIOCATMARK)
	if err != nil {
		return 0, err
	}
	if atMark != 0 {
		return 1, nil
	}
	return unix.IoctlGetInt(int(fd), unix.SIOCINQ)
}
