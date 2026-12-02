package stream

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
)

// raw relays a raw TCP entry's stream: no first-byte check, a dial
// through the Dialer to the entry's host and port, and both ways
// unchanged, so a server-first protocol works (S07-15-non-http-streams,
// "Raw TCP entries").
func (h *Handler) raw(st *stream) {
	entry, ok := rawEntry(st.policy, st.name, st.port)
	if !ok {
		h.reset(st, RuleProtocolMismatch, CheckProtocol)
		return
	}
	up, ok := h.dial(st)
	if !ok {
		return
	}
	// The allowed record goes in one step with the check that the stream
	// is open, so it never follows the stream's reset
	// (S07-15-non-http-streams, "Logging a reset"). A stream that ended
	// after the dial logs nothing more, and its end closed up.
	record := func() { h.allowed(st, RuleRawAllowed, ModeNone, entryAttrs(entry.Source, entry.Reason)...) }
	if err := st.ctl.SendWhileOpen(record, func() error { return nil }); err != nil {
		_ = up.Close()
		return
	}
	r := &relay{h: h, st: st, up: up}
	r.run(
		func() error { return r.pipe(up, st.conn, &r.toUpstream) },
		func() error { return r.pipe(st.conn, up, &r.toGuest) },
	)
}

// refusal ends a relay with a rule: a reset, or for a client alert a
// close of both ways. It is the error a direction returns.
type refusal struct {
	rule  string
	check egressmsg.Check
	attrs []slog.Attr
	// close ends the stream with a close instead of a reset.
	close bool
}

func (r *refusal) Error() string { return "stream: refused with " + r.rule }

// decision is how the refusal ends the stream, for its log record.
func (r *refusal) decision() string {
	if r.close {
		return decisionClose
	}
	return decisionReset
}

// endedByHandoff is a relay's end when the hand-off ended its stream: a
// recompute, an address conflict or the socket's end, which logged it.
const endedByHandoff = "hand-off"

// relay is one allowed stream and its upstream connection.
type relay struct {
	h  *Handler
	st *stream
	up net.Conn

	toUpstream atomic.Int64
	toGuest    atomic.Int64
	// endErr is the error stop logs with the relay's end, set by run's
	// goroutine only.
	endErr error
}

// direction copies one way until its source ends, which returns nil, or
// until a *refusal or another error.
type direction func() error

// run runs both directions, each on a goroutine, until both end. A
// direction that ends cleanly has half-closed its peer. The first
// refusal or error ends the stream and the upstream connection, which
// ends the other direction too: a refusal resets the stream, or closes
// it when it asks for a close, and is logged with its rule. Otherwise
// the stream is closed once both directions are done. A stream that the
// hand-off ended first isn't logged as refused.
//
// A third goroutine waits for wb-netd's close of the stream's socket
// (Control.WaitPeerClosed), and its handoff.ErrPeerClosed ends the
// relay as a direction's would. A failed wait resets the stream with
// handoff.RuleHangUpWaitFailed. It sees the close that no direction's
// read does: after wb-netd's half-close while upstream is silent, or
// while the write upstream blocks (S07-20-handoff-sockets, "Stream
// bounds"; SEC13-bounded-resources; I962). The stream ends before run
// returns, and the wait ends with it, so no goroutine or descriptor
// outlives the relay.
func (r *relay) run(toUpstream, toGuest direction) {
	results := make(chan error, 2)
	for _, d := range []direction{toUpstream, toGuest} {
		go func() { results <- d() }()
	}
	hangUp := make(chan error, 1)
	go func() { hangUp <- r.st.ctl.WaitPeerClosed() }()
	how := "closed"
	ended := false
	for pending := 2; pending > 0; {
		var err error
		select {
		case err = <-results:
			pending--
		case err = <-hangUp:
			hangUp = nil
		}
		if ended || err == nil {
			continue
		}
		ended = true
		how = r.stop(err)
	}
	if !ended && !r.endStream(true) {
		how = endedByHandoff
	}
	r.h.ended(r.st, how, r.toUpstream.Load(), r.toGuest.Load(), r.endErr)
}

// stop ends the stream on a direction's error, logs a refusal, and
// returns how the relay ended. When wb-netd closed the stream's socket
// outright, the stream closes and its upstream connection with it, and
// the relay ended with handoff.RulePeerClosed (S07-20-handoff-sockets,
// "Stream bounds").
// A failed wait for that close is a refusal with
// handoff.RuleHangUpWaitFailed, and the stream is reset.
func (r *relay) stop(err error) string {
	if errors.Is(err, handoff.ErrPeerClosed) {
		if !r.endStream(true) {
			return endedByHandoff
		}
		r.endErr = err
		return handoff.RulePeerClosed
	}
	if errors.Is(err, handoff.ErrHangUpWaitFailed) {
		// Neither side ended the stream, so it is reset, not closed, and
		// recorded as a refusal with its own rule (fail closed;
		// S07-20-handoff-sockets, "Audit").
		err = &refusal{
			rule: handoff.RuleHangUpWaitFailed, check: handoff.CheckHangUpWait,
			attrs: []slog.Attr{slog.String("error", err.Error())},
		}
	}
	ref, isRefusal := errors.AsType[*refusal](err)
	if !isRefusal {
		if !r.endStream(false) {
			return endedByHandoff
		}
		return "error"
	}
	if !r.endStream(ref.close) {
		return endedByHandoff
	}
	r.h.refused(r.st, ref.decision(), ref.rule, ref.check, ref.attrs...)
	return ref.rule
}

// endStream ends the stream with a close or a reset, closes the
// upstream connection, and reports whether this call ended the stream.
func (r *relay) endStream(closeIt bool) bool {
	var ended bool
	if closeIt {
		ended = r.st.ctl.Close()
	} else {
		ended = r.st.ctl.Reset()
	}
	_ = r.up.Close()
	return ended
}

// pipe copies src to dst unchanged until src ends, and then half-closes
// dst, so its reader sees the end. It returns nil at src's end. An end
// of the stream's socket that is wb-netd's close, handoff.ErrPeerClosed,
// isn't io.EOF to io.Copy, so pipe returns it and doesn't half-close.
func (r *relay) pipe(dst, src net.Conn, count *atomic.Int64) error {
	n, err := io.Copy(dst, src)
	count.Add(n)
	if err != nil {
		return err
	}
	closeWrite(dst)
	return nil
}

// closeWrite half-closes c where it can: a TCP and a Unix socket can.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// Replay returns c with reads that return pending first: the bytes a
// first-byte check read.
func Replay(c net.Conn, pending []byte) net.Conn {
	return &replayConn{Conn: c, pending: pending}
}

// replayConn is a stream's connection whose reads return the bytes the
// first-byte check read first.
type replayConn struct {
	net.Conn
	pending []byte
}

func (c *replayConn) Read(b []byte) (int, error) {
	if len(c.pending) > 0 {
		n := copy(b, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	return c.Conn.Read(b)
}
