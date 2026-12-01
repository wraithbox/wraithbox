package http1

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// streamingOrigin answers /stream with the first bytes of a body it
// never ends, and every other path with "ok".
func streamingOrigin(t *testing.T) *origin {
	t.Helper()
	return newOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stream" {
			_, _ = io.WriteString(w, "ok")
			return
		}
		_, _ = io.WriteString(w, "part")
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	})
}

// readPart reads the head of a streaming response and its first chunk,
// which must be "part". It reads the bytes itself: closing a body that
// http.ReadResponse gave would wait for the body's end.
func (g *guest) readPart() {
	g.t.Helper()
	_ = g.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		line, err := g.r.ReadString('\n')
		if err != nil {
			g.t.Fatalf("reading the response head: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	buf := make([]byte, len("4\r\npart\r\n"))
	if _, err := io.ReadFull(g.r, buf); err != nil || string(buf) != "4\r\npart\r\n" {
		g.t.Fatalf("read %q, %v", buf, err)
	}
}

// TestC02HTTP1Recompute: each stream registers one recompute check. A
// recompute that no longer allows the request in flight resets the
// stream inside its response, and one between requests passes it.
func TestC02HTTP1Recompute(t *testing.T) {
	e := newEnv(t, streamingOrigin(t))
	up := &readingConn{}
	e.under = func(c net.Conn) net.Conn {
		up.Conn = c
		return up
	}
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	// The guest has the response before the proxy is between requests,
	// and the idle watch's read marks that it is.
	up.waitReading(t)
	e.policy.deny.Store(true)
	g.ctl.recompute(&policy.Policy{Generation: 2})
	if g.ctl.hasEnded() {
		t.Fatal("a recompute between requests ended the stream")
	}
	e.policy.deny.Store(false)
	g.send(get("/stream"))
	g.readPart()
	e.policy.deny.Store(true)
	g.ctl.recompute(&policy.Policy{Generation: 3})
	g.wantEnd("reset")
	if n := g.ctl.checks.Load(); n != 1 {
		t.Errorf("%d recompute checks, want 1 per stream", n)
	}
}

// readingConn is the upstream socket, and records whether a read is
// under way.
type readingConn struct {
	net.Conn
	reading atomic.Bool
}

func (c *readingConn) Read(b []byte) (int, error) {
	c.reading.Store(true)
	defer c.reading.Store(false)
	return c.Conn.Read(b)
}

// waitReading waits, for at most 10 seconds, until a read is under way.
// After the guest got a whole response, that read is the idle watch's,
// which starts once no request is in flight.
func (c *readingConn) waitReading(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !c.reading.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the idle watch didn't read the upstream connection")
		}
	}
}

// TestC02HTTP1PolicyChange: the steps decide each request by the policy
// in effect at that moment, so a request after a change that refuses it
// gets the refusal, logged with the current mode, and never reaches the
// origin.
func TestC02HTTP1PolicyChange(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	g := e.start(stream.ModeAudit)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	// The new policy puts the host in enforce: no endpoint is in audit.
	g.ctl.policy.Store(&policy.Policy{Generation: 2})
	e.policy.refuse.Store(&httpreq.Refusal{Status: http.StatusForbidden, Rule: "http-no-rule", Detail: "test"})
	g.send(get("/b"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusForbidden, "http-no-rule")
	if reqs := o.requests(); len(reqs) != 1 || reqs[0].uri != "/a" {
		t.Errorf("the origin got %d requests, want /a only", len(reqs))
	}
}

// TestC02HTTP1HTTP10Unframed: an HTTP/1.0 guest that asked to keep the
// stream gets a body of unknown length unframed, and the stream closes
// after it, so the body's end is the stream's.
func TestC02HTTP1HTTP10Unframed(t *testing.T) {
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "a")
		_ = http.NewResponseController(w).Flush()
		_, _ = io.WriteString(w, "b")
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send("GET / HTTP/1.0\r\nHost: example.com\r\nConnection: keep-alive\r\n\r\n")
	resp := g.response()
	if !resp.Close || resp.Body != "ab" {
		t.Errorf("got close=%v body %q, want a close and ab", resp.Close, resp.Body)
	}
	g.wantEnd("close")
}

// TestC02HTTP1UpstreamIdleClose: a kept upstream connection that the
// server closed between two requests closes the guest's stream with no
// answer, as the server's own idle close would, and no 502. The idle
// watch closes it at the server's close, before the guest's next
// request (I869).
func TestC02HTTP1UpstreamIdleClose(t *testing.T) {
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		_ = rw.Flush()
		_ = c.Close()
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	g.wantEnd("close")
	_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(g.r); len(b) != 0 {
		t.Errorf("the guest got %q", b)
	}
	if strings.Contains(e.logs.String(), RuleUpstreamRequestFailed) {
		t.Errorf("the idle close was refused:\n%s", e.logs.String())
	}
	e.wantLog("rule=" + RuleUpstreamIdleClose + " decision=" + decisionClose)
}

// TestC02HTTP1LateUnsolicitedResponse: a whole response the server sends
// in a segment of its own, a while after its answer to the last request,
// is read by the idle watch and never reaches the guest. The next
// request gets a 502 with upstream-request-failed and never goes
// upstream (I869; I498, the security review of PR #812, round 4,
// finding F20).
func TestC02HTTP1LateUnsolicitedResponse(t *testing.T) {
	upstreamGot := make(chan string, 1)
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		_ = rw.Flush()
		time.Sleep(150 * time.Millisecond)
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nstale")
		_ = rw.Flush()
		b, _ := io.ReadAll(rw)
		upstreamGot <- string(b)
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	e.waitLog("upstream bytes while idle")
	g.send(get("/b"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
	_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(g.r); len(b) != 0 {
		t.Errorf("the guest got %q after the refusal", b)
	}
	select {
	case got := <-upstreamGot:
		if got != "" {
			t.Errorf("the origin got %q after /a", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the upstream connection wasn't closed")
	}
}

// TestC02HTTP1ResponseTimeouts: a response head that doesn't come within
// its bound gets a 502, and a response body that pauses longer than its
// bound resets the stream, both with upstream-request-failed.
func TestC02HTTP1ResponseTimeouts(t *testing.T) {
	t.Run("head", func(t *testing.T) {
		o := newOrigin(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		e := newEnv(t, o)
		e.h.responseHead = 100 * time.Millisecond
		g := e.start(stream.ModeInspect)
		g.send(get("/"))
		e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
	})
	t.Run("body pause", func(t *testing.T) {
		e := newEnv(t, streamingOrigin(t))
		e.h.responsePause = 100 * time.Millisecond
		g := e.start(stream.ModeInspect)
		g.send(get("/stream"))
		g.readPart()
		g.wantEnd("reset")
		e.wantLog("rule=" + RuleUpstreamRequestFailed + " decision=" + decisionReset)
	})
}

// growBody is a body step that adds bytes to the body.
type growBody struct{}

func (growBody) Body(_ *httpreq.Request, body io.Reader) io.Reader {
	return io.MultiReader(body, strings.NewReader("extra"))
}

// TestC02HTTP1BodyLength: a body with a length that the body step made
// longer resets the stream with http-transfer-coding, and the origin
// never gets a whole request.
func TestC02HTTP1BodyLength(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	e.steps.Body = growBody{}
	g := e.start(stream.ModeInspect)
	g.send("POST / HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nhello")
	g.wantEnd("reset")
	e.wantLog("rule=" + httpreq.RuleTransferCoding + " decision=" + decisionReset)
	for _, r := range o.requests() {
		if r.bodyErr == nil {
			t.Errorf("the origin got a whole request with the body %q", r.body)
		}
	}
}

// gateStep is a step after the policy step. Its hook, when set, runs
// at each Apply.
type gateStep struct {
	hook atomic.Pointer[func()]
}

func (s *gateStep) Apply(*httpreq.Request) *httpreq.Refusal {
	if f := s.hook.Load(); f != nil {
		(*f)()
	}
	return nil
}

// TestC02HTTP1RecomputeBeforeWatch: a recompute that lands after the
// policy step passed a later request of a kept stream, and before the
// request is in flight, still resets the stream, and the request never
// reaches the origin (S07-01-per-vm-policy, "Open streams"; I498, the
// code review of PR #812, round 2, finding F9).
func TestC02HTTP1RecomputeBeforeWatch(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	gate := &gateStep{}
	e.steps.DependencyGate = gate
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	recompute := func() {
		e.policy.deny.Store(true)
		g.ctl.recompute(&policy.Policy{Generation: 2})
	}
	gate.hook.Store(&recompute)
	g.send(get("/b"))
	g.wantEnd("reset")
	e.wantLog("rule=" + handoff.RulePolicyRecomputed + " decision=" + decisionReset + " check=policy-recomputed")
	if reqs := o.requests(); len(reqs) != 1 || reqs[0].uri != "/a" {
		t.Errorf("the origin got %d requests, want /a only", len(reqs))
	}
}

// nilCheckStep is a policy step whose OpenCheck gives no check.
type nilCheckStep struct{ passStep }

func (*nilCheckStep) OpenCheck(*httpreq.Request) func(*policy.Policy) egressmsg.Check { return nil }

// TestC02HTTP1NilOpenCheck: a policy step that gives a nil check fails
// the check when AddCheck runs it at the first request, so the stream
// is reset rather than the hand-off's worker panicking, and nothing goes
// upstream.
func TestC02HTTP1NilOpenCheck(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	e.steps.Policy = &nilCheckStep{}
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	g.wantEnd("reset")
	e.wantNoUpstream(o)
	var c conn
	c.checker = &nilCheckStep{}
	c.inFlight.Store(&httpreq.Request{})
	if got := c.recheck(nil); got != checkOpenCheckMissing {
		t.Errorf("recheck = %q, want %s", got, checkOpenCheckMissing)
	}
}

// TestC02HTTP1RecomputeBeforeAddCheck: a recompute that lands after the
// policy step passed a stream's first request, and before its check is
// registered, still resets the stream, since AddCheck runs the check at
// once against the policy in effect, and nothing goes upstream.
func TestC02HTTP1RecomputeBeforeAddCheck(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	gate := &gateStep{}
	e.steps.DependencyGate = gate
	g := e.start(stream.ModeInspect)
	recompute := func() {
		e.policy.deny.Store(true)
		g.ctl.recompute(&policy.Policy{Generation: 2})
	}
	gate.hook.Store(&recompute)
	g.send(get("/a"))
	g.wantEnd("reset")
	e.wantNoUpstream(o)
}

// TestC02HTTP1ResetWaitingForHead: a stream reset while its request
// waits for the response head ends with the reset alone: the guest gets
// no 502 and no upstream-request-failed is logged, though the reset
// closed the upstream connection before Done closed (I498, the security
// review of PR #812, round 3, finding F15).
func TestC02HTTP1ResetWaitingForHead(t *testing.T) {
	arrived := make(chan struct{}, 1)
	o := newOrigin(t, func(_ http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-r.Context().Done()
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/slow"))
	select {
	case <-arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("the request didn't reach the origin")
	}
	e.policy.deny.Store(true)
	g.ctl.recompute(&policy.Policy{Generation: 2})
	g.wantEnd("reset")
	_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(g.r); len(b) != 0 {
		t.Errorf("the guest got %q", b)
	}
	if strings.Contains(e.logs.String(), RuleUpstreamRequestFailed) {
		t.Errorf("the reset was logged as a failed request:\n%s", e.logs.String())
	}
}

// TestC02HTTP1UnsolicitedResponse: a whole response the server sent
// after a HEAD's response, which keeps the stream open, isn't the
// answer to the next request. That request gets a 502 with
// upstream-request-failed and never goes upstream (I498, the code
// review of PR #812, round 3, finding F19).
func TestC02HTTP1UnsolicitedResponse(t *testing.T) {
	upstreamGot := make(chan string, 4)
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\n" +
			"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi")
		_ = rw.Flush()
		b, _ := io.ReadAll(rw)
		upstreamGot <- string(b)
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send("HEAD /a HTTP/1.1\r\nHost: example.com\r\n\r\n")
	_ = g.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(g.r, &http.Request{Method: http.MethodHead})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("the HEAD's response: %v, %v", resp, err)
	}
	_ = resp.Body.Close()
	g.send(get("/b"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
	select {
	case got := <-upstreamGot:
		if got != "" {
			t.Errorf("the origin got %q after the HEAD", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the upstream connection wasn't closed")
	}
}

// TestC02HTTP1UpstreamJunkAfterResponse: bytes a server sent after a
// whole response, and then a close, aren't an idle close: the next
// request gets a 502 with upstream-request-failed (I498, the code
// review of PR #812, round 2, finding F11).
func TestC02HTTP1UpstreamJunkAfterResponse(t *testing.T) {
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nokJUNK")
		_ = rw.Flush()
		_ = c.Close()
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	g.send(get("/b"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
}

// refusingConn is an upstream connection whose reads fail with an
// inspect.Refusal, as an upstream TLS connection's first read does when
// the server refused the missing client certificate.
type refusingConn struct{ net.Conn }

func (refusingConn) Read([]byte) (int, error) {
	return 0, &inspect.Refusal{Rule: inspect.RuleClientCertUnsupported}
}

// TestC02HTTP1UpstreamReadRefusal: a refusal on the response's first
// read gets a 502 with the refusal's own rule, not
// upstream-request-failed (I498, the code review of PR #812, finding F3).
func TestC02HTTP1UpstreamReadRefusal(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	dial := e.upstream
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		c, err := dial(ctx, ctl)
		if err != nil {
			return nil, err
		}
		return refusingConn{c}, nil
	}
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, inspect.RuleClientCertUnsupported)
}

// leakBody is a body step whose read returns bytes together with a
// refusal.
type leakBody struct{}

func (leakBody) Body(*httpreq.Request, io.Reader) io.Reader { return leakReader{} }

type leakReader struct{}

func (leakReader) Read(p []byte) (int, error) {
	return copy(p, "LEAK"), &httpreq.Refusal{Status: http.StatusForbidden, Rule: "test-body-refused", Detail: "test"}
}

// TestC02HTTP1BodyRefusalSendsNothing: a body step's read that returns
// bytes and a refusal sends none of those bytes upstream, and the guest
// gets the refusal (I498, the security review of PR #812, finding F4).
func TestC02HTTP1BodyRefusalSendsNothing(t *testing.T) {
	for _, framing := range []string{"Content-Length: 5\r\n\r\nhello", "Transfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n"} {
		o := newOrigin(t, nil)
		e := newEnv(t, o)
		e.steps.Body = leakBody{}
		g := e.start(stream.ModeInspect)
		g.send("POST / HTTP/1.1\r\nHost: example.com\r\n" + framing)
		e.wantRefusal(g, stream.ModeInspect, http.StatusForbidden, "test-body-refused")
		for _, r := range o.requests() {
			if strings.Contains(r.body, "LEAK") || r.bodyErr == nil {
				t.Errorf("the origin got the body %q (error %v)", r.body, r.bodyErr)
			}
		}
	}
}
