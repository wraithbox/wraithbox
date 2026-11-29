package http1

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"
)

// idleWatch is the read of a kept upstream connection while the stream
// waits for the guest's next request (S07-15-non-http-streams, "HTTP/1.1
// connections"; I869). Its goroutine is the only reader of up and ur
// until endIdleWatch returns. err is set before done closes.
type idleWatch struct {
	done chan struct{}
	err  error
}

// startIdleWatch starts watching the upstream connection after a
// response went to the guest whole, with the stream kept open. A byte
// the server sends now isn't the answer to any request: it stays in ur,
// and send refuses the next request with upstream-request-failed before
// it goes upstream. The server's close, or a failed read, closes the
// guest's stream at once with no answer, as the server's own idle close
// would, and net/http's Transport does.
//
// The watch reads no policy and touches neither inFlight nor the
// recompute check, so it can't race with a recompute: between requests
// that check passes, and a recompute's reset closes up, which ends the
// watch's read.
func (c *conn) startIdleWatch() {
	w := &idleWatch{done: make(chan struct{})}
	c.idle = w
	// The count is read here, not in the goroutine, since next changes
	// it while the watch runs.
	requests := c.requests
	go func() {
		defer close(w.done)
		_, w.err = c.ur.Peek(1)
		switch {
		case w.err == nil:
			c.h.log.LogAttrs(context.Background(), slog.LevelDebug, "upstream bytes while idle",
				streamAttrs(c.s.Inspected, slog.String("rule", RuleUpstreamRequestFailed),
					slog.String("detail", "the next request is refused"))...)
		case errors.Is(w.err, os.ErrDeadlineExceeded):
			// endIdleWatch stopped the watch.
		default:
			if c.ctl.Close() {
				c.h.closedQuietly(c.s.Inspected, "the server closed the kept upstream connection while the stream was idle", requests)
			}
		}
	}()
}

// endIdleWatch stops the watch, if one runs, and waits for its
// goroutine, so up and ur are this goroutine's again. A read deadline of
// now ends the watch's read, and a read timeout leaves a tls.Conn and
// the bufio.Reader usable. It returns the watch's error when the server
// closed or the read failed, after which the watch closed the stream,
// and nil when the watch saw bytes, which wait in ur, or was stopped.
//
// A byte that arrives as the watch stops is read as the start of the
// next response, as one the server sends just after the next request
// would be: nothing on the connection tells the two apart.
func (c *conn) endIdleWatch() error {
	w := c.idle
	if w == nil {
		return nil
	}
	c.idle = nil
	_ = c.up.SetReadDeadline(time.Now())
	<-w.done
	_ = c.up.SetReadDeadline(time.Time{})
	if w.err == nil || errors.Is(w.err, os.ErrDeadlineExceeded) {
		return nil
	}
	return w.err
}
