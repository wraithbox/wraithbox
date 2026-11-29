package http1

import (
	"errors"
	"io"
	"os"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// read reads the next request's head. Before a later request it waits
// up to IdleTimeout for the first byte. From that byte, or for the
// first request from now, the head must arrive within HeaderTimeout
// (S07-15-non-http-streams, "Inside TLS on an inspected host": "Each
// later request", which the first request gets too). A head the reader
// refuses gets its answer. In each case where it reports false the
// stream has ended.
func (c *conn) read() (*httpreq.Request, bool) {
	if c.requests > 0 && !c.waitIdle() {
		return nil, false
	}
	_ = c.s.Conn.SetReadDeadline(time.Now().Add(c.h.headerTimeout))
	req, err := httpreq.ReadRequest(c.gr, c.binding)
	_ = c.s.Conn.SetReadDeadline(time.Time{})
	if err == nil {
		return req, true
	}
	if ref, ok := errors.AsType[*httpreq.Refusal](err); ok {
		c.refuse(ref)
		return nil, false
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.reset(RuleHeaderTimeout, "the request head did not arrive within "+c.h.headerTimeout.String())
		return nil, false
	}
	// The guest closed inside the head, or the stream ended.
	c.closeQuietly("the guest's stream ended inside a request head")
	return nil, false
}

// waitIdle waits for the first byte of the next request, and reports
// whether one came. The guest's end between requests closes the stream,
// and so does IdleTimeout, which is logged with http-idle-timeout.
func (c *conn) waitIdle() bool {
	_ = c.s.Conn.SetReadDeadline(time.Now().Add(c.h.idleTimeout))
	_, err := c.gr.Peek(1)
	_ = c.s.Conn.SetReadDeadline(time.Time{})
	switch {
	case err == nil:
		// From the first byte only this request's handling ends the
		// stream for the server's close (startIdleWatch).
		return c.claimIdle()
	case errors.Is(err, os.ErrDeadlineExceeded):
		if c.ctl.Close() {
			c.h.closedIdle(c.s.Inspected, c.requests)
		}
	case errors.Is(err, io.EOF):
		c.closeQuietly("the guest closed between requests")
	default:
		c.closeQuietly("the guest's stream ended between requests")
	}
	return false
}
