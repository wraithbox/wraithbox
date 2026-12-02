package http1

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
)

// maxInterim is the most 1xx responses before the final one that
// wb-proxyd reads and drops (SEC13-bounded-resources).
const maxInterim = 16

// hopByHop are the response fields that describe one connection, or the
// framing wb-proxyd sets itself, and never go to the guest as the
// server sent them (RFC 9110, section 7.6.1).
var hopByHop = []string{
	"Connection", "Keep-Alive", "Proxy-Connection", "Te", "Trailer",
	"Transfer-Encoding", "Upgrade", "Content-Length",
}

// respond reads the upstream's response to req and sends it to the
// guest, and reports whether the stream stays open for another request.
func (c *conn) respond(req *httpreq.Request) bool {
	resp, err := c.readResponse(req)
	if err != nil {
		c.upstreamFailed(err, "the upstream response could not be read")
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		c.upgrade(req, resp)
		return false
	}
	closeAfter := req.Close || resp.Close || closeDelimited(req, resp) || unframed(req, resp)
	head, ok := c.responseHead(req, resp, closeAfter)
	if !ok {
		c.upstreamFailed(errors.New("a response field is outside the form of RFC 9110"), "the upstream response is malformed")
		return false
	}
	if err := c.toGuest(head, req, resp); err != nil {
		c.responseFailed(err)
		return false
	}
	if closeAfter {
		c.closeQuietly("the request or the response asked to close")
		return false
	}
	return true
}

// readResponse reads the final response to req, after any 1xx other
// than 101, which it drops. net/http's reader checks the response's
// form and framing.
func (c *conn) readResponse(req *httpreq.Request) (*http.Response, error) {
	c.ul.left = ResponseHeadCap
	_ = c.up.SetReadDeadline(time.Now().Add(c.h.responseHead))
	defer func() {
		c.ul.left = -1
		_ = c.up.SetReadDeadline(time.Time{})
	}()
	for range maxInterim + 1 {
		resp, err := http.ReadResponse(c.ur, &http.Request{Method: req.Method})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 200 || resp.StatusCode == http.StatusSwitchingProtocols {
			return resp, nil
		}
		_ = resp.Body.Close()
	}
	return nil, errors.New("more than " + strconv.Itoa(maxInterim) + " interim responses")
}

// bodyAllowed reports whether a response to req may have a body.
func bodyAllowed(req *httpreq.Request, resp *http.Response) bool {
	code := resp.StatusCode
	return req.Method != http.MethodHead && code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified
}

// closeDelimited reports whether the response's body runs to the end of
// the upstream connection, so the guest's stream ends after it too.
func closeDelimited(req *httpreq.Request, resp *http.Response) bool {
	return bodyAllowed(req, resp) && resp.ContentLength < 0 && !isChunked(resp)
}

// unframed reports whether the body goes to the guest with no framing:
// a body of unknown length to an HTTP/1.0 guest, which only the
// stream's close can end (I498, the code review of PR #812, finding F1).
func unframed(req *httpreq.Request, resp *http.Response) bool {
	return bodyAllowed(req, resp) && resp.ContentLength < 0 && !guestChunked(req, resp)
}

func isChunked(resp *http.Response) bool {
	return slices.Contains(resp.TransferEncoding, "chunked")
}

// guestChunked reports whether the body goes to the guest chunked: a
// body of unknown length to an HTTP/1.1 guest. An HTTP/1.0 guest gets
// it delimited by the stream's close.
func guestChunked(req *httpreq.Request, resp *http.Response) bool {
	return bodyAllowed(req, resp) && resp.ContentLength < 0 && req.Proto == "HTTP/1.1"
}

// responseHead is the head of the response to the guest: the status, the
// server's fields without the hop-by-hop ones, after the response step,
// and the framing wb-proxyd sends the body with.
func (c *conn) responseHead(req *httpreq.Request, resp *http.Response, closeAfter bool) ([]byte, bool) {
	h := resp.Header.Clone()
	length := h.Get("Content-Length")
	removeHopByHop(h)
	if c.steps != nil && c.steps.Response != nil {
		c.steps.Response.Response(req, h)
	}
	var b bytes.Buffer
	b.WriteString(statusLine(resp.StatusCode))
	if !writeFields(&b, h) {
		return nil, false
	}
	switch {
	case !bodyAllowed(req, resp):
		// A HEAD or 304 response keeps the length the server gave.
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode >= 200 && isDigits(length) {
			b.WriteString("Content-Length: " + length + "\r\n")
		}
	case resp.ContentLength >= 0:
		b.WriteString("Content-Length: " + strconv.FormatInt(resp.ContentLength, 10) + "\r\n")
	case guestChunked(req, resp):
		b.WriteString("Transfer-Encoding: chunked\r\n")
	}
	if closeAfter {
		b.WriteString("Connection: close\r\n")
	}
	b.WriteString("\r\n")
	return b.Bytes(), true
}

// statusLine is HTTP/1.1, the code and its reason phrase from net/http,
// never the server's.
func statusLine(code int) string {
	return "HTTP/1.1 " + strconv.Itoa(code) + " " + http.StatusText(code) + "\r\n"
}

// writeFields writes h's fields in sorted order, and reports false for
// a field outside the form of RFC 9110.
func writeFields(b *bytes.Buffer, h http.Header) bool {
	for _, name := range slices.Sorted(maps.Keys(h)) {
		for _, v := range h[name] {
			if !validField(name, v) {
				return false
			}
			b.WriteString(name + ": " + v + "\r\n")
		}
	}
	return true
}

// removeHopByHop deletes the hop-by-hop fields from h, and each field a
// `Connection` field names.
func removeHopByHop(h http.Header) {
	for _, v := range h.Values("Connection") {
		for t := range strings.SplitSeq(v, ",") {
			if t = strings.Trim(t, " \t"); t != "" {
				h.Del(t)
			}
		}
	}
	for _, name := range hopByHop {
		h.Del(name)
	}
}

func isDigits(s string) bool {
	return s != "" && len(s) <= 18 && strings.Trim(s, "0123456789") == ""
}

// guestWriteError is a failed write to the guest, told apart from a
// failed read of the upstream's body.
type guestWriteError struct{ err error }

func (e *guestWriteError) Error() string { return "http1: guest write: " + e.err.Error() }
func (e *guestWriteError) Unwrap() error { return e.err }

// toGuest writes the head and the body to the guest, chunked again when
// guestChunked says so.
func (c *conn) toGuest(head []byte, req *httpreq.Request, resp *http.Response) error {
	if _, err := c.s.Conn.Write(head); err != nil {
		return &guestWriteError{err: err}
	}
	if !bodyAllowed(req, resp) {
		return nil
	}
	chunked := guestChunked(req, resp)
	if err := c.copyBody(resp, chunked); err != nil {
		return err
	}
	// No trailer goes to the guest: the last chunk is sent without one.
	// The response step still sees them before it, so it logs each
	// credential field it would remove (S07-08-requests-and-credentials,
	// "Credential headers in responses").
	if len(resp.Trailer) > 0 && c.steps != nil && c.steps.Response != nil {
		c.steps.Response.Trailer(req, resp.Trailer.Clone())
	}
	if chunked {
		if _, err := io.WriteString(c.s.Conn, "0\r\n\r\n"); err != nil {
			return &guestWriteError{err: err}
		}
	}
	return nil
}

// copyBody copies the response's body to the guest up to its end, in
// chunks when chunked is set, and leaves the last chunk to the caller.
// Each wait for the body's next bytes is bounded by ResponsePause
// (SEC13-bounded-resources).
func (c *conn) copyBody(resp *http.Response, chunked bool) error {
	defer func() { _ = c.up.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 32<<10)
	for {
		_ = c.up.SetReadDeadline(time.Now().Add(c.h.responsePause))
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := c.s.Conn.Write(chunk(buf[:n], chunked)); writeErr != nil {
				return &guestWriteError{err: writeErr}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// responseFailed ends a stream whose response broke after its head went
// to the guest. A body the upstream cut short resets the stream, so the
// guest can't take it for whole. A guest that went away closes it.
func (c *conn) responseFailed(err error) {
	if _, ok := errors.AsType[*guestWriteError](err); ok {
		c.closeQuietly("the guest's stream ended inside a response")
		return
	}
	c.reset(RuleUpstreamRequestFailed, "the upstream response body broke off")
}

// upgrade handles an upstream 101. Only a WebSocket upgrade that the
// steps allowed, answered with `Upgrade: websocket`, relays. The
// request stays in flight, so each recompute checks it again
// (S07-01-per-vm-policy, "Open streams"). Any other resets the stream
// with http-tunnel (S07-15-non-http-streams, "Protocol switches").
func (c *conn) upgrade(req *httpreq.Request, resp *http.Response) {
	if !req.WebSocket || !isWebSocket(resp.Header.Values("Upgrade")) {
		c.reset(RuleTunnel, "an upstream 101 to a request that was not a WebSocket upgrade")
		return
	}
	h := resp.Header.Clone()
	removeHopByHop(h)
	if c.steps.Response != nil {
		c.steps.Response.Response(req, h)
	}
	var b bytes.Buffer
	b.WriteString(statusLine(resp.StatusCode))
	if !writeFields(&b, h) {
		c.reset(RuleUpstreamRequestFailed, "a 101 field is outside the form of RFC 9110")
		return
	}
	b.WriteString("Connection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	_ = c.s.Conn.SetWriteDeadline(time.Now().Add(AnswerTimeout))
	_, err := c.s.Conn.Write(b.Bytes())
	_ = c.s.Conn.SetWriteDeadline(time.Time{})
	if err != nil {
		c.closeQuietly("the guest's stream ended before the 101")
		return
	}
	c.relay()
}

func isWebSocket(values []string) bool {
	if len(values) != 1 {
		return false
	}
	v := strings.Trim(values[0], " \t")
	if len(v) != len("websocket") {
		return false
	}
	for i := range len(v) {
		if v[i]|0x20 != "websocket"[i] {
			return false
		}
	}
	return true
}

// errResponseHead is a response head over ResponseHeadCap.
var errResponseHead = errors.New("http1: the response head is over " + strconv.Itoa(ResponseHeadCap) + " bytes")

// headLimit reads from r, at most left bytes while left isn't negative
// (SEC13-bounded-resources), and counts in read every byte it took. The
// bufio.Reader over it may hold up to its buffer's size past the head,
// so the cap is ResponseHeadCap plus that buffer.
type headLimit struct {
	r    io.Reader
	left int
	read int64
}

func (l *headLimit) Read(p []byte) (int, error) {
	if l.left == 0 {
		return 0, errResponseHead
	}
	if l.left > 0 {
		p = p[:min(len(p), l.left)]
	}
	n, err := l.r.Read(p)
	l.read += int64(n)
	if l.left > 0 {
		l.left -= n
	}
	return n, err
}
