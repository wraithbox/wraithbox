package http1

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sockunread"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// testName is the name of every test stream.
const testName = "example.com"

// modes are the modes each refusal is tested in: audit mode relaxes
// none of them (S07-16-tls-and-tunnels, "Not relaxed by audit mode or
// approvals").
var modes = []stream.Mode{stream.ModeInspect, stream.ModeAudit}

// fakeCtl is a stream.Control. Reset and Close close the stream's
// connection, Reset with no linger so the client sees a TCP reset, and
// record how the stream ended. As on a handoff.Stream, the end closes
// what CloseOnEnd holds before done closes, and SendWhileOpen runs
// nothing after the end.
type fakeCtl struct {
	conn  net.Conn
	ended chan string
	done  chan struct{}
	once  sync.Once
	// check is what AddCheck returns; checks counts its calls, and
	// registered holds what each call registered. policy is what Policy
	// returns.
	check      egressmsg.Check
	checks     atomic.Int32
	registered []func(*policy.Policy) egressmsg.Check
	policy     atomic.Pointer[policy.Policy]

	endMu   sync.Mutex
	isEnded bool
	closers []io.Closer
}

func newFakeCtl(conn net.Conn) *fakeCtl {
	return &fakeCtl{conn: conn, ended: make(chan string, 1), done: make(chan struct{})}
}

func (c *fakeCtl) end(how string) bool {
	did := false
	c.once.Do(func() {
		did = true
		c.endMu.Lock()
		c.isEnded = true
		closers := c.closers
		c.closers = nil
		c.endMu.Unlock()
		for _, cl := range closers {
			_ = cl.Close()
		}
		close(c.done)
		if tc, ok := c.conn.(*net.TCPConn); ok && how == "reset" {
			_ = tc.SetLinger(0)
		}
		_ = c.conn.Close()
		c.ended <- how
	})
	return did
}

func (c *fakeCtl) Reset() bool           { return c.end("reset") }
func (c *fakeCtl) Close() bool           { return c.end("close") }
func (c *fakeCtl) Done() <-chan struct{} { return c.done }

// WaitPeerClosed waits for the end: no relay runs here.
func (c *fakeCtl) WaitPeerClosed() error {
	<-c.done
	return nil
}

func (c *fakeCtl) Policy() *policy.Policy {
	return c.policy.Load()
}

// AddCheck registers check and, as a handoff.Stream does, runs it at
// once against Policy, resetting the stream when it fails. A check set
// on the fake fails it whatever check returns.
func (c *fakeCtl) AddCheck(check func(*policy.Policy) egressmsg.Check) egressmsg.Check {
	c.checks.Add(1)
	c.endMu.Lock()
	c.registered = append(c.registered, check)
	c.endMu.Unlock()
	failed := c.check
	if failed == "" {
		failed = check(c.policy.Load())
	}
	if failed != "" {
		c.Reset()
	}
	return failed
}

// recompute applies p as a policy recompute does: it runs each
// registered check, and resets the stream at the first that fails.
func (c *fakeCtl) recompute(p *policy.Policy) {
	c.policy.Store(p)
	c.endMu.Lock()
	checks := append([]func(*policy.Policy) egressmsg.Check(nil), c.registered...)
	c.endMu.Unlock()
	for _, check := range checks {
		if check(p) != "" {
			c.Reset()
			return
		}
	}
}

// hasEnded reports whether the stream has ended, without waiting.
func (c *fakeCtl) hasEnded() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *fakeCtl) SendWhileOpen(record func(), send func() error) error {
	c.endMu.Lock()
	if c.isEnded {
		c.endMu.Unlock()
		return handoff.ErrEnded
	}
	if record != nil {
		record()
	}
	c.endMu.Unlock()
	return send()
}

func (c *fakeCtl) CloseOnEnd(cl io.Closer) bool {
	c.endMu.Lock()
	if !c.isEnded {
		c.closers = append(c.closers, cl)
		c.endMu.Unlock()
		return true
	}
	c.endMu.Unlock()
	_ = cl.Close()
	return false
}

// passStep passes every request, and counts its calls. With refuse set
// it refuses them.
type passStep struct {
	calls  atomic.Int32
	refuse atomic.Pointer[httpreq.Refusal]
}

func (p *passStep) Apply(*httpreq.Request) *httpreq.Refusal {
	p.calls.Add(1)
	return p.refuse.Load()
}

// policyStep is a policy step that gives a recompute check, which fails
// with deny set.
type policyStep struct {
	passStep
	deny atomic.Bool
}

func (p *policyStep) OpenCheck(*httpreq.Request) func(*policy.Policy) egressmsg.Check {
	return func(*policy.Policy) egressmsg.Check {
		if p.deny.Load() {
			return "policy-recomputed"
		}
		return ""
	}
}

// dropCookies is a response step that removes Set-Cookie.
type dropCookies struct{}

func (dropCookies) Response(_ *httpreq.Request, h http.Header) { h.Del("Set-Cookie") }
func (dropCookies) Trailer(_ *httpreq.Request, h http.Header)  { h.Del("Set-Cookie") }

// lockedBuffer is a log sink for concurrent writers.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// origin is the test upstream: an httptest server that counts its
// connections and records each request.
type origin struct {
	srv   *httptest.Server
	conns atomic.Int32

	mu   sync.Mutex
	reqs []*recorded
}

// recorded is one request as the origin read it.
type recorded struct {
	method, uri, host string
	header            http.Header
	body              string
	bodyErr           error
	te                []string
}

// newOrigin is an origin on plain HTTP.
func newOrigin(t *testing.T, handler http.HandlerFunc) *origin {
	t.Helper()
	return startOrigin(t, handler, false)
}

// startOrigin is an origin, on TLS when useTLS is set. Its TLS records
// all hold up to 16 KiB from the first, so a test can say where one
// starts.
func startOrigin(t *testing.T, handler http.HandlerFunc, useTLS bool) *origin {
	t.Helper()
	o := &origin{}
	o.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		o.mu.Lock()
		o.reqs = append(o.reqs, &recorded{
			method: r.Method, uri: r.RequestURI, host: r.Host, header: r.Header.Clone(),
			body: string(b), bodyErr: err, te: r.TransferEncoding,
		})
		o.mu.Unlock()
		if err != nil {
			return
		}
		if handler != nil {
			handler(w, r)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	o.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			o.conns.Add(1)
		}
	}
	if useTLS {
		o.srv.TLS = &tls.Config{DynamicRecordSizingDisabled: true, MinVersion: tls.VersionTLS12}
		o.srv.StartTLS()
	} else {
		o.srv.Start()
	}
	t.Cleanup(o.srv.Close)
	return o
}

func (o *origin) requests() []*recorded {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]*recorded(nil), o.reqs...)
}

// env is a Handler with a fake stream around it.
type env struct {
	t       *testing.T
	h       *Handler
	steps   *httpreq.Steps
	removal *passStep
	policy  *policyStep
	logs    *lockedBuffer
	// upstream opens the stream's upstream connection; dials counts
	// its calls.
	upstream func(ctx context.Context, ctl *fakeCtl) (net.Conn, error)
	dials    atomic.Int32
	// under, when set, wraps the socket of the upstream connection, below
	// TLS on a TLS origin.
	under func(net.Conn) net.Conn
}

// socket is c as the upstream connection's socket: wrapped by under, when
// it is set.
func (e *env) socket(c net.Conn) net.Conn {
	if e.under == nil {
		return c
	}
	return e.under(c)
}

// newEnv is a Handler whose steps pass every request, and whose
// upstream dials o.
func newEnv(t *testing.T, o *origin) *env {
	t.Helper()
	e := &env{t: t, removal: &passStep{}, policy: &policyStep{}, logs: &lockedBuffer{}}
	e.steps = &httpreq.Steps{RemoveCredentials: e.removal, Policy: e.policy, Response: dropCookies{}}
	log := slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.h = New(Config{Log: log, Steps: func(*stream.Inspected) *httpreq.Steps { return e.steps }})
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		if o == nil {
			return nil, io.ErrUnexpectedEOF
		}
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", o.srv.Listener.Addr().String())
		if err != nil {
			return nil, err
		}
		if !ctl.CloseOnEnd(c) {
			return nil, handoff.ErrEnded
		}
		return &sockConn{Conn: e.socket(c), raw: c}, nil
	}
	return e
}

// sockConn is an upstream connection with the Unread of
// inspect.Terminator.Upstream's: the bytes in raw's kernel receive
// queue.
type sockConn struct {
	net.Conn
	raw net.Conn
}

func (c *sockConn) Unread() (int, error) {
	sc, ok := c.raw.(syscall.Conn)
	if !ok {
		return 0, fmt.Errorf("the socket is a %T", c.raw)
	}
	return sockunread.Unread(sc)
}

// upstreamTLS makes the stream's upstream connection a TLS connection
// to o, an origin on TLS, as inspect.Terminator.Upstream opens it.
func (e *env) upstreamTLS(o *origin) {
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		var d net.Dialer
		raw, err := d.DialContext(ctx, "tcp", o.srv.Listener.Addr().String())
		if err != nil {
			return nil, err
		}
		if !ctl.CloseOnEnd(raw) {
			return nil, handoff.ErrEnded
		}
		roots := x509.NewCertPool()
		roots.AddCert(o.srv.Certificate())
		c := tls.Client(e.socket(raw), &tls.Config{ServerName: testName, RootCAs: roots, MinVersion: tls.VersionTLS12})
		if err := c.HandshakeContext(ctx); err != nil {
			return nil, err
		}
		return &sockConn{Conn: c, raw: raw}, nil
	}
}

// guest is the client side of a stream under the Handler.
type guest struct {
	t     *testing.T
	conn  *net.TCPConn
	r     *bufio.Reader
	ctl   *fakeCtl
	ended chan struct{}
}

// start hands a loopback stream on port 443, its TLS already
// terminated, to the Handler in mode.
func (e *env) start(mode stream.Mode) *guest {
	e.t.Helper()
	ln, err := new(net.ListenConfig).Listen(e.t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		e.t.Fatal(err)
	}
	defer ln.Close()
	var d net.Dialer
	client, err := d.DialContext(e.t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		e.t.Fatal(err)
	}
	server, err := ln.Accept()
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	tcp, ok := client.(*net.TCPConn)
	if !ok {
		e.t.Fatalf("the client is a %T", client)
	}
	ctl := newFakeCtl(server)
	n, nameErr := dnsname.FromHost(testName)
	if nameErr != nil {
		e.t.Fatal(nameErr)
	}
	s := &inspect.Stream{
		Inspected: &stream.Inspected{
			VM: "work", Generation: 1, ID: 7, Name: n, Port: 443,
			Protocol: policy.StreamTLS, Mode: mode, Conn: server, Control: ctl, Began: time.Now(),
		},
		Conn: server, TLS: true,
	}
	s.Upstream = func(ctx context.Context) (net.Conn, error) {
		e.dials.Add(1)
		return e.upstream(ctx, ctl)
	}
	g := &guest{t: e.t, conn: tcp, r: bufio.NewReader(tcp), ctl: ctl, ended: make(chan struct{})}
	go func() {
		defer close(g.ended)
		e.h.Serve(s)
	}()
	return g
}

// send writes raw bytes to the stream.
func (g *guest) send(s string) {
	g.t.Helper()
	if _, err := io.WriteString(g.conn, s); err != nil {
		g.t.Fatal(err)
	}
}

// reply is a response the guest read whole.
type reply struct {
	StatusCode int
	Header     http.Header
	Close      bool
	Body       string
	// Trailer holds the trailer fields the guest got after the body.
	Trailer http.Header
}

// response reads one response and its body.
func (g *guest) response() *reply {
	g.t.Helper()
	_ = g.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	resp, err := http.ReadResponse(g.r, nil)
	if err != nil {
		g.t.Fatalf("reading the response: %v", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		g.t.Fatalf("reading the body: %v", err)
	}
	return &reply{StatusCode: resp.StatusCode, Header: resp.Header, Close: resp.Close, Body: string(b), Trailer: resp.Trailer}
}

// wantEnd waits for Serve to return, and fails the test unless the
// stream ended with how.
func (g *guest) wantEnd(how string) {
	g.t.Helper()
	select {
	case <-g.ended:
	case <-time.After(10 * time.Second):
		g.t.Fatal("Serve didn't return")
	}
	select {
	case got := <-g.ctl.ended:
		if got != how {
			g.t.Errorf("the stream ended with %s, want %s", got, how)
		}
	default:
		g.t.Fatal("the stream didn't end")
	}
}

// wantRefusal reads the answer to a refused request, and fails the test
// unless it has status, names rule and the host, closes, and the
// refusal is logged with rule in mode.
func (e *env) wantRefusal(g *guest, mode stream.Mode, status int, rule string) {
	e.t.Helper()
	resp := g.response()
	text := resp.Body
	if resp.StatusCode != status {
		e.t.Errorf("status %d, want %d (%q)", resp.StatusCode, status, text)
	}
	if !strings.Contains(text, rule) || !strings.Contains(text, testName) {
		e.t.Errorf("the answer %q doesn't name %s and the host", text, rule)
	}
	if !resp.Close || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		e.t.Errorf("the answer's fields are %v, want text/plain and a close", resp.Header)
	}
	g.wantEnd("close")
	e.wantLog("rule="+rule+" decision="+decisionRefuse, "mode="+mode.String())
}

// wantLog fails the test unless the log holds each of want.
func (e *env) wantLog(want ...string) {
	e.t.Helper()
	logs := e.logs.String()
	for _, w := range want {
		if !strings.Contains(logs, w) {
			e.t.Errorf("the log lacks %q:\n%s", w, logs)
		}
	}
}

// waitLog waits until the log holds want, and fails the test when it
// doesn't within 10 seconds.
func (e *env) waitLog(want string) {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(e.logs.String(), want) {
		if time.Now().After(deadline) {
			e.t.Fatalf("the log lacks %q:\n%s", want, e.logs.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// wantNoUpstream fails the test when the Handler opened an upstream
// connection, or o got a connection.
func (e *env) wantNoUpstream(o *origin) {
	e.t.Helper()
	if n := e.dials.Load(); n != 0 {
		e.t.Errorf("%d upstream opens, want none", n)
	}
	if o != nil {
		if n := o.conns.Load(); n != 0 {
			e.t.Errorf("the origin got %d connections, want none", n)
		}
	}
}

// get is a GET of path with the stream's Host.
func get(path string) string {
	return "GET " + path + " HTTP/1.1\r\nHost: " + testName + "\r\n\r\n"
}

// post is a POST to / with no body and the header field lines fields,
// each ended by CRLF.
func post(fields string) string {
	return "POST / HTTP/1.1\r\nHost: " + testName + "\r\n" + fields + "Content-Length: 0\r\n\r\n"
}
