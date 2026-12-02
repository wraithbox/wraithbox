//go:build darwin || linux

package sockhangup

import (
	"errors"
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

// hungUp polls fd once, with no wait, for POLLOUT, and reports POLLHUP.
// macOS sets POLLHUP only when the events asked include POLLOUT or
// POLLIN, and POLLIN would report it for a half-close too: its read
// filter's end of file. Asked for POLLOUT, it reports POLLHUP when the
// socket can't send any more, which on an AF_UNIX socket means the peer
// closed or this end shut down its writes. Linux reports POLLHUP
// whatever the events, when both directions are shut down, which the peer's close does and its
// shutdown of writes doesn't. POLLERR, an error pending on the socket,
// counts as a hang-up too: an end that can't be told from a close is
// taken as one (S12-01-platform-interfaces, "Socket hang-up"). POLLNVAL
// means fd isn't open.
func hungUp(fd uintptr) (bool, error) {
	if fd > math.MaxInt32 {
		return false, fmt.Errorf("descriptor %d doesn't fit poll's int32", fd)
	}
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT}}
	for {
		_, err := unix.Poll(fds, 0)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("poll: %w", err)
		}
		break
	}
	return answer(fds[0].Revents)
}

// answer reads poll's revents: POLLNVAL is an error, and POLLHUP or
// POLLERR is a hang-up.
func answer(revents int16) (bool, error) {
	if revents&unix.POLLNVAL != 0 {
		return false, errors.New("poll: the descriptor isn't open")
	}
	return revents&(unix.POLLHUP|unix.POLLERR) != 0, nil
}
