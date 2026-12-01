package inspect

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/upstream"
)

// upstreamServer is a TLS server on loopback, with a certificate for
// name from its own CA, that answers each connection with "ok" after
// the handshake.
type upstreamServer struct {
	ca    *testCA
	addr  string
	state chan tls.ConnectionState
}

func newUpstream(t *testing.T, name string, conf *tls.Config) *upstreamServer {
	t.Helper()
	return newUpstreamThen(t, name, conf, func(tc *tls.Conn) { _, _ = io.WriteString(tc, "ok") })
}

// newUpstreamThen is newUpstream with then in place of the answer, run
// after each handshake and before the close.
func newUpstreamThen(t *testing.T, name string, conf *tls.Config, then func(*tls.Conn)) *upstreamServer {
	t.Helper()
	u := &upstreamServer{ca: newTestCA(t), state: make(chan tls.ConnectionState, 1)}
	conf.Certificates = []tls.Certificate{*u.ca.leaf(t, name)}
	conf.NextProtos = []string{"h2", "http/1.1"}
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	u.addr = ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			tc := tls.Server(c, conf)
			if tc.HandshakeContext(t.Context()) == nil {
				u.state <- tc.ConnectionState()
				then(tc)
			}
			_ = tc.Close()
		}
	}()
	return u
}

// tlsStream is a TLS stream as the HTTP handler gets it, in mode. Its
// Control is a fakeCtl over one end of a pipe.
func (e *env) tlsStream(mode stream.Mode) *Stream {
	a, b := net.Pipe()
	e.t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	ctl := &fakeCtl{conn: a, p: testPolicy(e.t), ended: make(chan string, 1), done: make(chan struct{})}
	return &Stream{Inspected: &stream.Inspected{
		VM: "work", Generation: 1, ID: 7, Name: name(e.t), Port: 443, Mode: mode, Control: ctl,
	}, TLS: true}
}

// open calls Upstream and reads the first bytes, as the HTTP handler
// does after its request, and returns the bytes or the error.
func (e *env) open(s *Stream) (string, error) {
	e.t.Helper()
	conn, err := e.term.Upstream(e.t.Context(), s)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	b, err := io.ReadAll(conn)
	if len(b) > 0 {
		return string(b), nil
	}
	return "", err
}

// wantRefusal fails the test unless err is a Refusal with rule, logged
// with the stream in mode.
func (e *env) wantRefusal(err error, mode stream.Mode, rule string) {
	e.t.Helper()
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Rule != rule {
		e.t.Fatalf("Upstream = %v, want a refusal with %s", err, rule)
	}
	want := "rule=" + rule + " decision=" + decisionUpstream + " mode=" + mode.String()
	if !strings.Contains(e.logs.String(), want) {
		e.t.Errorf("the log lacks %q:\n%s", want, e.logs)
	}
}

// TestC02UpstreamTLS: Upstream verifies the server for the stream's
// name, offers http/1.1 only and presents no certificate to a server
// that only asks for one.
func TestC02UpstreamTLS(t *testing.T) {
	e := newEnv(t)
	u := newUpstream(t, testName, &tls.Config{ClientAuth: tls.RequestClientCert})
	e.term.roots = u.ca.pool
	e.dialer.addr = u.addr
	got, err := e.open(e.tlsStream(stream.ModeInspect))
	if err != nil || got != "ok" {
		t.Fatalf("Upstream read %q, %v, want ok; logs:\n%s", got, err, e.logs)
	}
	st := <-u.state
	if st.NegotiatedProtocol != stream.NextProtoHTTP1 || len(st.PeerCertificates) != 0 {
		t.Errorf("upstream saw ALPN %q and %d client certificates, want http/1.1 and none", st.NegotiatedProtocol, len(st.PeerCertificates))
	}
}

// TestC02UpstreamPlain: a plain HTTP stream gets the dialed connection.
func TestC02UpstreamPlain(t *testing.T) {
	e := newEnv(t)
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			_, _ = io.WriteString(c, "plain")
			_ = c.Close()
		}
	}()
	e.dialer.addr = ln.Addr().String()
	s := e.tlsStream(stream.ModeInspect)
	s.TLS = false
	if got, err := e.open(s); got != "plain" {
		t.Errorf("Upstream read %q, %v, want the plain bytes", got, err)
	}
}

// TestC02UpstreamClosesOnEnd: the stream's end closes the upstream
// connection Upstream opened, and Upstream on a stream that ended
// closes what it dialed and returns handoff.ErrEnded
// (S07-20-handoff-sockets, "Stream bounds").
func TestC02UpstreamClosesOnEnd(t *testing.T) {
	e := newEnv(t)
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 2)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
			accepted <- c
		}
	}()
	e.dialer.addr = ln.Addr().String()
	serverClosed := func(what string) {
		t.Helper()
		c := <-accepted
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if n, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Errorf("%s: the server read %d, %v, want EOF", what, n, err)
		}
	}

	s := e.tlsStream(stream.ModeInspect)
	s.TLS = false
	if _, err := e.term.Upstream(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	s.Inspected.Control.Reset()
	serverClosed("after the end")

	if _, err := e.term.Upstream(t.Context(), s); !errors.Is(err, handoff.ErrEnded) {
		t.Errorf("Upstream on an ended stream = %v, want handoff.ErrEnded", err)
	}
	serverClosed("dialed after the end")
}

// TestC02UpstreamEndBeforeHandshake: a stream reset, or a context
// cancelled, between the dial and the upstream handshake sends no byte
// upstream: no ClientHello leaves the host (the security review of
// I738, finding F6).
func TestC02UpstreamEndBeforeHandshake(t *testing.T) {
	for _, how := range []string{"reset", "cancel"} {
		t.Run(how, func(t *testing.T) {
			e := newEnv(t)
			var got <-chan int
			e.dialer.addr, got = countingServer(t)
			s := e.tlsStream(stream.ModeInspect)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			e.dialer.then = func() {
				if how == "reset" {
					s.Inspected.Control.Reset()
				} else {
					cancel()
				}
			}
			if _, err := e.term.Upstream(ctx, s); !errors.Is(err, handoff.ErrEnded) {
				t.Errorf("Upstream = %v, want handoff.ErrEnded", err)
			}
			if n := <-got; n != 0 {
				t.Errorf("the server got %d bytes, want none", n)
			}
		})
	}
}

// TestC02UpstreamEndDuringHandshake: a stream that ends while the
// upstream handshake waits on the server gives handoff.ErrEnded, and no
// refusal is logged (I498, the code review of PR #812, finding F5).
func TestC02UpstreamEndDuringHandshake(t *testing.T) {
	e := newEnv(t)
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := e.tlsStream(stream.ModeInspect)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		// The ClientHello came: the handshake now waits on this server,
		// which never answers, until the stream ends.
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err == nil {
			s.Inspected.Control.Reset()
		}
		_, _ = io.Copy(io.Discard, c)
	}()
	e.dialer.addr = ln.Addr().String()
	if _, err := e.term.Upstream(t.Context(), s); !errors.Is(err, handoff.ErrEnded) {
		t.Errorf("Upstream = %v, want handoff.ErrEnded", err)
	}
	if strings.Contains(e.logs.String(), RuleUpstreamFailed) {
		t.Errorf("the end was logged as a refusal:\n%s", e.logs)
	}
}

// countingServer listens on loopback, and sends on the channel how many
// bytes its first connection got before it closed.
func countingServer(t *testing.T) (string, <-chan int) {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan int, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		b, _ := io.ReadAll(c)
		got <- len(b)
	}()
	return ln.Addr().String(), got
}

// TestC02UpstreamFirstSendEnded: the first write of a plain upstream
// connection fails with handoff.ErrEnded once the stream has ended.
func TestC02UpstreamFirstSendEnded(t *testing.T) {
	e := newEnv(t)
	u := newUpstream(t, testName, &tls.Config{MinVersion: tls.VersionTLS12})
	e.dialer.addr = u.addr
	s := e.tlsStream(stream.ModeInspect)
	s.TLS = false
	c, err := e.term.Upstream(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	ctl, ok := s.Inspected.Control.(*fakeCtl)
	if !ok {
		t.Fatal("not a fakeCtl")
	}
	ctl.endMu.Lock()
	ctl.isEnded = true
	ctl.endMu.Unlock()
	if _, err := c.Write([]byte("GET / HTTP/1.1\r\n")); !errors.Is(err, handoff.ErrEnded) {
		t.Errorf("Write = %v, want handoff.ErrEnded", err)
	}
}

// unreader is the method of Upstream's connections that the HTTP
// handler's check of a kept connection calls.
type unreader interface{ Unread() (int, error) }

// TestC02UpstreamUnread: both of Upstream's connections count the bytes
// in the dialed socket, which a read takes (S07-15-non-http-streams,
// "Upstream failures"; I950). A connection that isn't a socket is an
// error, so the HTTP handler fails closed.
func TestC02UpstreamUnread(t *testing.T) {
	for _, useTLS := range []bool{false, true} {
		e := newEnv(t)
		if useTLS {
			u := newUpstreamThen(t, testName, &tls.Config{}, func(tc *tls.Conn) {
				_, _ = io.WriteString(tc, "ok")
				_, _ = io.Copy(io.Discard, tc)
			})
			e.term.roots = u.ca.pool
			e.dialer.addr = u.addr
		} else {
			e.dialer.addr = plainServer(t, "ok")
		}
		s := e.tlsStream(stream.ModeInspect)
		s.TLS = useTLS
		c, err := e.term.Upstream(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		ur, ok := c.(unreader)
		if !ok {
			t.Fatalf("Upstream's connection is a %T, without Unread", c)
		}
		n := waitUnread(t, ur)
		if _, err := io.ReadFull(c, make([]byte, 2)); err != nil {
			t.Fatal(err)
		}
		if after, err := ur.Unread(); err != nil || after != 0 {
			t.Errorf("Unread = %d, %v after the read of %d bytes, want 0", after, err, n)
		}
		_ = c.Close()
	}
	a, b := net.Pipe()
	defer b.Close()
	if n, err := unread(a); err == nil {
		t.Errorf("unread on a pipe = %d, want an error", n)
	}
}

// plainServer is a plain server on loopback that sends answer on each
// connection and keeps it open until the client closes it. It returns
// its address.
func plainServer(t *testing.T, answer string) string {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, answer)
			_, _ = io.Copy(io.Discard, c)
			_ = c.Close()
		}
	}()
	return ln.Addr().String()
}

// waitUnread waits up to 10 seconds for bytes in c's socket and returns
// their count.
func waitUnread(t *testing.T, c unreader) int {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		n, err := c.Unread()
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return n
		}
	}
	t.Fatal("no bytes in the upstream socket")
	return 0
}

// TestC02UpstreamDialRefused: the dialer's refusal comes back with its
// rule.
func TestC02UpstreamDialRefused(t *testing.T) {
	e := newEnv(t)
	e.dialer.err = &upstream.Refusal{Rule: upstream.RuleAddressRefused, Host: testName, Reason: "test"}
	_, err := e.term.Upstream(t.Context(), e.tlsStream(stream.ModeInspect))
	var ref *upstream.Refusal
	if !errors.As(err, &ref) || ref.Rule != upstream.RuleAddressRefused {
		t.Errorf("Upstream = %v, want the dialer's refusal", err)
	}
}

// TestC02UpstreamClientCert: an upstream that requires a client
// certificate gives tls-client-cert-unsupported, with TLS 1.2 in the
// handshake and with TLS 1.3 on the first read (S07-16-tls-and-tunnels,
// "TLS with a client certificate").
func TestC02UpstreamClientCert(t *testing.T) {
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		for _, mode := range modes {
			e := newEnv(t)
			u := newUpstream(t, testName, &tls.Config{ClientAuth: tls.RequireAnyClientCert, MaxVersion: version})
			e.term.roots = u.ca.pool
			e.dialer.addr = u.addr
			_, err := e.open(e.tlsStream(mode))
			e.wantRefusal(err, mode, RuleClientCertUnsupported)
		}
	}
}

// TestC02UpstreamVerify: an upstream whose certificate the roots don't
// trust, or that names another host, gives upstream-tls-verify.
func TestC02UpstreamVerify(t *testing.T) {
	for _, c := range []struct {
		what  string
		name  string
		roots func(u *upstreamServer) *x509.CertPool
	}{
		{"an untrusted CA", testName, func(*upstreamServer) *x509.CertPool { return x509.NewCertPool() }},
		{"another name", "example.org", func(u *upstreamServer) *x509.CertPool { return u.ca.pool }},
	} {
		for _, mode := range modes {
			e := newEnv(t)
			u := newUpstream(t, c.name, &tls.Config{})
			e.term.roots = c.roots(u)
			e.dialer.addr = u.addr
			_, err := e.open(e.tlsStream(mode))
			e.wantRefusal(err, mode, RuleUpstreamVerify)
		}
	}
}

// TestC02UpstreamFailed: another handshake failure, here a server that
// isn't TLS, gives upstream-tls-failed.
func TestC02UpstreamFailed(t *testing.T) {
	for _, mode := range modes {
		e := newEnv(t)
		ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			if c, err := ln.Accept(); err == nil {
				_, _ = io.WriteString(c, "SSH-2.0-OpenSSH_9.9\r\n")
				_ = c.Close()
			}
		}()
		e.dialer.addr = ln.Addr().String()
		_, err = e.open(e.tlsStream(mode))
		e.wantRefusal(err, mode, RuleUpstreamFailed)
		_ = ln.Close()
	}
}

// TestC02UpstreamCertAskedThenFailed: after a certificate request, a
// first read that ends with no alert gives upstream-tls-failed, and one
// that times out returns its error as it is, with no refusal. Only a
// certificate alert is tls-client-cert-unsupported.
func TestC02UpstreamCertAskedThenFailed(t *testing.T) {
	for _, mode := range modes {
		e := newEnv(t)
		u := newUpstreamThen(t, testName, &tls.Config{ClientAuth: tls.RequestClientCert, MaxVersion: tls.VersionTLS13}, func(*tls.Conn) {})
		e.term.roots = u.ca.pool
		e.dialer.addr = u.addr
		_, err := e.open(e.tlsStream(mode))
		e.wantRefusal(err, mode, RuleUpstreamFailed)
	}

	e := newEnv(t)
	release := make(chan struct{})
	defer close(release)
	u := newUpstreamThen(t, testName, &tls.Config{ClientAuth: tls.RequestClientCert, MaxVersion: tls.VersionTLS13}, func(*tls.Conn) { <-release })
	e.term.roots = u.ca.pool
	e.dialer.addr = u.addr
	conn, err := e.term.Upstream(t.Context(), e.tlsStream(stream.ModeInspect))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	_, err = conn.Read(make([]byte, 1))
	var ref *Refusal
	if !errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &ref) {
		t.Errorf("a first read past its deadline = %v, want the timeout and no refusal", err)
	}
}

// TestUpstreamRule: a timeout or a canceled context is
// upstream-tls-failed even after a certificate request, and the
// first-read alerts that count as a refused certificate are the three
// certRefused names.
func TestUpstreamRule(t *testing.T) {
	for _, c := range []struct {
		what  string
		err   error
		asked bool
		want  string
	}{
		{"a deadline after a request", context.DeadlineExceeded, true, RuleUpstreamFailed},
		{"a canceled stream after a request", context.Canceled, true, RuleUpstreamFailed},
		{"a socket timeout after a request", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, true, RuleUpstreamFailed},
		{"another error after a request", io.EOF, true, RuleClientCertUnsupported},
		{"another error with no request", io.EOF, false, RuleUpstreamFailed},
		{"a verification failure", &tls.CertificateVerificationError{Err: errors.New("x")}, true, RuleUpstreamVerify},
	} {
		if got := upstreamRule(c.err, c.asked); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}
	for code := range 256 {
		err := &net.OpError{Op: "remote error", Err: tls.AlertError(code)}
		want := code == 40 || code == 42 || code == 116
		if got := certRefused(err); got != want {
			t.Errorf("alert %d: certRefused = %v, want %v", code, got, want)
		}
	}
	if certRefused(io.EOF) {
		t.Error("certRefused(io.EOF) = true")
	}
}
