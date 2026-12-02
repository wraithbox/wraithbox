package handoff

import (
	"errors"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"syscall"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sockhangup"
)

// ErrPeerClosed is a read's end of file on a stream's socket when wb-netd
// closed its end outright, not only half-closed it for the guest's FIN.
// It wraps io.EOF, so a reader that only looks for the end still sees
// one. A relay that half-closes upstream at the guest's end checks for
// it first, and closes the stream and its upstream connection instead
// (S07-20-handoff-sockets, "Stream bounds"; I807).
var ErrPeerClosed = fmt.Errorf("handoff: wb-netd closed the stream's socket: %w", io.EOF)

// errNotSocket is the hang-up check's error on a connection that isn't
// a socket, so it fails closed.
var errNotSocket = errors.New("handoff: the stream's connection isn't a socket")

// WatchHangUp returns c with reads that end with ErrPeerClosed rather
// than io.EOF when wb-netd closed its end of the stream's socket
// outright. At each end of file it asks the kernel whether the peer
// hung up (internal/platform/sockhangup). When the check fails, the
// read ends with ErrPeerClosed too, wrapping the check's error: an end
// that can't be told from a close is taken as one, and the stream
// closes (fail closed). Once our own end has shut down its writes with
// CloseWrite, an end of file is io.EOF: both ways are done, and the
// stream ends as a close would end it. The receiver wraps each stream's
// socket with it, inside BoundWrites (Stream.Conn), and the stream
// relays' socketpair tests wrap theirs the same way.
func WatchHangUp(c net.Conn) net.Conn {
	h := &hangUpConn{Conn: c}
	if sc, ok := c.(syscall.Conn); ok {
		h.check = func() (bool, error) { return sockhangup.HungUp(sc) }
	} else {
		h.check = func() (bool, error) { return false, errNotSocket }
	}
	return h
}

// hangUpConn is a stream's socket whose end of file says whether
// wb-netd closed its end outright.
type hangUpConn struct {
	net.Conn
	// check reports whether the peer hung up.
	check func() (bool, error)
	// shut is set before our own end shuts down its writes.
	shut atomic.Bool
}

// Read reads from the socket. At end of file it returns ErrPeerClosed
// when wb-netd closed its end, and io.EOF when it only half-closed it.
// A reset, which wb-netd's close can give when it left bytes unread, is
// ErrPeerClosed too, wrapping the reset, whatever our end did.
func (c *hangUpConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	switch {
	case errors.Is(err, syscall.ECONNRESET):
		return n, fmt.Errorf("%w (%w)", ErrPeerClosed, err)
	case errors.Is(err, io.EOF):
		return n, c.endOfFile()
	}
	return n, err
}

// endOfFile asks whether wb-netd hung up, and then whether our own end
// shut down its writes. In that order a CloseWrite that races the check
// is always seen: shut is set before the shutdown, so a hang-up the
// check saw because of our own shutdown finds shut set. Our own
// shutdown makes macOS report a hang-up whatever wb-netd did
// (sockhangup.HungUp).
func (c *hangUpConn) endOfFile() error {
	hup, err := c.check()
	switch {
	case c.shut.Load():
		return io.EOF
	case err != nil:
		return fmt.Errorf("%w (the hang-up check failed: %w)", ErrPeerClosed, err)
	case hup:
		return ErrPeerClosed
	}
	return io.EOF
}

// errNotWatched is WaitPeerClosed's error on a connection WatchHangUp
// didn't return, so it fails closed.
var errNotWatched = errors.New("handoff: the stream's connection isn't watched for a hang-up")

// ErrHangUpWaitFailed is WaitPeerClosed's error when the wait couldn't
// run or failed: the descriptor couldn't be duplicated, as when
// wb-proxyd's descriptor table is full, the poll failed, or the
// platform can't wait (Windows). Neither side ended the stream, so it
// isn't ErrPeerClosed. The relay resets the stream and records it with
// RuleHangUpWaitFailed (fail closed; S07-20-handoff-sockets, "Stream
// bounds" and "Audit").
var ErrHangUpWaitFailed = errors.New("handoff: the wait for wb-netd's close of the stream's socket failed")

// WaitPeerClosed blocks until wb-netd closes its end of c outright, and
// then returns ErrPeerClosed, or until done closes, and then returns
// nil. c is a connection WatchHangUp returned. It never reads c: it is
// for a close that no read sees, after wb-netd's half-close while
// upstream is silent, or while the relay's write upstream blocks
// (S07-20-handoff-sockets, "Stream bounds"; I962). When the wait fails,
// it returns ErrHangUpWaitFailed, wrapping the failure, so the stream
// ends (fail closed). Once our own end has shut down its writes, it
// returns nil: macOS then reports a hang-up whatever wb-netd did, and
// the relay's read of c sees the end, as endOfFile says. It holds a
// duplicate of the socket's descriptor and one goroutine while it waits
// (sockhangup.Wait), and neither once it returns.
func WaitPeerClosed(c net.Conn, done <-chan struct{}) error {
	h, ok := c.(*hangUpConn)
	if !ok {
		return fmt.Errorf("%w: %w", ErrHangUpWaitFailed, errNotWatched)
	}
	sc, ok := h.Conn.(syscall.Conn)
	if !ok {
		return fmt.Errorf("%w: %w", ErrHangUpWaitFailed, errNotSocket)
	}
	hup, err := sockhangup.Wait(sc, done)
	switch {
	case h.shut.Load() || isDone(done):
		return nil
	case err != nil:
		return fmt.Errorf("%w: %w", ErrHangUpWaitFailed, err)
	case hup:
		return ErrPeerClosed
	}
	return nil
}

// isDone reports whether done is closed.
func isDone(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// CloseWrite half-closes the socket, and marks our end as shut first.
func (c *hangUpConn) CloseWrite() error {
	c.shut.Store(true)
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return errNoHalfClose
}
