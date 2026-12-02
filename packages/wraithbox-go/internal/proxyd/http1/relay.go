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
// bounds"; SEC13-bounded-resources; I980). A write past the bound
// resets the stream with upstream-write-timeout instead of closing it.
func (c *conn) relay() {
	var toUpstream, toGuest atomic.Int64
	var stalled atomic.Bool
	up := handoff.BoundWrites(c.up, c.h.writeTimeout, func() { stalled.Store(true) })
	done := make(chan struct{}, 2)
	pipe := func(dst io.Writer, src io.Reader, count *atomic.Int64) {
		n, _ := io.Copy(dst, src)
		count.Add(n)
		done <- struct{}{}
	}
	go pipe(up, c.gr, &toUpstream)
	go pipe(c.s.Conn, c.ur, &toGuest)
	<-done
	how := c.endRelay(stalled.Load())
	<-done
	c.h.relayed(c.s.Inspected, how, toUpstream.Load(), toGuest.Load())
}

// The ends of a WebSocket relay, in its end record, besides
// RuleUpstreamWriteTimeout.
const (
	relayClosed  = "closed"
	relayHandoff = "ended by the hand-off"
)

// endRelay ends the stream once one way of the relay ended, and returns
// how the relay ended. stalled says that way was a write upstream past
// the bound, which resets the stream and is logged as a refusal with
// its rule (fail closed; S07-20-handoff-sockets, "Stream bounds").
// Otherwise the stream closes. A stream the hand-off ended first logs no
// refusal.
func (c *conn) endRelay(stalled bool) string {
	if !stalled {
		if !c.ctl.Close() {
			return relayHandoff
		}
		return relayClosed
	}
	if !c.ctl.Reset() {
		return relayHandoff
	}
	c.h.refused(c.s.Inspected, decisionReset, RuleUpstreamWriteTimeout, handoff.CheckWriteDeadline,
		slog.Duration("bound", c.h.writeTimeout),
		slog.String("detail", "a write upstream in the WebSocket relay did not finish within the bound"))
	return RuleUpstreamWriteTimeout
}
