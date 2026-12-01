package http1

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// logCut is how many bytes of a guest string a log record holds: the
// longest name of S07-03-dns.
const logCut = 253

// The decisions of a refusal's log record.
const (
	// decisionRefuse: the request got wb-proxyd's answer, and the stream
	// closed after it.
	decisionRefuse = "refuse"
	// decisionReset: the stream was reset.
	decisionReset = "reset"
	// decisionClose: the stream was closed with no answer.
	decisionClose = "close"
	// decisionRefuseNext: the server sent bytes between requests, which
	// wait, and the next request is refused before it goes upstream.
	decisionRefuseNext = "refuse-next"
)

// refuse answers the request with ref and closes the stream. The answer
// is text/plain and names the rule and the host, or is ref.Body when the
// step that refused set one. It never holds the guest's bytes
// (NFR06-explained-refusals). `Connection: close` tells the guest that
// nothing more is read: the rest of a body may still be on the stream.
func (c *conn) refuse(ref *httpreq.Refusal) {
	body := ref.Body
	if body == "" {
		body = "wb-proxyd refused this request to " + c.binding.Name.String() + " with the rule " + ref.Rule + ".\n"
	}
	head := "HTTP/1.1 " + strconv.Itoa(ref.Status) + " " + http.StatusText(ref.Status) + "\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"Connection: close\r\n\r\n"
	_ = c.s.Conn.SetWriteDeadline(time.Now().Add(AnswerTimeout))
	_, _ = io.WriteString(c.s.Conn, head+body)
	if c.ctl.Close() {
		c.h.refused(c.s.Inspected, decisionRefuse, ref.Rule, "",
			slog.Int("status", ref.Status), slog.String("detail", ref.Detail))
	}
}

// reset resets the stream with rule, and logs it if the reset ended the
// stream.
func (c *conn) reset(rule, detail string) {
	if c.ctl.Reset() {
		c.h.refused(c.s.Inspected, decisionReset, rule, "", slog.String("detail", detail))
	}
}

// upstreamFailed ends a request whose upstream connection failed. Before
// any byte of the response went to the guest it gets a 502 with
// upstream-request-failed, or the rule of an upstream TLS refusal. A
// stream that had ended already, which closed the upstream connection,
// is closed quietly. A kept connection that failed before any byte of
// its next response is closed with no answer and upstream-idle-close:
// the server closed it while it was idle, and the guest's client
// retries on a new stream as it would after a server's own idle close
// (I498, the code review of PR #812, finding F2).
func (c *conn) upstreamFailed(err error, detail string) {
	if errors.Is(err, handoff.ErrEnded) || stream.Ended(c.ctl) {
		c.closeQuietly("the stream ended while a request was upstream")
		return
	}
	if c.idleClosed(err) {
		c.closeServerIdle(c.requests)
		return
	}
	// The error can hold the server's text, so it goes to the log cut, as
	// guest text, and never into the answer.
	c.h.log.Debug("upstream request failed", slog.String("error", guesttext.LogField(err.Error(), logCut)))
	rule := RuleUpstreamRequestFailed
	if _, ok := errors.AsType[*inspect.Refusal](err); ok {
		rule = upstreamRule(err)
	}
	c.refuse(&httpreq.Refusal{Status: http.StatusBadGateway, Rule: rule, Detail: detail})
}

// idleClosed reports whether err is the end of a kept upstream
// connection before any byte of the response in flight: a response came
// whole on it before, and nothing was read since. send refuses a
// request when bytes read with the last response, by the idle watch or
// by its probe were left over, so none are buffered here. A close the
// watch or its probe saw ended the stream before the request went, so
// this one came as the request did, or during a probe whose read was
// skipped: a close with no data leaves no unread bytes to count, and no
// stale bytes come with it (I950). A deadline isn't an idle close.
func (c *conn) idleClosed(err error) bool {
	return c.responses > 0 && c.ul.read == c.readBefore && !errors.Is(err, os.ErrDeadlineExceeded)
}

// currentMode is the stream's mode under the policy in effect now,
// which the steps decided by, or the mode at the hand-off when there is
// no policy (I498, the security review of PR #812, finding F3).
func currentMode(s *stream.Inspected) stream.Mode {
	p := s.Control.Policy()
	if p == nil {
		return s.Mode
	}
	if policy.Mode(p.Endpoints, s.Name, s.Port) == policy.ModeAudit {
		return stream.ModeAudit
	}
	return stream.ModeInspect
}

// closeQuietly closes the stream when the guest ended it, or the stream
// had ended: no request was refused, so no refusal is logged.
func (c *conn) closeQuietly(why string) {
	if c.ctl.Close() {
		c.h.log.LogAttrs(context.Background(), slog.LevelDebug, "inspected stream closed",
			streamAttrs(c.s.Inspected, slog.String("why", why), slog.Int("requests", c.requests))...)
	}
}

// refused logs a refusal through ratelog, per rule, with the stream, the
// rule, the decision and the failed check when there is one
// (SEC10-audit), and gives it to the audit hook. It never logs the
// request's bytes.
func (h *Handler) refused(s *stream.Inspected, decision, rule string, check egressmsg.Check, attrs ...slog.Attr) {
	all := []slog.Attr{slog.String("rule", rule), slog.String("decision", decision)}
	if check != "" {
		all = append(all, slog.String("check", string(check)))
	}
	all = append(all, streamAttrs(s, attrs...)...)
	h.refusals.LogAttrs(context.Background(), slog.LevelWarn, "egress request refused", all...)
	if h.audit != nil {
		h.audit.Refused(handoff.Event{VM: s.VM, Generation: s.Generation, Rule: rule, Check: check})
	}
}

// closedIdle logs a stream closed after IdleTimeout.
func (h *Handler) closedIdle(s *stream.Inspected, requests int) {
	h.log.LogAttrs(context.Background(), slog.LevelInfo, "inspected stream closed",
		append([]slog.Attr{slog.String("rule", RuleIdleTimeout), slog.String("decision", decisionClose)},
			streamAttrs(s, slog.Int("requests", requests))...)...)
}

// forwarded returns the record step that logs a request that passed the
// steps as it goes upstream. Its attributes are built here, before
// Control.SendWhileOpen runs the step, so the step only logs. The policy
// step logs its own decision (S07-19-request-decisions), so this record
// is at debug level.
func (h *Handler) forwarded(s *stream.Inspected, req *httpreq.Request) func() {
	attrs := streamAttrs(s, slog.String("method", guesttext.LogField(req.Method, logCut)),
		slog.String("path", guesttext.LogField(req.CanonicalPath, logCut)))
	return func() { h.log.LogAttrs(context.Background(), slog.LevelDebug, "request sent upstream", attrs...) }
}

// relayed logs the end of a WebSocket relay.
func (h *Handler) relayed(s *stream.Inspected, closed bool, toUpstream, toGuest int64) {
	how := "closed"
	if !closed {
		how = "ended by the hand-off"
	}
	h.log.LogAttrs(context.Background(), slog.LevelInfo, "websocket relay ended",
		streamAttrs(s, slog.String("how", how), slog.Int64("to_upstream", toUpstream), slog.Int64("to_guest", toGuest))...)
}

// streamAttrs are the stream's log attributes, then attrs. The name is
// escaped and cut, as a guest string.
func streamAttrs(s *stream.Inspected, attrs ...slog.Attr) []slog.Attr {
	all := make([]slog.Attr, 0, len(attrs)+6)
	all = append(all,
		slog.String("mode", currentMode(s).String()),
		slog.String("vm", s.VM),
		slog.Uint64("generation", s.Generation),
		slog.Uint64("stream_id", s.ID),
		slog.String("host", guesttext.LogField(s.Name.String(), logCut)),
		slog.Int("port", int(s.Port)),
	)
	return append(all, attrs...)
}
