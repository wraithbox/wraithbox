package http1

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/httpreq"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/inspect"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// memConn is a net.Conn whose reads come from r and whose writes go to
// w, or are dropped when w is nil. Its deadlines do nothing.
type memConn struct {
	r  io.Reader
	mu sync.Mutex
	w  *bytes.Buffer
}

func (m *memConn) Read(b []byte) (int, error) { return m.r.Read(b) }

func (m *memConn) Write(b []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.w != nil {
		m.w.Write(b)
	}
	return len(b), nil
}

// written is a copy of what went to w.
func (m *memConn) written() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return bytes.Clone(m.w.Bytes())
}

func (m *memConn) Close() error                     { return nil }
func (m *memConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (m *memConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (m *memConn) SetDeadline(time.Time) error      { return nil }
func (m *memConn) SetReadDeadline(time.Time) error  { return nil }
func (m *memConn) SetWriteDeadline(time.Time) error { return nil }

// partSep splits a fuzz input's upstream bytes into the server's
// answers, one released after each request head goes upstream.
const partSep = "\x00"

// scriptConn is an upstream connection that releases its n-th part once
// n request heads were written to it, ends with io.EOF once every part
// was read, and honors read deadlines as a Go socket does: a read under
// a deadline that has passed returns the timeout without reading. Its
// Unread counts the released bytes not read yet, as a socket's receive
// queue would. So a kept connection's later requests go upstream, and
// the idle watch and its probe see what the server sent in between
// (I498, the security review of PR #879, round 1, finding F4; I950, the
// security review of PR #959, round 1, finding F2).
type scriptConn struct {
	memConn
	parts [][]byte

	smu      sync.Mutex
	avail    []byte
	released int
	deadline time.Time
	closed   bool
	// wake closes, and is replaced, at each change a read waits for.
	wake chan struct{}
}

func newScriptConn(upstreamBytes []byte) *scriptConn {
	return &scriptConn{
		w:     &bytes.Buffer{},
		parts: bytes.Split(upstreamBytes, []byte(partSep)),
		wake:  make(chan struct{}),
	}
}

// changed wakes the waiting reads. smu is held.
func (s *scriptConn) changed() {
	close(s.wake)
	s.wake = make(chan struct{})
}

func (s *scriptConn) Read(b []byte) (int, error) {
	for {
		s.smu.Lock()
		switch {
		case s.closed:
			s.smu.Unlock()
			return 0, net.ErrClosed
		case !s.deadline.IsZero() && !time.Now().Before(s.deadline):
			s.smu.Unlock()
			return 0, os.ErrDeadlineExceeded
		case len(s.avail) > 0:
			n := copy(b, s.avail)
			s.avail = s.avail[n:]
			s.smu.Unlock()
			return n, nil
		case s.released == len(s.parts):
			s.smu.Unlock()
			return 0, io.EOF
		}
		wake, deadline := s.wake, s.deadline
		s.smu.Unlock()
		s.wait(wake, deadline)
	}
}

// wait waits for wake to close, or for deadline when it is set.
func (s *scriptConn) wait(wake <-chan struct{}, deadline time.Time) {
	if deadline.IsZero() {
		<-wake
		return
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-wake:
	case <-timer.C:
	}
}

func (s *scriptConn) Write(b []byte) (int, error) {
	n, err := s.memConn.Write(b)
	heads := bytes.Count(s.written(), []byte(" HTTP/1.1\r\nHost: "))
	s.smu.Lock()
	for s.released < len(s.parts) && s.released < heads {
		s.avail = append(s.avail, s.parts[s.released]...)
		s.released++
	}
	s.changed()
	s.smu.Unlock()
	return n, err
}

// Unread is the count of the bytes released and not read yet.
func (s *scriptConn) Unread() (int, error) {
	s.smu.Lock()
	defer s.smu.Unlock()
	return len(s.avail), nil
}

func (s *scriptConn) SetReadDeadline(t time.Time) error {
	s.smu.Lock()
	s.deadline = t
	s.changed()
	s.smu.Unlock()
	return nil
}

func (s *scriptConn) SetDeadline(t time.Time) error { return s.SetReadDeadline(t) }

func (s *scriptConn) Close() error {
	s.smu.Lock()
	s.closed = true
	s.changed()
	s.smu.Unlock()
	return nil
}

// FuzzHTTP1Conn feeds the Handler arbitrary guest bytes, and the
// upstream's answers arbitrary bytes too: requests, bodies, responses
// and upgrades in any order, with a policy step that passes or refuses
// every request. It checks that Serve returns and ends the stream,
// whatever the bytes, and it checks what went upstream: no connection
// when no request passed the steps, no more requests than passed, each
// with the binding's `Host`, and after them no byte but a WebSocket's
// (SEC05-default-deny, fail closed; I498, the security review of PR
// #812, finding F7).
func FuzzHTTP1Conn(f *testing.F) {
	f.Add([]byte(get("/a")+get("/b")), []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nokHTTP/1.1 200 OK\r\n\r\n"), false)
	f.Add([]byte(get("/a")+get("/b")), []byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"), true)
	f.Add([]byte(get("/a")+get("/b")), []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"+partSep+"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi"), false)
	f.Add([]byte("POST / HTTP/1.1\r\nHost: example.com\r\nContent-Length: 3\r\n\r\nabc"+get("/b")),
		[]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"+partSep+"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"), false)
	f.Add([]byte("POST / HTTP/1.1\r\nHost: example.com\r\nTransfer-Encoding: chunked\r\nExpect: 100-continue\r\n\r\n3\r\nabc\r\n0\r\n\r\n"),
		[]byte("HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 204 No Content\r\n\r\n"), false)
	f.Add([]byte(wsRequest+"\x81\x02hi"), []byte("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n\x81\x02hi"), false)
	f.Add([]byte("HEAD / HTTP/1.0\r\nHost: example.com\r\n\r\n"), []byte("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2\r\nok\r\n0\r\n\r\n"), false)
	f.Add([]byte("GET https://u:p@example.com/%2e%2e HTTP/1.1\r\nHost: example.com\r\n\r\n"), []byte(""), false)
	n, ref := dnsname.FromHost(testName)
	if ref != nil {
		f.Fatal(ref)
	}
	f.Fuzz(func(t *testing.T, guestBytes, upstreamBytes []byte, refuse bool) {
		dials, sent, passed := serveScript(t, n, guestBytes, upstreamBytes, refuse)
		checkUpstream(t, dials, sent, passed)
	})
}

// TestFuzzHTTP1ConnSeed checks that FuzzHTTP1Conn's later requests reach
// the server: the seed of two requests with an answer for each sends
// both upstream, so the checks of a kept connection's later requests
// have something to check (I950, the security review of PR #959, round
// 1, finding F2).
func TestFuzzHTTP1ConnSeed(t *testing.T) {
	n, ref := dnsname.FromHost(testName)
	if ref != nil {
		t.Fatal(ref)
	}
	dials, sent, passed := serveScript(t, n, []byte(get("/a")+get("/b")),
		[]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"+partSep+"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nhi"), false)
	checkUpstream(t, dials, sent, passed)
	if got := bytes.Count(sent, []byte(" HTTP/1.1\r\nHost: ")); got != 2 || passed != 2 {
		t.Fatalf("%d requests went upstream and %d passed the steps, want 2 and 2: %q", got, passed, sent)
	}
}

// serveScript serves guestBytes on one stream whose upstream answers
// with upstreamBytes, with a policy step that passes or refuses every
// request. It returns the upstream connections opened, the bytes that
// went upstream and the requests that passed the steps.
func serveScript(t *testing.T, n dnsname.Name, guestBytes, upstreamBytes []byte, refuse bool) (dials int, sent []byte, passed int) {
	t.Helper()
	pol := &policyStep{}
	if refuse {
		pol.refuse.Store(&httpreq.Refusal{Status: http.StatusForbidden, Rule: "http-policy"})
	}
	steps := &httpreq.Steps{RemoveCredentials: &passStep{}, Policy: pol, Response: dropCookies{}}
	h := New(Config{
		Log:   slog.New(slog.DiscardHandler),
		Steps: func(*stream.Inspected) *httpreq.Steps { return steps },
	})
	// A response the parts cut short waits for a part that only the
	// next request releases, so it times out soon.
	h.responseHead, h.responsePause = 100*time.Millisecond, 100*time.Millisecond
	conn := &memConn{r: bytes.NewReader(guestBytes)}
	up := newScriptConn(upstreamBytes)
	var opened atomic.Int32
	ctl := newFakeCtl(conn)
	s := &inspect.Stream{
		Inspected: &stream.Inspected{
			VM: "work", Generation: 1, ID: 1, Name: n, Port: 443,
			Protocol: policy.StreamTLS, Mode: stream.ModeInspect, Conn: conn, Control: ctl, Began: time.Now(),
		},
		Conn: conn, TLS: true,
		Upstream: func(context.Context) (net.Conn, error) {
			opened.Add(1)
			if !ctl.CloseOnEnd(up) {
				return nil, handoff.ErrEnded
			}
			return up, nil
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.Serve(s)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Serve didn't return")
	}
	select {
	case <-ctl.done:
	default:
		t.Fatal("Serve returned with the stream open")
	}
	if !refuse {
		passed = int(pol.calls.Load())
	}
	return int(opened.Load()), up.written(), passed
}

// checkUpstream checks what went upstream over dials connections when
// passed requests passed the steps.
func checkUpstream(t *testing.T, dials int, sent []byte, passed int) {
	t.Helper()
	if passed == 0 && dials > 0 {
		t.Fatal("the upstream connection opened, and no request passed the steps")
	}
	if dials > 1 {
		t.Fatalf("%d upstream connections on one stream", dials)
	}
	r := bufio.NewReader(bytes.NewReader(sent))
	for i := range passed {
		last, err := checkRequest(r, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if last {
			return
		}
	}
	if err := checkEmpty(r, "after the requests that passed"); err != nil {
		t.Fatal(err)
	}
}

// checkRequest reads the n-th request that went upstream and checks its
// `Host`. It reports last when nothing may follow the request: the
// upstream bytes ended, the request was a WebSocket upgrade, whose bytes
// follow its head, or its body was cut short.
func checkRequest(r *bufio.Reader, n int) (last bool, err error) {
	req, err := http.ReadRequest(r)
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	if err != nil {
		return true, fmt.Errorf("upstream request %d: %w", n, err)
	}
	if req.Host != testName {
		return true, fmt.Errorf("upstream request %d: Host %q, want %q", n, req.Host, testName)
	}
	if req.Header.Get("Upgrade") != "" {
		return true, nil
	}
	if _, err := io.Copy(io.Discard, req.Body); err != nil {
		return true, checkEmpty(r, "after a body cut short")
	}
	return false, nil
}

// checkEmpty fails when r holds more bytes.
func checkEmpty(r *bufio.Reader, where string) error {
	if rest, _ := io.ReadAll(r); len(rest) != 0 {
		return fmt.Errorf("%d bytes upstream %s: %q", len(rest), where, rest)
	}
	return nil
}
