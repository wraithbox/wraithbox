package http1

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// hijacked is an origin handler that takes the connection, runs serve on
// it, and closes it.
func hijacked(serve func(c net.Conn, rw *bufio.ReadWriter)) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		serve(c, rw)
	}
}

// TestC02HTTP1PipelinedLateBytes: a guest that sends its next request
// with the last one, so the idle watch stops before its goroutine read,
// still gets a 502 with upstream-request-failed when the server sent a
// stale response right after the answer. The answer fills four whole
// TLS records, so on TLS the stale response starts a record of its own,
// which only the probe before the send reads. The stale response never
// reaches the guest, and the request never goes upstream, on plain HTTP
// and on TLS (I869; I498, the reviews of PR #879, round 1, finding F1,
// and the security review's round 2, finding F5).
func TestC02HTTP1PipelinedLateBytes(t *testing.T) {
	const answerSize = 4 * 16 << 10
	head := "HTTP/1.1 200 OK\r\nContent-Length: %05d\r\n\r\n"
	body := strings.Repeat("x", answerSize-len(fmt.Sprintf(head, 0)))
	answer := fmt.Sprintf(head, len(body)) + body
	stale := "HTTP/1.1 200 OK\r\nContent-Length: 65541\r\n\r\nstale" + strings.Repeat("y", 64<<10)
	for _, useTLS := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS], func(t *testing.T) {
			for range 10 {
				upstreamGot := make(chan string, 1)
				o := startOrigin(t, hijacked(func(c net.Conn, rw *bufio.ReadWriter) {
					// One write to the connection, not through rw's 4 KiB
					// buffer, so the TLS records split at each 16 KiB.
					_, _ = c.Write([]byte(answer + stale))
					b, _ := io.ReadAll(rw)
					upstreamGot <- string(b)
				}), useTLS)
				e := newEnv(t, o)
				if useTLS {
					e.upstreamTLS(o)
				}
				g := e.start(stream.ModeInspect)
				g.send(get("/a") + get("/b"))
				if got := g.response().Body; got != body {
					t.Fatalf("the first response has %d bytes, want %d", len(got), len(body))
				}
				e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
				wantOriginGot(t, upstreamGot, "")
			}
		})
	}
}

// wantOriginGot fails the test unless the origin got want after its
// first request, and closed.
func wantOriginGot(t *testing.T, got <-chan string, want string) {
	t.Helper()
	select {
	case s := <-got:
		if s != want {
			t.Errorf("the origin got %q after its first request, want %q", s, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the upstream connection wasn't closed")
	}
}

// TestC02HTTP1PipelinedRefusalAtIdleClose: a pipelined request that the
// steps refuse while the server closes its kept connection gets its
// refusal and its record, every time: the idle watch doesn't end a
// stream whose next request has begun (SEC10-audit; I498, the security
// review of PR #879, round 1, finding F2).
func TestC02HTTP1PipelinedRefusalAtIdleClose(t *testing.T) {
	for range 30 {
		o := newOrigin(t, hijacked(func(_ net.Conn, rw *bufio.ReadWriter) {
			_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
			_ = rw.Flush()
		}))
		e := newEnv(t, o)
		gate := &decideStep{refuse: true}
		e.steps.DependencyGate = gate
		g := e.start(stream.ModeInspect)
		g.send(get("/a") + post(""))
		if got := g.response().Body; got != "ok" {
			t.Fatalf("got %q", got)
		}
		e.wantRefusal(g, stream.ModeInspect, http.StatusForbidden, "test-gate")
	}
}

// decideStep passes a stream's first request. On a later one it calls
// before, then refuses it with test-gate when refuse is set.
type decideStep struct {
	calls  atomic.Int32
	refuse bool
	before func()
}

func (s *decideStep) Apply(*httpreq.Request) *httpreq.Refusal {
	if s.calls.Add(1) == 1 {
		return nil
	}
	if s.before != nil {
		s.before()
	}
	if s.refuse {
		return &httpreq.Refusal{Status: http.StatusForbidden, Rule: "test-gate", Detail: "the test refused it"}
	}
	return nil
}

// TestC02HTTP1StepAtIdleClose: the server closes its kept connection
// while the steps decide the next request. A refusal gets its answer and
// its record. A request that passes doesn't go upstream: the idle watch
// recorded the close, or the probe before the send found it, and the
// stream closes with no answer and upstream-idle-close (SEC10-audit;
// I498, the reviews of PR #879, round 1, findings F2 and the code
// review's F2).
func TestC02HTTP1StepAtIdleClose(t *testing.T) {
	for _, refuse := range []bool{true, false} {
		t.Run(map[bool]string{true: "refused", false: "passed"}[refuse], func(t *testing.T) {
			closeNow, closed := make(chan struct{}), make(chan struct{})
			o := newOrigin(t, hijacked(func(c net.Conn, rw *bufio.ReadWriter) {
				_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
				_ = rw.Flush()
				<-closeNow
				_ = c.Close()
				close(closed)
			}))
			e := newEnv(t, o)
			e.steps.DependencyGate = &decideStep{refuse: refuse, before: func() {
				close(closeNow)
				<-closed
				// The watch's read sees the close.
				time.Sleep(50 * time.Millisecond)
			}}
			g := e.start(stream.ModeInspect)
			g.send(get("/a"))
			if got := g.response().Body; got != "ok" {
				t.Fatalf("got %q", got)
			}
			g.send(get("/b"))
			if refuse {
				e.wantRefusal(g, stream.ModeInspect, http.StatusForbidden, "test-gate")
				return
			}
			g.wantEnd("close")
			wantNoBytes(t, g)
			e.wantLog("rule=" + RuleUpstreamIdleClose + " decision=" + decisionClose)
			if reqs := o.requests(); len(reqs) != 1 {
				t.Errorf("the origin got %d requests, want /a only", len(reqs))
			}
		})
	}
}

// wantNoBytes fails the test when the guest got a byte more.
func wantNoBytes(t *testing.T, g *guest) {
	t.Helper()
	_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, _ := io.ReadAll(g.r); len(b) != 0 {
		t.Errorf("the guest got %q", b)
	}
}

// TestC02HTTP1UpstreamCloseAfterRequest: a server that reads the next
// request on its kept connection and closes it with no response closes
// the guest's stream with no answer and upstream-idle-close, so the
// guest's client retries, and no 502 (I498, the code reviews of PR
// #812, finding F2, and of PR #879, round 1, finding F2).
func TestC02HTTP1UpstreamCloseAfterRequest(t *testing.T) {
	o := newOrigin(t, hijacked(func(_ net.Conn, rw *bufio.ReadWriter) {
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		_ = rw.Flush()
		_, _ = http.ReadRequest(rw.Reader)
	}))
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("got %q", got)
	}
	g.send(get("/b"))
	g.wantEnd("close")
	wantNoBytes(t, g)
	if strings.Contains(e.logs.String(), RuleUpstreamRequestFailed) {
		t.Errorf("the close was refused:\n%s", e.logs.String())
	}
	e.wantLog("rule=" + RuleUpstreamIdleClose + " decision=" + decisionClose)
}
