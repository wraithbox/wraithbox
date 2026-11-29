package handoff

import (
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

// StreamWriteTimeout bounds each write to a stream's socket
// (S07-20-handoff-sockets, "Stream bounds"; SEC13-bounded-resources). A
// wb-netd that takes no byte of a write within it has stopped reading
// the stream, and the stream is reset with stream-write-timeout and its
// upstream connection closed. It is longer than wb-netd's own bound on
// the guest, guest-write-timeout (60 s in internal/netd/handoff), so a
// guest that advertises a zero window is reset by wb-netd first, with
// the rule that names the guest, and this bound catches a wb-netd that
// stalls on its own. A stream on which neither side sends has no write
// in progress, so it isn't bounded in time (S07-05-stream-hand-off,
// "Caps").
const StreamWriteTimeout = 90 * time.Second

// boundedConn is a stream's socket whose writes each end within a
// bound. A caller's own write deadline, set with SetDeadline or
// SetWriteDeadline, still holds when it is earlier: a write it ends
// returns its error and doesn't reset the stream.
type boundedConn struct {
	net.Conn
	s     *Stream
	bound time.Duration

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

func newBoundedConn(c net.Conn, s *Stream, bound time.Duration) *boundedConn {
	return &boundedConn{Conn: c, s: s, bound: bound}
}

// Write writes b within the bound. When the bound passes first, the
// stream ends with stream-write-timeout, and Write returns the
// deadline's error.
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
	c.mu.Unlock()
	if err != nil && ownFirst && errors.Is(err, os.ErrDeadlineExceeded) {
		c.s.writeTimedOut(c.bound)
	}
	return n, err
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
