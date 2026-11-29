package http1

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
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
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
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
// answer, as the server's own idle close would, and no 502.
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
	g.send(get("/b"))
	g.wantEnd("close")
	_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(g.r); len(b) != 0 {
		t.Errorf("the guest got %q", b)
	}
	if strings.Contains(e.logs.String(), RuleUpstreamRequestFailed) {
		t.Errorf("the idle close was refused:\n%s", e.logs.String())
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
