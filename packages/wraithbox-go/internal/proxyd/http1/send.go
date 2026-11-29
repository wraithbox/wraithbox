package http1

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// open opens the stream's upstream connection, at its first request
// that passed the steps and not before, so a refused request opens no
// connection (S07-15-non-http-streams, "Inside TLS on an inspected
// host"). A refusal gets a 502 that names its rule only: an error's
// text can hold names from the server's certificate.
func (c *conn) open() bool {
	up, err := c.s.Upstream(c.ctx)
	if err == nil {
		c.up, c.ul = up, &headLimit{r: up, left: -1}
		c.ur = bufio.NewReader(c.ul)
		return true
	}
	if errors.Is(err, handoff.ErrEnded) {
		c.closeQuietly("the stream ended before its upstream connection opened")
		return false
	}
	c.refuse(&httpreq.Refusal{
		Status: http.StatusBadGateway, Rule: upstreamRule(err),
		Detail: "the upstream connection was refused or failed",
	})
	return false
}

// upstreamRule is the rule of a failed Upstream: inspect's for TLS, the
// dialer's for a dial, and upstream-connect-failed otherwise.
func upstreamRule(err error) string {
	if ref, ok := errors.AsType[*inspect.Refusal](err); ok {
		return ref.Rule
	}
	if ref, ok := errors.AsType[*upstream.Refusal](err); ok {
		return string(ref.Rule)
	}
	return string(upstream.RuleConnectFailed)
}

// send sends req upstream: its head through Control.SendWhileOpen, so
// it never goes after the stream's end, and then its body through the
// body step. It reports whether the request went whole.
func (c *conn) send(req *httpreq.Request) bool {
	head, ok := upstreamHead(req)
	if !ok {
		c.refuse(&httpreq.Refusal{
			Status: http.StatusInternalServerError, Rule: httpreq.RuleRequestForm,
			Detail: "a step left a header field outside the form of RFC 9110",
		})
		return false
	}
	// The server closed the kept connection after this request's first
	// byte, which the idle watch only records, or its probe saw the
	// close: the stream ends here with no answer.
	if err := c.checkIdle(); err != nil {
		c.closeServerIdle(c.requests)
		return false
	}
	// Bytes the server sent after its last response, read along with it
	// or by the idle watch or its probe since, would be read as the answer to this
	// request, so it is refused and goes nowhere, as net/http's
	// Transport closes a connection with an unsolicited response (I498,
	// the code reviews of PR #812, round 2, finding F11, and round 3,
	// finding F19; I869).
	if c.ur.Buffered() > 0 {
		c.refuse(&httpreq.Refusal{
			Status: http.StatusBadGateway, Rule: RuleUpstreamRequestFailed,
			Detail: "the server sent bytes after its last response",
		})
		return false
	}
	c.readBefore = c.ul.read
	err := c.ctl.SendWhileOpen(c.h.forwarded(c.s.Inspected, req), func() error { return c.write(head) })
	if err != nil {
		c.upstreamFailed(err, "the request head could not be sent upstream")
		return false
	}
	if !req.HasBody() {
		return true
	}
	if req.ExpectContinue && !c.answerContinue() {
		return false
	}
	if err := c.sendBody(req); err != nil {
		c.bodyFailed(err)
		return false
	}
	return true
}

// answerContinue answers the guest's `Expect: 100-continue` itself once
// the request passed the steps, since no `Expect` goes upstream.
func (c *conn) answerContinue() bool {
	_ = c.s.Conn.SetWriteDeadline(time.Now().Add(AnswerTimeout))
	_, err := io.WriteString(c.s.Conn, "HTTP/1.1 100 Continue\r\n\r\n")
	_ = c.s.Conn.SetWriteDeadline(time.Time{})
	if err != nil {
		c.closeQuietly("the guest's stream ended before the body")
		return false
	}
	return true
}

// write writes b upstream within the write bound.
func (c *conn) write(b []byte) error {
	_ = c.up.SetWriteDeadline(time.Now().Add(c.h.writeTimeout))
	_, err := c.up.Write(b)
	_ = c.up.SetWriteDeadline(time.Time{})
	if err != nil {
		return &sendError{err: err}
	}
	return nil
}

// sendError is a failed write upstream, told apart from a failed read of
// the guest's body.
type sendError struct{ err error }

func (e *sendError) Error() string { return "http1: upstream write: " + e.err.Error() }
func (e *sendError) Unwrap() error { return e.err }

// sendBody sends the body as it arrives: a chunked body chunked again,
// the chunked reader's framing checked on the way, and a body with a
// length as that length. The body step reads it before it goes. Each
// wait for the guest's next bytes is bounded by BodyPause. A read that
// fails sends none of its bytes, and a body with a length that the body
// step changed to another length fails with errBodyLength, so the
// upstream never gets a request framed one way and sent another
// (S07-08-requests-and-credentials, "Transfer coding"; I498, the
// security review of PR #812, finding F4).
func (c *conn) sendBody(req *httpreq.Request) error {
	body := c.bodyReader(req)
	defer func() { _ = c.s.Conn.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 32<<10)
	for {
		n, err := body.Read(buf)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if n > 0 {
			if writeErr := c.write(chunk(buf[:n], req.Chunked)); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			break
		}
	}
	if req.Chunked {
		return c.write([]byte("0\r\n\r\n"))
	}
	return nil
}

// bodyReader is the body of req as it goes upstream: read from the
// guest under BodyPause, decoded from its framing, through the body
// step, and checked against its length.
func (c *conn) bodyReader(req *httpreq.Request) io.Reader {
	var body io.Reader
	if req.Chunked {
		body = httpreq.NewChunkedReader(c.gr)
	} else {
		body = &lengthReader{r: c.gr, left: req.ContentLength}
	}
	body = &pausedReader{r: body, c: c}
	if c.steps.Body != nil {
		body = c.steps.Body.Body(req, body)
	}
	if !req.Chunked {
		body = &exactReader{r: body, left: req.ContentLength}
	}
	return body
}

// exactReader reads a body that must be left bytes after the body step.
// A body that ends short, or has more, fails with errBodyLength, and the
// read that reaches the length reads on to see the body end before it
// returns its bytes, so the upstream never gets a whole request whose
// body the body step made longer.
type exactReader struct {
	r    io.Reader
	left int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.left == 0 {
		return 0, io.EOF
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	switch {
	case e.left < 0:
		return 0, errBodyLength
	case e.left == 0 && err == nil:
		err = bodyEnds(e.r)
	case e.left > 0 && errors.Is(err, io.EOF):
		err = errBodyLength
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	return n, err
}

// errBodyLength is a body with a length whose bytes, after the body
// step, aren't that length.
var errBodyLength = errors.New("http1: the request body is not its Content-Length")

// bodyEnds reads body once more after its length: io.EOF when it ends
// there, errBodyLength when it has another byte, or its error.
func bodyEnds(body io.Reader) error {
	var probe [1]byte
	for {
		n, err := body.Read(probe[:])
		switch {
		case n > 0:
			return errBodyLength
		case err != nil:
			return err
		}
	}
}

// chunk frames b as one chunk, or returns it as it is.
func chunk(b []byte, chunked bool) []byte {
	if !chunked {
		return b
	}
	out := make([]byte, 0, len(b)+20)
	out = strconv.AppendInt(out, int64(len(b)), 16)
	out = append(out, '\r', '\n')
	out = append(out, b...)
	return append(out, '\r', '\n')
}

// bodyFailed ends a request whose body didn't go whole. The upstream
// request is left without its end: no last chunk, or fewer bytes than
// its length, and the stream's end closes the connection, so the
// upstream never gets a complete request (S07-08-requests-and-credentials,
// "Transfer coding"; S07-09-placeholder-binding, "Bounds"). The guest
// gets the refusal of a framing that failed or of the body step, and the
// stream closes, since the rest of the body is still on it.
func (c *conn) bodyFailed(err error) {
	if ref, ok := errors.AsType[*httpreq.Refusal](err); ok {
		c.refuse(ref)
		return
	}
	if _, ok := errors.AsType[*sendError](err); ok {
		c.upstreamFailed(err, "the request body could not be sent upstream")
		return
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		c.reset(RuleBodyTimeout, "the request body paused for longer than "+c.h.bodyPause.String())
		return
	}
	if errors.Is(err, errBodyLength) {
		c.reset(httpreq.RuleTransferCoding, "the request body after the body step is not its Content-Length")
		return
	}
	c.closeQuietly("the guest's stream ended inside a request body")
}

// lengthReader reads a body of a known length, and gives
// io.ErrUnexpectedEOF when the guest's stream ends before it.
type lengthReader struct {
	r    io.Reader
	left int64
}

func (l *lengthReader) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, io.EOF
	}
	n, err := l.r.Read(p[:min(int64(len(p)), l.left)])
	l.left -= int64(n)
	if errors.Is(err, io.EOF) && l.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	if l.left == 0 && err == nil {
		err = io.EOF
	}
	return n, err
}

// pausedReader sets the guest's read deadline before each read of the
// body, so a body that pauses longer than BodyPause fails.
type pausedReader struct {
	r io.Reader
	c *conn
}

func (p *pausedReader) Read(b []byte) (int, error) {
	_ = p.c.s.Conn.SetReadDeadline(time.Now().Add(p.c.h.bodyPause))
	return p.r.Read(b)
}

// upstreamHead is the head of the request wb-proxyd sends upstream
// (S07-08-requests-and-credentials, "Request form"): origin form with
// the canonical path and the query as received, HTTP/1.1, `Host` from
// the stream's binding and never from the guest, the fields the steps
// left in sorted order, and the framing of the body as it is sent. It
// reports false when a field a step set isn't in the form of RFC 9110,
// so no field can add a line to the head.
func upstreamHead(req *httpreq.Request) ([]byte, bool) {
	var b bytes.Buffer
	b.WriteString(req.Method + " " + req.CanonicalPath)
	if req.HasQuery {
		b.WriteString("?" + req.RawQuery)
	}
	b.WriteString(" HTTP/1.1\r\nHost: " + hostField(req.Binding) + "\r\n")
	for _, name := range slices.Sorted(maps.Keys(req.Header)) {
		for _, v := range req.Header[name] {
			if !validField(name, v) {
				return nil, false
			}
			b.WriteString(name + ": " + v + "\r\n")
		}
	}
	switch {
	case req.WebSocket:
		b.WriteString("Connection: Upgrade\r\nUpgrade: websocket\r\n")
	case req.Close:
		b.WriteString("Connection: close\r\n")
	}
	switch {
	case req.Chunked:
		b.WriteString("Transfer-Encoding: chunked\r\n")
	case req.ContentLength >= 0:
		b.WriteString("Content-Length: " + strconv.FormatInt(req.ContentLength, 10) + "\r\n")
	}
	b.WriteString("\r\n")
	return b.Bytes(), true
}

// hostField is the stream's name, with its port when it isn't the
// scheme's default.
func hostField(b httpreq.Binding) string {
	if (b.TLS && b.Port == 443) || (!b.TLS && b.Port == 80) {
		return b.Name.String()
	}
	return b.Name.String() + ":" + strconv.Itoa(int(b.Port))
}

// validField reports whether name is a token and value holds no control
// byte other than a tab (RFC 9110, section 5).
func validField(name, value string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		if c := name[i]; c <= ' ' || c >= 0x7f || bytes.IndexByte([]byte("\"(),/:;<=>?@[\\]{}"), c) >= 0 {
			return false
		}
	}
	for i := range len(value) {
		if c := value[i]; (c < ' ' && c != '\t') || c == 0x7f {
			return false
		}
	}
	return true
}
