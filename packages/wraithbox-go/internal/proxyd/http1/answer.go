package http1

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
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
		c.h.refused(c.s.Inspected, decisionRefuse, ref.Rule,
			slog.Int("status", ref.Status), slog.String("detail", ref.Detail))
	}
}

// reset resets the stream with rule, and logs it if the reset ended the
// stream.
func (c *conn) reset(rule, detail string) {
	if c.ctl.Reset() {
		c.h.refused(c.s.Inspected, decisionReset, rule, slog.String("detail", detail))
	}
}

// upstreamFailed ends a request whose upstream connection failed. Before
// any byte of the response went to the guest it gets a 502 with
// upstream-request-failed. A stream that had ended already, which closed
// the upstream connection, is closed quietly.
func (c *conn) upstreamFailed(err error, detail string) {
	if errors.Is(err, handoff.ErrEnded) || isEnded(c.ctl) {
		c.closeQuietly("the stream ended while a request was upstream")
		return
	}
	// The error can hold the server's text, so it goes to the log cut, as
	// guest text, and never into the answer.
	c.h.log.Debug("upstream request failed", slog.String("error", guesttext.LogField(err.Error(), logCut)))
	c.refuse(&httpreq.Refusal{Status: http.StatusBadGateway, Rule: RuleUpstreamRequestFailed, Detail: detail})
}

// isEnded reports whether the stream has ended.
func isEnded(ctl stream.Control) bool {
	select {
	case <-ctl.Done():
		return true
	default:
		return false
	}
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
// rule and the decision (SEC10-audit), and gives it to the audit hook.
// It never logs the request's bytes.
func (h *Handler) refused(s *stream.Inspected, decision, rule string, attrs ...slog.Attr) {
	all := append([]slog.Attr{slog.String("rule", rule), slog.String("decision", decision)}, streamAttrs(s, attrs...)...)
	h.refusals.LogAttrs(context.Background(), slog.LevelWarn, "egress request refused", all...)
	if h.audit != nil {
		h.audit.Refused(handoff.Event{VM: s.VM, Generation: s.Generation, Rule: rule})
	}
}

// closedIdle logs a stream closed after IdleTimeout.
func (h *Handler) closedIdle(s *stream.Inspected, requests int) {
	h.log.LogAttrs(context.Background(), slog.LevelInfo, "inspected stream closed",
		append([]slog.Attr{slog.String("rule", RuleIdleTimeout), slog.String("decision", decisionClose)},
			streamAttrs(s, slog.Int("requests", requests))...)...)
}

// forwarded logs a request that passed the steps as it goes upstream. It
// runs inside Control.SendWhileOpen, so it only logs. The policy step
// logs its own decision (S07-19-request-decisions), so this record is
// at debug level.
func (h *Handler) forwarded(s *stream.Inspected, req *httpreq.Request) {
	h.log.LogAttrs(context.Background(), slog.LevelDebug, "request sent upstream",
		streamAttrs(s, slog.String("method", guesttext.LogField(req.Method, logCut)),
			slog.String("path", guesttext.LogField(req.CanonicalPath, logCut)))...)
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
		slog.String("mode", s.Mode.String()),
		slog.String("vm", s.VM),
		slog.Uint64("generation", s.Generation),
		slog.Uint64("stream_id", s.ID),
		slog.String("host", guesttext.LogField(s.Name.String(), logCut)),
		slog.Int("port", int(s.Port)),
	)
	return append(all, attrs...)
}
