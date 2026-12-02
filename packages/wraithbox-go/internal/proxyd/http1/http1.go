// Package http1 serves HTTP/1.1 on an inspected stream, TLS that
// internal/proxyd/inspect terminated or plain HTTP on port 80
// (S07-08-requests-and-credentials, "Request form";
// S07-15-non-http-streams, "Inside TLS on an inspected host" and "HTTP/1.1
// connections";
// S07-16-tls-and-tunnels). Its Handler is inspect's HTTPHandler.
//
// For each request on the stream it reads the head with httpreq's
// strict reader under a deadline from the request's first byte
// (http-header-timeout), passes the request through the steps of
// S07-08-requests-and-credentials, "Order of the steps", and only then
// opens the upstream connection, once per stream, and sends a request
// it builds itself: origin form with the canonical path, `Host` from the
// stream's binding, no hop-by-hop field and the framing of the body as
// it is sent. The response goes back with its header fields through the
// response step. A WebSocket upgrade that the steps allowed relays both
// ways unchanged after the upstream's 101. Any other 101 resets the
// stream with http-tunnel. Each recompute of the policy checks the
// request in flight again, a WebSocket relay included, and resets the
// stream when the new policy no longer allows it (S07-01-per-vm-policy,
// "Open streams").
//
// Every byte read here is the guest's, or a server's the guest picked,
// so each check fails closed (SEC05-default-deny). A refused request
// gets a short text/plain answer that names the rule and the host,
// never the guest's bytes, and the stream closes after it. Each refusal
// is logged with its rule through internal/ratelog and given to the
// audit hook (SEC10-audit, NFR06-explained-refusals). Audit mode relaxes
// none of this package's refusals (S07-16-tls-and-tunnels, "Not relaxed
// by audit mode or approvals"), so nothing here reads the mode but the
// log. The package has no OS code.
package http1

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// The rules of this package. The refusals of the request head and the
// steps carry httpreq's rules, and a failed upstream connection the
// rule of internal/proxyd/upstream or inspect.
const (
	// RuleHeaderTimeout: a request's head didn't arrive within
	// HeaderTimeout of its first byte (S07-15-non-http-streams, "Inside
	// TLS on an inspected host"). The stream is reset.
	RuleHeaderTimeout = "http-header-timeout"
	// RuleBodyTimeout: a request body paused for longer than BodyPause.
	// The stream is reset, and the upstream request is left incomplete.
	RuleBodyTimeout = "http-body-timeout"
	// RuleIdleTimeout: no next request began within IdleTimeout of the
	// last response. The stream is closed.
	RuleIdleTimeout = "http-idle-timeout"
	// RuleUpstreamIdleClose: the server closed a kept upstream connection
	// before any byte of a response. The stream is closed with no answer,
	// as the server's own idle close would close it
	// (S07-15-non-http-streams, "HTTP/1.1 connections").
	RuleUpstreamIdleClose = "upstream-idle-close"
	// RuleUpstreamRequestFailed: the upstream connection failed while
	// wb-proxyd sent a request or read its response, or the response
	// wasn't in the form of RFC 9112 (S07-15-non-http-streams,
	// "HTTP/1.1 connections").
	RuleUpstreamRequestFailed = "upstream-request-failed"
	// RuleTunnel: an upstream 101 to a request that wasn't a WebSocket
	// upgrade the steps allowed (S07-15-non-http-streams, "Protocol
	// switches").
	RuleTunnel = httpreq.RuleTunnel
	// RuleUpstreamWriteTimeout: a write upstream in a WebSocket relay
	// didn't finish within UpstreamWriteTimeout. The stream is reset
	// (S07-20-handoff-sockets, "Stream bounds").
	RuleUpstreamWriteTimeout = stream.RuleUpstreamWriteTimeout
)

// checkOpenCheckMissing is the check that fails when the policy step's
// OpenCheck gave no check for a request, so a recompute resets the
// stream rather than panic on a nil check (SEC05-default-deny).
const checkOpenCheckMissing egressmsg.Check = "http-open-check-missing"

// Bounds fixed in code (SEC13-bounded-resources; S07-15-non-http-streams,
// "HTTP/1.1 connections"; S04-08-records-and-bounds).
const (
	// HeaderTimeout runs from a request's first byte to the end of its
	// head. On the first request it runs from the hand-over to Serve,
	// once the request line arrived.
	HeaderTimeout = 10 * time.Second
	// IdleTimeout runs from the end of a response to the next request's
	// first byte.
	IdleTimeout = 2 * time.Minute
	// IdleProbe bounds the read of a kept upstream connection before a
	// later request, after the idle watch stopped without a byte
	// (checkIdle). The usual case is a server that sent nothing, so each
	// later request on a kept connection waits IdleProbe before it goes
	// upstream, whether it was pipelined or not. The probe runs for an old
	// watch too: Go doesn't tell when the watch's goroutine has entered
	// its read, and a goroutine can wait to run for any time, so the age
	// of a watch doesn't prove that its read took what was in the socket
	// (I498, the code review of PR #879, round 2, finding F8).
	IdleProbe = time.Millisecond
	// probeTries bounds the idle probes whose read timed out with unread
	// bytes in the socket, after which a later request is refused
	// (checkIdle; S07-15-non-http-streams, "Upstream failures").
	probeTries = 3
	// BodyPause bounds each wait for the next bytes of a request body.
	BodyPause = 30 * time.Second
	// UpstreamWriteTimeout bounds each write upstream but the first on
	// plain HTTP, which inspect.Terminator.Upstream bounds by
	// stream.FirstSendTimeout. It bounds each write of a WebSocket relay
	// upstream too (relay).
	UpstreamWriteTimeout = 30 * time.Second
	// ResponseHeadTimeout bounds the wait from a request's end to its
	// response head. A model's answer can take minutes before its head.
	ResponseHeadTimeout = 10 * time.Minute
	// ResponsePause bounds each wait for the next bytes of a response
	// body.
	ResponsePause = 5 * time.Minute
	// AnswerTimeout bounds the write of a refusal's answer to the guest.
	AnswerTimeout = 5 * time.Second
	// ResponseHeadCap caps the bytes read from upstream for a response's
	// head, interim responses included. net/http's reader has no cap of
	// its own.
	ResponseHeadCap = 1 << 20
)

// OpenChecker is what the HTTP policy step implements so that each
// recompute checks the request in flight again (S07-01-per-vm-policy,
// "Open streams"). OpenCheck returns the check for req: it returns a
// check name when the new policy no longer allows req. The step that
// holds req's binding, the injection step (I710), must also fail it
// when that binding is gone or changed. Nothing in this package does
// that yet. A nil check fails as http-open-check-missing
// (SEC05-default-deny). The stream registers one check at its first
// request that passed the steps, and it checks the request whose
// response is in flight, a WebSocket relay included, and passes between
// requests. Without it no request goes upstream: each is refused with
// http-step-missing (SEC05-default-deny).
type OpenChecker interface {
	OpenCheck(req *httpreq.Request) func(*policy.Policy) egressmsg.Check
}

// Config is what New needs.
type Config struct {
	// Steps gives the steps for a stream's requests. A nil Steps, or a
	// nil result, refuses every request with http-step-missing. Serve
	// calls it once per stream, so each step's Apply decides by
	// Control.Policy() at the moment it runs, never by the policy at the
	// hand-off: a recompute between two requests decides the second.
	Steps func(s *stream.Inspected) *httpreq.Steps
	// Audit takes each refusal, or is nil until M3.10 connects it.
	Audit handoff.Audit
	// Log is the logger; nil means slog.Default(). Refusals go through
	// internal/ratelog with LogWindow.
	Log *slog.Logger
	// LogWindow is ratelog's window; zero means ratelog.Window.
	LogWindow time.Duration
}

// Handler serves HTTP/1.1 on inspected streams. It implements
// inspect.HTTPHandler.
type Handler struct {
	steps    func(s *stream.Inspected) *httpreq.Steps
	audit    handoff.Audit
	log      *slog.Logger
	refusals *slog.Logger

	// The bounds, which only tests in this package change.
	headerTimeout time.Duration
	idleTimeout   time.Duration
	bodyPause     time.Duration
	writeTimeout  time.Duration
	responseHead  time.Duration
	responsePause time.Duration
	// now is the idle probe's clock (checkIdle).
	now func() time.Time
}

var _ inspect.HTTPHandler = (*Handler)(nil)

// New returns a Handler.
func New(cfg Config) *Handler {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	window := cfg.LogWindow
	if window == 0 {
		window = ratelog.Window
	}
	return &Handler{
		steps:         cfg.Steps,
		audit:         cfg.Audit,
		log:           log,
		refusals:      ratelog.NewAt(log, window, time.Now),
		headerTimeout: HeaderTimeout,
		idleTimeout:   IdleTimeout,
		bodyPause:     BodyPause,
		writeTimeout:  UpstreamWriteTimeout,
		responseHead:  ResponseHeadTimeout,
		responsePause: ResponsePause,
		now:           time.Now,
	}
}

// conn is one stream on its goroutine.
type conn struct {
	h       *Handler
	s       *inspect.Stream
	ctl     stream.Control
	steps   *httpreq.Steps
	binding httpreq.Binding
	// ctx ends when the stream does.
	ctx context.Context
	gr  *bufio.Reader
	// up and ur are the upstream connection, nil until the first request
	// that passed the steps.
	up net.Conn
	ur *bufio.Reader
	// ul caps what ur reads from up while a response head is read, and
	// counts what it read.
	ul *headLimit
	// checker is the policy step's OpenChecker, nil without one.
	checker OpenChecker
	// watched reports that the stream's recompute check is registered.
	watched bool
	// inFlight is the request whose response is in flight, which each
	// recompute checks, or nil between requests.
	inFlight atomic.Pointer[httpreq.Request]
	// responses counts the responses read whole on up, and readBefore
	// is ul.read when the request in flight began to go upstream.
	responses  int
	readBefore int64
	requests   int
	// idle is the watch of up between requests, nil while none runs, and
	// idleState says whether it may still end the stream.
	idle      *idleWatch
	idleState atomic.Int32
}

// Serve serves the stream's requests until it ends. It ends the stream
// itself: with a close after a refusal, the guest's last request or an
// idle wait, and with a reset for a deadline or a tunnel.
func (h *Handler) Serve(s *inspect.Stream) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-s.Inspected.Control.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	var steps *httpreq.Steps
	var checker OpenChecker
	if h.steps != nil {
		steps = h.steps(s.Inspected)
	}
	if steps != nil {
		checker, _ = steps.Policy.(OpenChecker)
	}
	c := &conn{
		h: h, s: s, ctl: s.Inspected.Control, steps: steps, ctx: ctx, checker: checker,
		binding: httpreq.Binding{Name: s.Inspected.Name, Port: s.Inspected.Port, TLS: s.TLS},
		gr:      bufio.NewReader(s.Conn),
	}
	// The stream has ended when next reports false, so its end closed
	// up and the watch's read fails, or the deadline stops it.
	defer func() { _ = c.stopIdleWatch() }()
	for c.next() {
	}
}

// next serves one request, and reports whether the stream stays open
// for another.
func (c *conn) next() bool {
	req, ok := c.read()
	if !ok {
		return false
	}
	c.requests++
	// Steps.Run refuses every request with http-step-missing when the
	// credential removal step or the policy step is missing
	// (S07-08-requests-and-credentials, "Order of the steps").
	if ref := c.steps.Run(req); ref != nil {
		c.refuse(ref)
		return false
	}
	if !c.watch(req) {
		return false
	}
	if c.up == nil && !c.open() {
		return false
	}
	if !c.send(req) {
		return false
	}
	if !c.respond(req) {
		return false
	}
	c.inFlight.Store(nil)
	c.responses++
	c.startIdleWatch()
	return true
}

// watch marks req as the request in flight, and at the stream's first
// request registers the check each recompute runs on it
// (S07-01-per-vm-policy, "Open streams"; I498, the security review of
// PR #812, finding F1). A policy step with no OpenChecker gives no such
// check, so the request is refused with http-step-missing
// (SEC05-default-deny). AddCheck resets and logs the stream itself
// when the check fails at once.
//
// On a later request the check runs here once more, on req under the
// policy now in effect. A recompute that ran between Steps.Run and the
// store of req saw no request in flight and passed (I498, the code
// review of PR #812, round 2, finding F9). A recompute stores its policy
// before it runs the checks (handoff.Stream.recheck), so either
// Control.Policy() here is that policy, or the recompute runs after the
// store and checks req itself.
func (c *conn) watch(req *httpreq.Request) bool {
	if c.checker == nil {
		c.refuse(&httpreq.Refusal{
			Status: http.StatusInternalServerError, Rule: httpreq.RuleStepMissing,
			Detail: "the HTTP policy step gives no check for a policy recompute",
		})
		return false
	}
	c.inFlight.Store(req)
	if c.watched {
		return c.checkNow()
	}
	c.watched = true
	return c.ctl.AddCheck(c.recheck) == ""
}

// recheck is the stream's recompute check: the policy step's check of
// the request in flight, or "" between requests, when the next request
// passes the steps under the new policy.
func (c *conn) recheck(p *policy.Policy) egressmsg.Check {
	req := c.inFlight.Load()
	if req == nil {
		return ""
	}
	check := c.checker.OpenCheck(req)
	if check == nil {
		return checkOpenCheckMissing
	}
	return check(p)
}

// checkNow runs the stream's recompute check on the request in flight
// under the policy in effect now. When it fails, the stream is reset
// with policy-recomputed and the check is logged (S07-01-per-vm-policy,
// "Open streams"; SEC05-default-deny).
func (c *conn) checkNow() bool {
	check := c.recheck(c.ctl.Policy())
	if check == "" {
		return true
	}
	// The check goes in the record and the audit event, as a recompute's
	// reset in handoff gives it (I498, the security review of PR #812,
	// round 3, finding F16).
	if c.ctl.Reset() {
		c.h.refused(c.s.Inspected, decisionReset, handoff.RulePolicyRecomputed, check,
			slog.String("detail", "the policy in effect no longer allows the request"))
	}
	return false
}
