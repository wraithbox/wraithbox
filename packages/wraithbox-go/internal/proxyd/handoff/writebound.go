package handoff

import (
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

// StreamWriteTimeout bounds each write to a stream's socket
// (S07-20-handoff-sockets, "Stream bounds"; SEC13-bounded-resources).
// When a whole write hasn't finished within it, the stream is reset with
// stream-write-timeout and its upstream connection closed. That covers a
// wb-netd that stops reading. The bound covers the whole write, not a
// time with no progress, and a write can span more than one of wb-netd's
// writes to the guest, so a guest that reads slowly enough can trip it
// too: the rule doesn't say which side stalled. It is longer than
// wb-netd's own bound on the guest, guest-write-timeout (60 s in
// internal/netd/handoff), as the spec asks, which gives wb-netd's reset
// of a guest that takes no byte, with the rule that names the guest, a
// head start but no guarantee to come first. A stream on which neither side sends has no write in
// progress, so it isn't bounded in time (S07-05-stream-hand-off,
// "Caps").
const StreamWriteTimeout = 90 * time.Second

// BoundWrites returns c with each write bounded by bound. When the bound
// passes before a write finishes, timedOut runs, unless it is nil, and
// the write returns the deadline's error. A caller's own write deadline, set with
// SetDeadline or SetWriteDeadline, still holds when it is earlier: a
// write it ends returns its error and timedOut doesn't run. CloseWrite
// half-closes c when c can. The receiver wraps each stream's socket
// with it (Stream.Conn), and the stream relays' tests wrap theirs the
// same way.
func BoundWrites(c net.Conn, bound time.Duration, timedOut func()) net.Conn {
	return &boundedConn{Conn: c, bound: bound, timedOut: timedOut}
}

// boundedConn is a stream's socket whose writes each end within a
// bound.
type boundedConn struct {
	net.Conn
	bound    time.Duration
	timedOut func()

	// writeMu makes the writes one at a time, as the socket does.
	writeMu sync.Mutex
	// mu guards the deadlines, which a caller can set while a write
	// runs.
	mu sync.Mutex
	// caller is the caller's write deadline, zero for none.
	caller time.Time
	// own is the bound's deadline of the write in progress, zero when
	// none runs.
	own time.Time
}

// Write writes b within the bound. When the bound passes first,
// timedOut runs, and Write returns the deadline's error.
func (c *boundedConn) Write(b []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	c.own = time.Now().Add(c.bound)
	err := c.applyLocked()
	c.mu.Unlock()
	if err != nil {
		return 0, err
	}
	n, err := c.Conn.Write(b)
	c.mu.Lock()
	ownFirst := c.ownFirstLocked()
	c.own = time.Time{}
	// The socket gets the caller's deadline back, zero for none, so the
	// bound's deadline doesn't outlive the write. A write the connection
	// makes on its own, such as the answer to a TLS KeyUpdate that
	// crypto/tls writes inside a read, would otherwise fail once the
	// bound passed (I980).
	restoreErr := c.applyLocked()
	c.mu.Unlock()
	if err == nil && restoreErr != nil {
		err = restoreErr
	}
	if err != nil && ownFirst && errors.Is(err, os.ErrDeadlineExceeded) && c.timedOut != nil {
		c.timedOut()
	}
	return n, err
}

// errNoHalfClose is CloseWrite's error on a connection that can't
// half-close.
var errNoHalfClose = errors.New("handoff: the stream's socket can't half-close")

// CloseWrite half-closes the socket, so wb-netd reads its end and sends
// the guest a FIN while the other way stays open
// (S07-05-stream-hand-off, "Resets"). The relays call it when upstream
// ends. Without it here, the embedded net.Conn would hide the socket's
// own CloseWrite.
func (c *boundedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return errNoHalfClose
}

// SetDeadline sets the read deadline and the caller's write deadline.
func (c *boundedConn) SetDeadline(t time.Time) error {
	if err := c.SetReadDeadline(t); err != nil {
		return err
	}
	return c.SetWriteDeadline(t)
}

// SetWriteDeadline sets the caller's write deadline. A write in progress
// keeps the earlier of it and its bound.
func (c *boundedConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.caller = t
	return c.applyLocked()
}

// applyLocked sets the socket's write deadline to the earlier of the
// caller's and the bound's of the write in progress. The caller holds
// mu.
func (c *boundedConn) applyLocked() error {
	d := c.caller
	if d.IsZero() || (!c.own.IsZero() && c.own.Before(d)) {
		d = c.own
	}
	return c.Conn.SetWriteDeadline(d)
}

// ownFirstLocked reports whether the bound's deadline is the one the
// socket has: no caller's deadline, or a later one. The caller holds mu.
func (c *boundedConn) ownFirstLocked() bool {
	return !c.own.IsZero() && (c.caller.IsZero() || c.own.Before(c.caller))
}
