package http1

import (
	"io"
	"log/slog"
	"sync/atomic"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
)

// relay copies the bytes of an allowed WebSocket both ways unchanged,
// the bytes either side sent behind its head first, until either side
// ends. Then it closes the stream, which closes the upstream connection
// and ends the other way. A recompute that no longer allows the request
// ends the stream through the check upgrade registered.
//
// Each write upstream is bounded by the handler's write bound,
// UpstreamWriteTimeout, as each later write of a request is. An
// upstream that stops reading while the guest sends would otherwise
// block the copy toward it, and the relay would see neither wb-netd's
// close of the stream's socket nor the guest's end, so the stream would
// hold its place under the caps (S07-20-handoff-sockets, "Stream
// bounds"; SEC13-bounded-resources; I980). When the bound passes, its
// callback resets the stream with upstream-write-timeout, as
// handoff.Stream does for a write to the stream's socket, so the reset
// doesn't depend on which way of the relay ends first.
func (c *conn) relay() {
	var toUpstream, toGuest atomic.Int64
	var stalled atomic.Bool
	up := handoff.BoundWrites(c.up, c.h.writeTimeout, func() {
		if c.writeTimedOut() {
			stalled.Store(true)
		}
	})
	done := make(chan struct{}, 2)
	pipe := func(dst io.Writer, src io.Reader, count *atomic.Int64) {
		n, _ := io.Copy(dst, src)
		count.Add(n)
		done <- struct{}{}
	}
	go pipe(up, c.gr, &toUpstream)
	go pipe(c.s.Conn, c.ur, &toGuest)
	<-done
	closed := c.ctl.Close()
	<-done
	how := relayClosed
	switch {
	case stalled.Load():
		how = RuleUpstreamWriteTimeout
	case !closed:
		how = relayHandoff
	}
	c.h.relayed(c.s.Inspected, how, toUpstream.Load(), toGuest.Load())
}

// The ends of a WebSocket relay, in its end record, besides
// RuleUpstreamWriteTimeout.
const (
	relayClosed  = "closed"
	relayHandoff = "ended by the hand-off"
)

// writeTimedOut resets the stream whose write upstream passed the
// bound, logs the refusal with its rule (fail closed;
// S07-20-handoff-sockets, "Stream bounds"), and reports whether this
// call ended the stream. A stream that had ended logs nothing more.
func (c *conn) writeTimedOut() bool {
	if !c.ctl.Reset() {
		return false
	}
	c.h.refused(c.s.Inspected, decisionReset, RuleUpstreamWriteTimeout, handoff.CheckWriteDeadline,
		slog.Duration("bound", c.h.writeTimeout),
		slog.String("detail", "a write upstream in the WebSocket relay did not finish within the bound"))
	return true
}
