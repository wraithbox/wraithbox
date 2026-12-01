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
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sockunread"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/stream"
)

// TestC02HTTP1ProbeStall: the goroutine of a probe stalls after it took
// its deadline and until the deadline passed, so Go's read returns
// before it reaches the socket, with stale bytes in it. The count of the
// socket's unread bytes catches it: the probe is made again, and when
// each try stalls, the request fails closed with a 502 and
// upstream-request-failed, and goes nowhere. A socket with no bytes
// passes after the stalled tries (S07-15-non-http-streams, "Upstream
// failures"; I950, the security review of PR #949).
func TestC02HTTP1ProbeStall(t *testing.T) {
	const stale = "HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nstale"
	for _, useTLS := range []bool{false, true} {
		for _, tc := range []struct {
			name, stale, detail string
			stalls              int
		}{
			{name: "stall", stale: stale, stalls: probeTries, detail: "unread bytes in the kept connection's socket"},
			{name: "again", stale: stale, stalls: 1, detail: "the server sent bytes after its last response"},
			{name: "quiet", stalls: probeTries},
		} {
			t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS]+"/"+tc.name, func(t *testing.T) {
				e, g, originGot := stalledProbe(t, useTLS, tc.stale, tc.stalls)
				if tc.stale == "" {
					if got := g.response().Body; got != "b!" {
						t.Fatalf("the second response is %q, want b!", got)
					}
					wantOriginGot(t, originGot, "/b")
					return
				}
				e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
				e.wantLog("detail=\""+tc.detail+"\"", "unread bytes after the idle probe")
				wantOriginGot(t, originGot, "")
			})
		}
	}
}

// stalledProbe starts a stream whose origin answers /a, then sends stale
// once the guest has the answer. The socket is a holdConn, so stale stays
// in its kernel receive queue until a probe reads it. The guest sends /b
// once stale is there, and the first stalls probes stall. It returns the
// path of the second request the origin got, or "" when it got none.
func stalledProbe(t *testing.T, useTLS bool, stale string, stalls int) (*env, *guest, <-chan string) {
	t.Helper()
	const answer = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"
	sendStale := make(chan struct{})
	originGot := make(chan string, 1)
	o := startOrigin(t, hijacked(func(c net.Conn, rw *bufio.ReadWriter) {
		_, _ = io.WriteString(c, answer)
		select {
		case <-sendStale:
		case <-time.After(10 * time.Second):
		}
		_, _ = io.WriteString(c, stale)
		req, err := http.ReadRequest(rw.Reader)
		if err != nil {
			originGot <- ""
			return
		}
		originGot <- req.URL.Path
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nb!")
	}), useTLS)
	e := newEnv(t, o)
	if useTLS {
		e.upstreamTLS(o)
	}
	sockets := make(chan *holdConn, 1)
	e.under = func(c net.Conn) net.Conn {
		h := &holdConn{Conn: c}
		sockets <- h
		return h
	}
	dial := e.upstream
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		c, err := dial(ctx, ctl)
		if err != nil {
			return nil, err
		}
		h := <-sockets
		sockets <- h
		return &armConn{Conn: c, arm: h.arm, after: int64(len(answer))}, nil
	}
	e.h.now = stallClock(stalls)
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	if got := g.response().Body; got != "ok" {
		t.Fatalf("the first response is %q, want ok", got)
	}
	close(sendStale)
	if stale != "" {
		waitStale(t, <-sockets)
	}
	g.send(get("/b"))
	return e, g, originGot
}

// waitStale waits up to 10 seconds for bytes in the kernel receive queue
// of h's socket.
func waitStale(t *testing.T, h *holdConn) {
	t.Helper()
	sc, ok := h.Conn.(syscall.Conn)
	if !ok {
		t.Fatalf("the socket is a %T", h.Conn)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if n, err := sockunread.Unread(sc); err != nil || n > 0 {
			return
		}
	}
	t.Fatal("the stale bytes didn't reach the socket")
}

// stallClock is a clock for the idle probe whose first stalls readings
// are followed by a stall of three times IdleProbe, as when the goroutine
// waits to run after it took the probe's deadline. The probe's read then
// begins after its deadline and returns before it reaches the socket.
func stallClock(stalls int) func() time.Time {
	var calls int
	return func() time.Time {
		now := time.Now()
		calls++
		if calls <= stalls {
			time.Sleep(3 * IdleProbe)
		}
		return now
	}
}

// holdConn is the upstream socket of stalledProbe. Once armed, a read
// with no read deadline waits until one is set, so the idle watch never
// reads, and a read under a deadline that has passed returns
// os.ErrDeadlineExceeded without reading, as Go's does.
type holdConn struct {
	net.Conn

	mu       sync.Mutex
	set      *sync.Cond // broadcast when the read deadline changes
	armed    bool
	deadline time.Time
}

func (c *holdConn) arm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.armed = true
}

// cond returns set, made on first use. c.mu is held.
func (c *holdConn) cond() *sync.Cond {
	if c.set == nil {
		c.set = sync.NewCond(&c.mu)
	}
	return c.set
}

func (c *holdConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	c.cond().Broadcast()
	return c.Conn.SetReadDeadline(t)
}

func (c *holdConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	for c.armed && c.deadline.IsZero() {
		c.cond().Wait()
	}
	late := c.armed && !time.Now().Before(c.deadline)
	c.mu.Unlock()
	if late {
		return 0, os.ErrDeadlineExceeded
	}
	return c.Conn.Read(b)
}

// TestC02HTTP1ProbeRecordWithoutData: a probe whose read found nothing
// while the socket held bytes is made again, and a request goes when the
// next read takes them and returns no data, as for a late TLS session
// ticket. Go's TLS server sends no record without data after the
// handshake, so the count is scripted: the first says a record is there,
// the next that the read took it (I950).
func TestC02HTTP1ProbeRecordWithoutData(t *testing.T) {
	o := newOrigin(t, nil)
	e := newEnv(t, o)
	dial := e.upstream
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		c, err := dial(ctx, ctl)
		if err != nil {
			return nil, err
		}
		return &scriptedUnread{Conn: c, counts: []int{38}}, nil
	}
	g := e.start(stream.ModeInspect)
	g.send(get("/a"))
	_ = g.response()
	g.send(get("/b"))
	if got := g.response(); got.StatusCode != http.StatusOK {
		t.Fatalf("the second request got %d, want 200", got.StatusCode)
	}
	e.wantLog("unread bytes after the idle probe", "unread=38")
}

// TestC02HTTP1ProbeUnreadFails: when the count of the socket's unread
// bytes fails, or the upstream connection has none, a later request
// fails closed with a 502 and upstream-request-failed, and goes nowhere
// (I950).
func TestC02HTTP1ProbeUnreadFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(net.Conn) net.Conn
	}{
		{"error", func(c net.Conn) net.Conn {
			return &scriptedUnread{Conn: c, err: errors.New("test count failed")}
		}},
		{"missing", func(c net.Conn) net.Conn { return struct{ net.Conn }{c} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newOrigin(t, nil)
			e := newEnv(t, o)
			dial := e.upstream
			e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
				c, err := dial(ctx, ctl)
				if err != nil {
					return nil, err
				}
				return tc.wrap(c), nil
			}
			g := e.start(stream.ModeInspect)
			g.send(get("/a"))
			_ = g.response()
			g.send(get("/b"))
			e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
			e.wantLog("detail=\"the kept connection's socket could not be checked: ")
			if reqs := o.requests(); len(reqs) != 1 {
				t.Errorf("the origin got %d requests, want /a only", len(reqs))
			}
		})
	}
}

// scriptedUnread is an upstream connection whose Unread returns err when
// it is set, or else counts in turn and then 0.
type scriptedUnread struct {
	net.Conn
	counts []int
	err    error
}

func (c *scriptedUnread) Unread() (int, error) {
	if c.err != nil {
		return 0, fmt.Errorf("scripted: %w", c.err)
	}
	if len(c.counts) == 0 {
		return 0, nil
	}
	n := c.counts[0]
	c.counts = c.counts[1:]
	return n, nil
}
