package http1

import (
	"io"
	"sync/atomic"
)

// relay copies the bytes of an allowed WebSocket both ways unchanged,
// the bytes either side sent behind its head first, until either side
// ends. Then it closes the stream, which closes the upstream connection
// and ends the other way. A recompute that no longer allows the request
// ends the stream through the check upgrade registered.
func (c *conn) relay() {
	var toUpstream, toGuest atomic.Int64
	done := make(chan struct{}, 2)
	pipe := func(dst io.Writer, src io.Reader, count *atomic.Int64) {
		n, _ := io.Copy(dst, src)
		count.Add(n)
		done <- struct{}{}
	}
	go pipe(c.up, c.gr, &toUpstream)
	go pipe(c.s.Conn, c.ur, &toGuest)
	<-done
	closed := c.ctl.Close()
	<-done
	c.h.relayed(c.s.Inspected, closed, toUpstream.Load(), toGuest.Load())
}
