package http1

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// TestC02HTTP1TransferCoding: each transfer coding S07-08 refuses gets a
// 400 with http-transfer-coding, and nothing goes upstream
// (S07-08-requests-and-credentials, "Transfer coding").
func TestC02HTTP1TransferCoding(t *testing.T) {
	cases := map[string]string{
		"gzip, chunked":         "Transfer-Encoding: gzip, chunked\r\n",
		"chunked, chunked":      "Transfer-Encoding: chunked, chunked\r\n",
		"identity":              "Transfer-Encoding: identity\r\n",
		"two lines":             "Transfer-Encoding: chunked\r\nTransfer-Encoding: chunked\r\n",
		"with a Content-Length": "Transfer-Encoding: chunked\r\nContent-Length: 5\r\n",
	}
	for name, fields := range cases {
		for _, mode := range modes {
			t.Run(name+"/"+mode.String(), func(t *testing.T) {
				o := newOrigin(t, nil)
				e := newEnv(t, o)
				g := e.start(mode)
				g.send("POST / HTTP/1.1\r\nHost: " + testName + "\r\n" + fields + "\r\n0\r\n\r\n")
				e.wantRefusal(g, mode, http.StatusBadRequest, httpreq.RuleTransferCoding)
				e.wantNoUpstream(o)
				if n := e.policy.calls.Load(); n != 0 {
					t.Errorf("the policy step ran %d times", n)
				}
			})
		}
	}
}

// TestC02HTTP1ChunkedAbort: a chunk size that fails to decode ends the
// request with http-transfer-coding, and the upstream gets an
// incomplete request, which it fails to read whole.
func TestC02HTTP1ChunkedAbort(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode.String(), func(t *testing.T) {
			o := newOrigin(t, nil)
			e := newEnv(t, o)
			g := e.start(mode)
			g.send("POST /up HTTP/1.1\r\nHost: " + testName + "\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\nzz\r\n")
			e.wantRefusal(g, mode, http.StatusBadRequest, httpreq.RuleTransferCoding)
			deadline := time.Now().Add(10 * time.Second)
			for len(o.requests()) == 0 && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			reqs := o.requests()
			if len(reqs) != 1 || reqs[0].bodyErr == nil {
				t.Fatalf("the origin read %d requests, want one whose body broke off", len(reqs))
			}
		})
	}
}

// TestC02HTTP1HeadOverCap: a head over 64 KiB gets a 431 with
// http-header-size, and nothing goes upstream.
func TestC02HTTP1HeadOverCap(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode.String(), func(t *testing.T) {
			o := newOrigin(t, nil)
			e := newEnv(t, o)
			g := e.start(mode)
			go func() {
				_, _ = io.WriteString(g.conn, "GET / HTTP/1.1\r\nHost: "+testName+"\r\nX-A: "+strings.Repeat("a", httpreq.HeadCap)+"\r\n\r\n")
			}()
			e.wantRefusal(g, mode, http.StatusRequestHeaderFieldsTooLarge, httpreq.RuleHeaderSize)
			e.wantNoUpstream(o)
		})
	}
}

// TestC02HTTP1Refusals: the head and path refusals of httpreq reach the
// guest through the loop, and nothing goes upstream. Host must be the
// stream's name, the name the guest's SNI gave.
func TestC02HTTP1Refusals(t *testing.T) {
	cases := []struct {
		name, head, rule string
		status           int
	}{
		{"method not a token", "G(T / HTTP/1.1\r\nHost: example.com\r\n\r\n", httpreq.RuleRequestForm, 400},
		{"Host other than the SNI", "GET / HTTP/1.1\r\nHost: example.org\r\n\r\n", httpreq.RuleRequestForm, 400},
		{"absolute form of another host", "GET https://example.org/ HTTP/1.1\r\nHost: example.com\r\n\r\n", httpreq.RuleRequestForm, 400},
		{"underscore in a field name", "GET / HTTP/1.1\r\nHost: example.com\r\nX_Api_Key: k\r\n\r\n", httpreq.RuleRequestForm, 400},
		{"encoded dot segment", get("/%2e%2e/etc"), httpreq.RulePathForm, 400},
		{"encoded slash and dot segment", get("/wget%2F..%2Fcurl"), httpreq.RulePathForm, 400},
		{"TRACE", "TRACE / HTTP/1.1\r\nHost: example.com\r\n\r\n", httpreq.RuleTrace, 403},
		{"TRACK", "TRACK / HTTP/1.1\r\nHost: example.com\r\n\r\n", httpreq.RuleTrace, 403},
		{"CONNECT", "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com\r\n\r\n", httpreq.RuleTunnel, 403},
		{"Upgrade h2c", "GET / HTTP/1.1\r\nHost: example.com\r\nUpgrade: h2c\r\nConnection: Upgrade\r\n\r\n", httpreq.RuleTunnel, 403},
		{"X-HTTP-Method-Override", post("X-HTTP-Method-Override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"X-HTTP-Method", post("X-HTTP-Method: PUT\r\n"), httpreq.RuleMethodOverride, 403},
		{"X-Method-Override", post("X-Method-Override: PATCH\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override in lower case", post("x-http-method-override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override in upper case", post("X-METHOD-OVERRIDE: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override repeated", post("X-HTTP-Method: GET\r\nX-HTTP-Method: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override with dots", post("X.HTTP.Method.Override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override with plus signs", post("X+HTTP+Method: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override with tildes", post("X~Method~Override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override with asterisks", post("x*http*method*override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override with mixed separators", post("X-HTTP-Method.Override: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
		{"method override named in Connection", post("Connection: X-HTTP-Method\r\nX-HTTP-Method: DELETE\r\n"), httpreq.RuleMethodOverride, 403},
	}
	for _, tc := range cases {
		for _, mode := range modes {
			t.Run(tc.name+"/"+mode.String(), func(t *testing.T) {
				o := newOrigin(t, nil)
				e := newEnv(t, o)
				g := e.start(mode)
				g.send(tc.head)
				e.wantRefusal(g, mode, tc.status, tc.rule)
				e.wantNoUpstream(o)
				if n := e.policy.calls.Load(); n != 0 {
					t.Errorf("the policy step ran %d times", n)
				}
			})
		}
	}
}

// TestC02HTTP1RequestForm: the request that goes upstream is origin form
// with the canonical path, userinfo dropped, `Host` from the binding,
// no hop-by-hop field and no field a `Connection` names.
func TestC02HTTP1RequestForm(t *testing.T) {
	cases := []struct{ name, head, uri string }{
		{"dot segments", get("/a/./b/../c"), "/a/c"},
		{"encoded slash stays", get("/@scope%2fname"), "/@scope%2Fname"},
		{"query as received", get("/s?q=a%2fb&x"), "/s?q=a%2fb&x"},
		{"absolute form with userinfo", "GET https://user:pw@example.com/x HTTP/1.1\r\nHost: example.com\r\n\r\n", "/x"},
		{"Host with the stream's port", "GET /p HTTP/1.1\r\nHost: example.com:443\r\n\r\n", "/p"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := forwardOne(t, tc.head)
			if r.uri != tc.uri || r.host != testName {
				t.Errorf("upstream got %q with Host %q, want %q with %q", r.uri, r.host, tc.uri, testName)
			}
		})
	}
}

// TestC02HTTP1HopByHop: no hop-by-hop field and no field a `Connection`
// names goes upstream, and the other fields do.
func TestC02HTTP1HopByHop(t *testing.T) {
	r := forwardOne(t, "GET /h HTTP/1.1\r\nHost: EXAMPLE.com\r\nConnection: X-Hop\r\nX-Hop: 1\r\nKeep-Alive: 5\r\nTE: trailers\r\nX-Kept: 2\r\n\r\n")
	for _, f := range []string{"X-Hop", "Keep-Alive", "Te", "Connection"} {
		if v := r.header.Get(f); v != "" {
			t.Errorf("upstream got %s: %q", f, v)
		}
	}
	if r.host != testName || r.header.Get("X-Kept") != "2" {
		t.Errorf("upstream got Host %q and X-Kept %q", r.host, r.header.Get("X-Kept"))
	}
}

// forwardOne sends head on a new stream, wants the origin's 200, and
// returns the one request the origin got.
func forwardOne(t *testing.T, head string) *recorded {
	t.Helper()
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(head)
	resp := g.response()
	if resp.StatusCode != 200 || resp.Body != "ok" {
		t.Fatalf("got %d %q, want 200 ok", resp.StatusCode, resp.Body)
	}
	reqs := o.requests()
	if len(reqs) != 1 {
		t.Fatalf("the origin got %d requests", len(reqs))
	}
	return reqs[0]
}

// TestC02HTTP1Bodies: a body with a length and a chunked one go upstream
// whole, an `Expect: 100-continue` is answered by wb-proxyd, and a
// chunked response goes back to the guest chunked again without the
// fields the response step removes.
func TestC02HTTP1Bodies(t *testing.T) {
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Set-Cookie", "s=1")
		w.Header().Set("X-Server", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "part one ")
		http.NewResponseController(w).Flush()
		_, _ = io.WriteString(w, "part two")
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send("POST /l HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nhello")
	resp := g.response()
	if got := resp.Body; resp.StatusCode != 201 || got != "part one part two" {
		t.Fatalf("got %d %q", resp.StatusCode, got)
	}
	if resp.Header.Get("Set-Cookie") != "" || resp.Header.Get("X-Server") != "yes" {
		t.Errorf("the response's fields are %v, want X-Server and no Set-Cookie", resp.Header)
	}
	g.send("POST /c HTTP/1.1\r\nHost: example.com\r\nTransfer-Encoding: chunked\r\nExpect: 100-continue\r\n\r\n")
	_ = g.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	line, err := g.r.ReadString('\n')
	if err != nil || line != "HTTP/1.1 100 Continue\r\n" {
		t.Fatalf("got %q, %v, want a 100 Continue", line, err)
	}
	if _, err := g.r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	g.send("3\r\nabc\r\n2\r\nde\r\n0\r\n\r\n")
	_ = g.response()
	reqs := o.requests()
	if len(reqs) != 2 || reqs[0].body != "hello" || reqs[1].body != "abcde" || len(reqs[1].te) != 1 {
		t.Fatalf("the origin got %d requests: %+v", len(reqs), reqs)
	}
	if reqs[1].header.Get("Expect") != "" {
		t.Error("an Expect went upstream")
	}
}

// TestC02HTTP1KeepAlive: three requests on one stream reach the upstream
// on one connection, opened once.
func TestC02HTTP1KeepAlive(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	for i := range 3 {
		g.send(get("/" + string(rune('a'+i))))
		resp := g.response()
		if got := resp.Body; got != "ok" {
			t.Fatalf("request %d got %q", i, got)
		}
	}
	if n := o.conns.Load(); n != 1 {
		t.Errorf("the origin got %d connections, want 1", n)
	}
	if n := e.dials.Load(); n != 1 {
		t.Errorf("%d upstream opens, want 1", n)
	}
	g.send("GET /last HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
	resp := g.response()
	if !resp.Close {
		t.Error("the last response doesn't close")
	}
	g.wantEnd("close")
}

// TestC02HTTP1KeepAliveTLS: on a kept TLS connection, the read deadline
// that stops the idle watch before each later request leaves the
// connection usable, and every request gets its own answer (I869).
func TestC02HTTP1KeepAliveTLS(t *testing.T) {
	o := startOrigin(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok "+r.URL.Path)
	}, true)
	e := newEnv(t, o)
	e.upstreamTLS(o)
	g := e.start(stream.ModeInspect)
	for i := range 3 {
		path := "/" + string(rune('a'+i))
		g.send(get(path))
		if got := g.response().Body; got != "ok "+path {
			t.Fatalf("request %d got %q", i, got)
		}
		// The idle watch has its read waiting when the next request comes.
		time.Sleep(20 * time.Millisecond)
	}
	if n := o.conns.Load(); n != 1 {
		t.Errorf("the origin got %d connections, want 1", n)
	}
	g.send("GET /last HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n")
	if resp := g.response(); !resp.Close || resp.Body != "ok /last" {
		t.Errorf("the last response is %+v", resp)
	}
	g.wantEnd("close")
}

// TestC02HTTP1RefusedOpensNothing: a stream whose first request the
// policy step refuses opens no upstream connection.
func TestC02HTTP1RefusedOpensNothing(t *testing.T) {
	for _, mode := range modes {
		t.Run(mode.String(), func(t *testing.T) {
			o := newOrigin(t, nil)
			e := newEnv(t, o)
			e.policy.refuse.Store(&httpreq.Refusal{Status: 403, Rule: "http-no-rule", Detail: "test"})
			g := e.start(mode)
			g.send(get("/"))
			e.wantRefusal(g, mode, http.StatusForbidden, "http-no-rule")
			e.wantNoUpstream(o)
		})
	}
}

// TestC02HTTP1StepMissing: without the policy step, or without the
// credential removal step, a request gets a 500 with http-step-missing.
func TestC02HTTP1StepMissing(t *testing.T) {
	for _, missing := range []string{"policy", "removal", "all", "recompute check"} {
		for _, mode := range modes {
			t.Run(missing+"/"+mode.String(), func(t *testing.T) {
				o := newOrigin(t, nil)
				e := newEnv(t, o)
				switch missing {
				case "policy":
					e.steps.Policy = nil
				case "removal":
					e.steps.RemoveCredentials = nil
				case "recompute check":
					e.steps.Policy = &passStep{}
				default:
					e.steps = nil
				}
				g := e.start(mode)
				g.send(get("/"))
				e.wantRefusal(g, mode, http.StatusInternalServerError, httpreq.RuleStepMissing)
				e.wantNoUpstream(o)
			})
		}
	}
}

// TestC02HTTP1HeaderTimeout: a head that doesn't arrive within the
// deadline resets the stream with http-header-timeout, on the first
// request and on a later one.
func TestC02HTTP1HeaderTimeout(t *testing.T) {
	for _, later := range []bool{false, true} {
		for _, mode := range modes {
			t.Run(fmt.Sprintf("later=%v/%s", later, mode), func(t *testing.T) {
				o := newOrigin(t, nil)
				e := newEnv(t, o)
				e.h.headerTimeout = 200 * time.Millisecond
				g := e.start(mode)
				if later {
					g.send(get("/"))
					_ = g.response().Body
				}
				g.send("GET / HTTP/1.1\r\nHost: exam")
				g.wantEnd("reset")
				e.wantLog("rule="+RuleHeaderTimeout+" decision="+decisionReset, "mode="+mode.String())
			})
		}
	}
}

// TestHTTP1IdleTimeout: no next request within the idle bound closes
// the stream with http-idle-timeout.
func TestHTTP1IdleTimeout(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	e.h.idleTimeout = 200 * time.Millisecond
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	_ = g.response().Body
	g.wantEnd("close")
	e.wantLog("rule=" + RuleIdleTimeout + " decision=" + decisionClose)
}

// TestHTTP1BodyTimeout: a body that pauses past the bound resets the
// stream with http-body-timeout.
func TestHTTP1BodyTimeout(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	e.h.bodyPause = 200 * time.Millisecond
	g := e.start(stream.ModeInspect)
	g.send("POST / HTTP/1.1\r\nHost: example.com\r\nContent-Length: 10\r\n\r\nabc")
	g.wantEnd("reset")
	e.wantLog("rule=" + RuleBodyTimeout + " decision=" + decisionReset)
}

// certError is an upstream error whose text holds a name from the
// server's certificate, and which wraps the refusal with its rule.
type certError struct{ ref error }

func (e *certError) Error() string {
	return "x509: certificate is valid for corp-internal-ca.wraith.test, not example.com"
}
func (e *certError) Unwrap() error { return e.ref }

// TestC02HTTP1UpstreamRefused: a refused upstream connection gets a 502
// that names the rule only. Neither the answer nor the log holds the
// error's text, which can hold names from the server's certificate.
func TestC02HTTP1UpstreamRefused(t *testing.T) {
	cases := []struct {
		name string
		err  error
		rule string
	}{
		{"TLS verify", &certError{ref: &inspect.Refusal{Rule: inspect.RuleUpstreamVerify}}, inspect.RuleUpstreamVerify},
		{"dial refusal", &certError{ref: &upstream.Refusal{Rule: upstream.RuleConnectFailed}}, string(upstream.RuleConnectFailed)},
		{"other error", &certError{}, string(upstream.RuleConnectFailed)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.upstream = func(context.Context, *fakeCtl) (net.Conn, error) { return nil, tc.err }
			g := e.start(stream.ModeInspect)
			g.send(get("/"))
			resp := g.response()
			text := resp.Body
			if resp.StatusCode != http.StatusBadGateway || !strings.Contains(text, tc.rule) {
				t.Fatalf("got %d %q, want a 502 naming %s", resp.StatusCode, text, tc.rule)
			}
			g.wantEnd("close")
			if strings.Contains(text, "corp-internal") || strings.Contains(e.logs.String(), "corp-internal") {
				t.Errorf("the certificate's name leaked: %q", text)
			}
			e.wantLog("rule=" + tc.rule + " decision=" + decisionRefuse)
		})
	}
}

// TestC02HTTP1UpstreamBroken: an upstream that closes without a response
// gets the guest a 502 with upstream-request-failed.
func TestC02HTTP1UpstreamBroken(t *testing.T) {
	o := newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, _, err := hj.Hijack()
		if err == nil {
			_ = c.Close()
		}
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
}

// websocketOrigin answers each request with a 101 whose Upgrade is
// upgrade, and then echoes what it reads.
func websocketOrigin(t *testing.T, upgrade string) *origin {
	t.Helper()
	return newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: " + upgrade + "\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: x\r\n\r\n")
		_ = rw.Flush()
		_, _ = io.Copy(c, rw)
	})
}

const wsRequest = "GET /ws HTTP/1.1\r\nHost: example.com\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: k\r\nSec-WebSocket-Version: 13\r\n\r\n"

// TestC02HTTP1WebSocket: an allowed WebSocket upgrade is registered as
// an open stream and relays both ways unchanged.
func TestC02HTTP1WebSocket(t *testing.T) {
	o := websocketOrigin(t, "websocket")
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(wsRequest)
	resp := g.response()
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-Websocket-Accept") != "x" {
		t.Fatalf("got %d %v", resp.StatusCode, resp.Header)
	}
	if n := g.ctl.checks.Load(); n != 1 {
		t.Errorf("%d recompute checks, want 1 per stream", n)
	}
	g.send("\x81\x02hi")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(g.r, buf); err != nil || string(buf) != "\x81\x02hi" {
		t.Fatalf("echo %q, %v", buf, err)
	}
	reqs := o.requests()
	if len(reqs) != 1 || reqs[0].header.Get("Upgrade") != "websocket" || reqs[0].header.Get("Sec-Websocket-Key") != "k" {
		t.Errorf("upstream got %+v", reqs)
	}
	_ = g.conn.Close()
	g.wantEnd("close")
}

// TestC02HTTP1WebSocketUpstreamNotReading is I980 on an inspected host:
// after the 101, the guest fills the WebSocket relay toward an origin
// that doesn't read, so the relay blocks in its write upstream. Whether
// the guest's side then closes, as wb-netd's close of the stream's
// socket does, or stays open, the write's bound passes, the stream is
// reset and gives its place back, and the refusal is logged with
// upstream-write-timeout (S07-20-handoff-sockets, "Stream bounds";
// SEC13-bounded-resources).
//
// The guest sends until the relay's write upstream has blocked, as a
// watch on the upstream socket sees it, not a fixed amount: how much
// the loopback buffers take differs by OS, and on Windows they once took
// 320 KiB without blocking the write (I1016).
func TestC02HTTP1WebSocketUpstreamNotReading(t *testing.T) {
	for _, guestCloses := range []bool{true, false} {
		t.Run("guest closes "+strconv.FormatBool(guestCloses), func(t *testing.T) {
			release := make(chan struct{})
			o := notReadingOrigin(t, release)
			defer close(release)
			e := newEnv(t, o)
			e.h.writeTimeout = time.Second
			watch := &writeWatch{}
			e.under = func(c net.Conn) net.Conn { return watch.wrap(t, c) }
			g := e.start(stream.ModeInspect)
			g.send(wsRequest)
			if resp := g.response(); resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("got %d", resp.StatusCode)
			}
			fillUntilBlocked(t, g.conn, watch)
			if guestCloses {
				_ = g.conn.Close()
			}
			g.wantEnd("reset")
			e.wantLog("rule="+RuleUpstreamWriteTimeout+" decision="+decisionReset, "check=write-deadline",
				"how="+RuleUpstreamWriteTimeout)
		})
	}
}

// notReadingOrigin answers each request with a 101 for a WebSocket, and
// then reads nothing until release closes.
func notReadingOrigin(t *testing.T, release <-chan struct{}) *origin {
	t.Helper()
	return newOrigin(t, func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		// A small receive buffer, where the OS honors it, makes the
		// bytes it takes to block the relay fewer.
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetReadBuffer(4 << 10)
		}
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		<-release
	})
}

// writeWatch is an upstream socket that tells whether a write to it is
// in progress, and since when.
type writeWatch struct {
	net.Conn
	// since is the start of the write in progress in Unix nanoseconds,
	// zero when none runs.
	since atomic.Int64
}

// wrap makes w the relay's upstream socket c, with a fixed, small send
// buffer set before any byte goes out. Linux would otherwise grow the
// buffer up to 4 MiB (tcp_wmem) and Windows by its ideal send backlog,
// and the writes toward the origin wouldn't block within fillCap.
// Setting it turns that growth off on both.
func (w *writeWatch) wrap(t *testing.T, c net.Conn) net.Conn {
	t.Helper()
	if tc, ok := c.(*net.TCPConn); ok {
		if err := tc.SetWriteBuffer(upstreamSendBuffer); err != nil {
			t.Errorf("setting the upstream send buffer: %v", err)
		}
	}
	w.Conn = c
	return w
}

func (w *writeWatch) Write(b []byte) (int, error) {
	w.since.Store(time.Now().UnixNano())
	defer w.since.Store(0)
	return w.Conn.Write(b)
}

// pendingFor is how long the write in progress has run, and false when
// none runs.
func (w *writeWatch) pendingFor() (time.Duration, bool) {
	s := w.since.Load()
	if s == 0 {
		return 0, false
	}
	return time.Since(time.Unix(0, s)), true
}

// The bounds of fillUntilBlocked: it fails rather than send more than
// fillCap or run longer than fillLimit, and it takes a write upstream
// that has run for blockedAfter as blocked. blockedAfter is half the
// test's write bound of a second: long enough that a write merely
// preempted or stopped by the garbage collector on a loaded runner
// doesn't count, and short enough that the guest's close comes before
// the bound passes.
const (
	fillCap      = 4 << 20
	fillLimit    = 5 * time.Second
	blockedAfter = 500 * time.Millisecond
	// upstreamSendBuffer is the send buffer of the relay's upstream
	// socket in the test.
	upstreamSendBuffer = 16 << 10
)

// fillUntilBlocked writes to c until the relay's write upstream, as
// watch sees it, has run for blockedAfter: every buffer between the
// relay and the origin that doesn't read is full. While a write
// upstream runs, it sends nothing more, so what it sends stays close to
// what those buffers take.
func fillUntilBlocked(t *testing.T, c net.Conn, watch *writeWatch) {
	t.Helper()
	defer func() { _ = c.SetWriteDeadline(time.Time{}) }()
	chunk := make([]byte, 64<<10)
	end := time.Now().Add(fillLimit)
	sent := 0
	for time.Now().Before(end) {
		ran, pending := watch.pendingFor()
		switch {
		case ran >= blockedAfter:
			return
		case pending:
			time.Sleep(10 * time.Millisecond)
			continue
		case sent >= fillCap:
			t.Fatalf("the relay's write upstream never blocked after the guest sent %d bytes", sent)
		}
		_ = c.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		n, err := c.Write(chunk)
		sent += n
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("writing to the stream after %d bytes: %v", sent, err)
		}
	}
	t.Fatalf("the relay's write upstream never blocked within %v, after the guest sent %d bytes", fillLimit, sent)
}

// TestC02HTTP1Unexpected101: an upstream 101 to a request that wasn't
// an allowed WebSocket upgrade resets the stream with http-tunnel, and
// relays nothing.
func TestC02HTTP1Unexpected101(t *testing.T) {
	cases := []struct{ name, head, upgrade string }{
		{"plain GET", get("/"), "websocket"},
		{"WebSocket answered with h2c", wsRequest, "h2c"},
	}
	for _, tc := range cases {
		for _, mode := range modes {
			t.Run(tc.name+"/"+mode.String(), func(t *testing.T) {
				o := websocketOrigin(t, tc.upgrade)
				e := newEnv(t, o)
				g := e.start(mode)
				g.send(tc.head)
				g.wantEnd("reset")
				e.wantLog("rule="+RuleTunnel+" decision="+decisionReset, "mode="+mode.String())
				_ = g.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				if b, _ := io.ReadAll(bufio.NewReader(g.r)); len(b) != 0 {
					t.Errorf("the guest got %q", b)
				}
			})
		}
	}
}

// TestC02HTTP1OpenCheckRefuses: a stream whose recompute check fails
// at its registration, at the first request that passed the steps, is
// reset by AddCheck, and nothing goes upstream.
func TestC02HTTP1OpenCheckRefuses(t *testing.T) {
	o := websocketOrigin(t, "websocket")
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.ctl.check = "policy-recomputed"
	g.send(wsRequest)
	g.wantEnd("reset")
	e.wantNoUpstream(o)
}

// TestHTTP1ResponseHeadCap: a response head over ResponseHeadCap gets
// the guest a 502 with upstream-request-failed.
func TestHTTP1ResponseHeadCap(t *testing.T) {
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
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\n")
		line := "X-Big: " + strings.Repeat("b", 1000) + "\r\n"
		for range ResponseHeadCap/len(line) + 8 {
			if _, err := rw.WriteString(line); err != nil {
				return
			}
		}
		_ = rw.Flush()
	})
	e := newEnv(t, o)
	g := e.start(stream.ModeInspect)
	g.send(get("/"))
	e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
}
