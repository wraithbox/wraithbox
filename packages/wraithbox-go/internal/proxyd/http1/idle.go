package http1

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// idleWatch is the read of a kept upstream connection while the stream
// waits for the guest's next request (S07-15-non-http-streams, "HTTP/1.1
// connections"; I869). Its goroutine is the only reader of up and ur
// until stopIdleWatch returns. err is set before done closes.
type idleWatch struct {
	done chan struct{}
	err  error
}

// The states of conn.idleState.
const (
	// idleBusy: no watch runs, or the next request's first byte has
	// arrived. Only that request's handling, a recompute, the VM's end
	// or a write bound ends the stream now, each with its rule, so a
	// refusal is never left without its record (SEC10-audit; I498, the
	// security review of PR #879, round 1, finding F2).
	idleBusy int32 = iota
	// idleWaiting: the watch runs and no byte of a request has arrived.
	// The watch may close the stream at the server's close.
	idleWaiting
	// idleEnded: the watch closed the stream at the server's close before
	// a request's first byte arrived.
	idleEnded
)

// startIdleWatch starts watching the upstream connection after a
// response went to the guest whole, with the stream kept open. A byte
// the server sends now isn't the answer to any request: it stays in ur,
// and send refuses the next request with upstream-request-failed before
// it goes upstream. The server's close, or a failed read, closes the
// guest's stream with no answer and upstream-idle-close, as the server's
// own idle close would and net/http's Transport does, unless the next
// request's first byte has arrived. Then the watch only records it, and
// send ends the stream.
//
// The watch reads no policy and touches neither inFlight nor the
// recompute check, so it can't race with a recompute: between requests
// that check passes, and a recompute's reset closes up, which ends the
// watch's read.
func (c *conn) startIdleWatch() {
	w := &idleWatch{done: make(chan struct{})}
	c.idle = w
	// A request the guest sent with the last one has its first byte in gr
	// already, so it has claimed the stream (I498, PR #879, round 1,
	// finding F2). The watch still runs, and checkIdle reads after it.
	if c.gr.Buffered() > 0 {
		c.idleState.Store(idleBusy)
	} else {
		c.idleState.Store(idleWaiting)
	}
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
					slog.String("decision", decisionRefuseNext))...)
		case errors.Is(w.err, os.ErrDeadlineExceeded):
			// stopIdleWatch stopped the watch.
		case c.idleState.CompareAndSwap(idleWaiting, idleEnded):
			c.closeServerIdle(requests)
		}
	}()
}

// claimIdle marks that the next request's first byte has arrived, and
// reports false when the watch closed the stream first.
func (c *conn) claimIdle() bool {
	c.idleState.CompareAndSwap(idleWaiting, idleBusy)
	return c.idleState.Load() != idleEnded
}

// stopIdleWatch stops the watch, if one runs, and waits for its
// goroutine, so up and ur are this goroutine's again. A read deadline of
// now ends the watch's read, and a read timeout leaves a tls.Conn and
// the bufio.Reader usable. It returns the watch's error: nil when no
// watch ran or it saw bytes, which wait in ur.
func (c *conn) stopIdleWatch() error {
	w := c.idle
	if w == nil {
		return nil
	}
	c.idle = nil
	c.idleState.Store(idleBusy)
	_ = c.up.SetReadDeadline(time.Now())
	<-w.done
	_ = c.up.SetReadDeadline(time.Time{})
	return w.err
}

// errProbeLate is a probe before a later request whose deadline passed
// each time before its read began (checkIdle).
var errProbeLate = errors.New("http1: the kept connection could not be read before the request")

// upstreamQuiet checks the kept upstream connection before a later
// request goes on it, and reports whether the request may go. When it
// reports false, the stream has its answer or has closed.
func (c *conn) upstreamQuiet() bool {
	err := c.checkIdle()
	switch {
	case errors.Is(err, errProbeLate):
		// Bytes in the socket may be unread, and they would be read as the
		// answer to this request, so it fails closed (I948).
		c.refuse(&httpreq.Refusal{
			Status: http.StatusBadGateway, Rule: RuleUpstreamRequestFailed,
			Detail: "the kept connection could not be read before the request",
		})
	case err != nil:
		// The server closed the kept connection after this request's first
		// byte, which the idle watch only records, or its probe saw the
		// close: the stream ends here with no answer.
		c.closeServerIdle(c.requests)
	case c.ur.Buffered() > 0:
		// Bytes the server sent after its last response, read along with
		// it or by the idle watch or its probe since, would be read as the
		// answer to this request, so it is refused and goes nowhere, as
		// net/http's Transport closes a connection with an unsolicited
		// response (I498, the code reviews of PR #812, round 2, finding
		// F11, and round 3, finding F19; I869).
		c.refuse(&httpreq.Refusal{
			Status: http.StatusBadGateway, Rule: RuleUpstreamRequestFailed,
			Detail: "the server sent bytes after its last response",
		})
	default:
		return true
	}
	return false
}

// checkIdle stops the watch before a later request goes upstream, and
// returns an error when the server closed the connection or its read
// failed since the last response. Bytes the server sent are left in ur.
//
// A Go read under a deadline that has passed returns before it reads,
// so a watch stopped before its goroutine read saw nothing, as for a
// pipelined request. Its timeout is followed by a probe: one more read
// under a deadline IdleProbe ahead, which takes what is in the socket
// (I498, the reviews of PR #879, round 1, finding F1). The same holds for
// the probe: when the process waits to run past the probe's deadline
// before the read begins, the read returns at once and saw nothing. So a
// probe that began with less than half of IdleProbe left is made again,
// at most probeTries times, and then checkIdle returns errProbeLate
// (I948). The half leaves a wait after the clock's reading room to pass
// unnoticed only when it is half of IdleProbe or more.
//
// What holds afterwards: every byte in the socket when the probe read is
// in ur, or its error returned. Bytes not in the socket by then, sent as
// the request goes, or the rest of a TLS record that hasn't arrived
// within IdleProbe, are read as the start of the response: nothing on
// the connection tells them from it. Neither does a wait to run that
// begins after the clock's reading and lasts until the deadline passed:
// Go doesn't tell whether its read reached the socket
// (S07-15-non-http-streams, "Upstream failures").
func (c *conn) checkIdle() error {
	err := c.stopIdleWatch()
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		return err
	}
	for range probeTries {
		deadline := c.h.now().Add(IdleProbe)
		_ = c.up.SetReadDeadline(deadline)
		began := c.h.now()
		_, err = c.ur.Peek(1)
		_ = c.up.SetReadDeadline(time.Time{})
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			return err
		}
		if began.Add(IdleProbe / 2).Before(deadline) {
			return nil
		}
		c.h.log.LogAttrs(context.Background(), slog.LevelDebug, "idle probe began late",
			streamAttrs(c.s.Inspected, slog.Duration("left", deadline.Sub(began)))...)
	}
	return errProbeLate
}

// closeServerIdle closes the stream with no answer when the server
// closed its kept connection before any byte of a response, and logs it
// with upstream-idle-close. The guest's client retries on a new stream,
// as after the server's own idle close (S07-15-non-http-streams,
// "HTTP/1.1 connections").
func (c *conn) closeServerIdle(requests int) {
	if !c.ctl.Close() {
		return
	}
	c.h.log.LogAttrs(context.Background(), slog.LevelInfo, "inspected stream closed",
		append([]slog.Attr{slog.String("rule", RuleUpstreamIdleClose), slog.String("decision", decisionClose)},
			streamAttrs(c.s.Inspected, slog.Int("requests", requests))...)...)
}
