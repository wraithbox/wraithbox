//go:build darwin || linux

package sockhangup

import (
	"errors"
	"fmt"
	"math"
	"os"
	"sync/atomic"
	"syscall"
	"time"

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

// wait duplicates rc's descriptor, close-on-exec, and waits on the
// duplicate in Go's network poller, so no thread blocks and rc's own
// reads and writes don't wait for it. Each time the poller reports the
// duplicate readable, wait polls it as hungUp does. The duplicate shares
// the socket's non-blocking flag, so os.NewFile adds it to the poller.
// When stop closes, a read deadline in the past ends the wait.
func wait(rc syscall.RawConn, stop <-chan struct{}) (bool, error) {
	dup := -1
	var dupErr error
	if err := rc.Control(func(fd uintptr) { dup, dupErr = unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 0) }); err != nil {
		return false, err
	}
	if dupErr != nil {
		return false, fmt.Errorf("duplicate the descriptor: %w", dupErr)
	}
	f := os.NewFile(uintptr(dup), "sockhangup")
	defer func() { _ = f.Close() }()
	frc, err := f.SyscallConn()
	if err != nil {
		return false, err
	}

	// The waker ends before wait returns: finished closes first, and
	// wait takes wakerDone.
	finished := make(chan struct{})
	wakerDone := make(chan struct{})
	var stopped atomic.Bool
	go func() {
		defer close(wakerDone)
		select {
		case <-stop:
			stopped.Store(true)
			_ = f.SetReadDeadline(time.Unix(1, 0))
		case <-finished:
		}
	}()

	var hup bool
	var opErr error
	err = frc.Read(func(fd uintptr) bool {
		hup, opErr = hungUp(fd)
		return hup || opErr != nil
	})
	close(finished)
	<-wakerDone
	switch {
	case opErr != nil:
		return false, opErr
	case hup:
		return true, nil
	case stopped.Load():
		return false, nil
	case err != nil:
		return false, fmt.Errorf("wait on the duplicate: %w", err)
	}
	return false, errors.New("the wait ended with no answer")
}
