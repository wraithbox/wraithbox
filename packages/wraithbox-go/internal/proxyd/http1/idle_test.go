package http1

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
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
	for _, useTLS := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS], func(t *testing.T) {
			for range 10 {
				e, g, upstreamGot := pipelinedAfterAnswer(t, useTLS, staleResponse)
				e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
				wantOriginGot(t, upstreamGot, "")
			}
		})
	}
}

// TestC02HTTP1ProbeLate: a probe whose deadline passed before its read
// began, as when wb-proxyd waits to run, read nothing, since Go doesn't
// read under a deadline that has passed. It is made again, so the stale
// response still gets the request a 502. When each probe began late, or
// with less than half of IdleProbe left, the request fails closed with a
// 502 and upstream-request-failed, and goes nowhere (I948).
func TestC02HTTP1ProbeLate(t *testing.T) {
	for _, tc := range []struct {
		name, stale, detail string
		late                int
		back                time.Duration
	}{
		{name: "again", stale: staleResponse, late: 1, back: 10 * time.Millisecond, detail: "the server sent bytes after its last response"},
		{name: "late", late: probeTries, back: 10 * time.Millisecond, detail: "the kept connection could not be read before the request"},
		{name: "half", late: probeTries, back: IdleProbe * 6 / 10, detail: "the kept connection could not be read before the request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, g, upstreamGot := pipelinedAfterAnswer(t, false, tc.stale, func(e *env) { e.h.now = lateClock(tc.late, tc.back) })
			e.wantRefusal(g, stream.ModeInspect, http.StatusBadGateway, RuleUpstreamRequestFailed)
			e.wantLog("detail=\""+tc.detail+"\"", "idle probe began late")
			wantOriginGot(t, upstreamGot, "")
		})
	}
}

// staleResponse is a whole response that an origin sends after the
// answer, which isn't the answer to any request.
var staleResponse = "HTTP/1.1 200 OK\r\nContent-Length: 65541\r\n\r\nstale" + strings.Repeat("y", 64<<10)

// pipelinedAfterAnswer starts a stream whose origin sends an answer of
// four whole 16 KiB TLS records and then stale, in one write, and a guest
// that sends two requests at once. It checks the first answer, and
// returns what the origin got after the first request. Each set
// changes the env before the stream starts.
//
// The probe takes what is in the socket when it reads, and bytes that
// arrive later are read as the answer (S07-15-non-http-streams,
// "Upstream failures"). The origin writes each TLS record on its own,
// and the records after the answer can wait for the proxy to read the
// answer, so on a loaded machine they reach the socket after the probe
// (I948). The socket is an aheadConn, so they are there before it.
func pipelinedAfterAnswer(t *testing.T, useTLS bool, stale string, set ...func(*env)) (*env, *guest, <-chan string) {
	t.Helper()
	const answerSize = 4 * 16 << 10
	head := "HTTP/1.1 200 OK\r\nContent-Length: %05d\r\n\r\n"
	body := strings.Repeat("x", answerSize-len(fmt.Sprintf(head, 0)))
	answer := fmt.Sprintf(head, len(body)) + body
	upstreamGot := make(chan string, 1)
	o := startOrigin(t, hijacked(func(c net.Conn, rw *bufio.ReadWriter) {
		// One write to the connection, not through rw's 4 KiB buffer, so
		// the TLS records split at each 16 KiB.
		_, _ = c.Write([]byte(answer + stale))
		b, _ := io.ReadAll(rw)
		upstreamGot <- string(b)
	}), useTLS)
	e := newEnv(t, o)
	if useTLS {
		e.upstreamTLS(o)
	}
	if stale != "" {
		e.readAhead(len(answer), useTLS)
	}
	for _, f := range set {
		f(e)
	}
	g := e.start(stream.ModeInspect)
	g.send(get("/a") + get("/b"))
	if got := g.response().Body; got != body {
		t.Fatalf("the first response has %d bytes, want %d", len(got), len(body))
	}
	return e, g, upstreamGot
}

// lateClock is a clock for the idle probe whose first late probes begin
// late: the probe reads the clock for its deadline and then as its read
// begins, and for a late probe the first reading is back ago. With back
// past IdleProbe the deadline has passed, so Go's read returns at once.
// With back over half of IdleProbe the read waits for the rest, and the
// probe began with less than half of IdleProbe left.
func lateClock(late int, back time.Duration) func() time.Time {
	var calls int
	return func() time.Time {
		calls++
		if calls%2 == 1 && calls/2 < late {
			return time.Now().Add(-back)
		}
		return time.Now()
	}
}

// readAhead makes the upstream socket an aheadConn, which reads ahead
// once the proxy read after bytes of the connection, above TLS on TLS:
// up to the end of a TLS record when records is set, or a byte.
func (e *env) readAhead(after int, records bool) {
	var ahead *aheadConn
	e.under = func(c net.Conn) net.Conn {
		ahead = &aheadConn{Conn: c, records: records}
		return ahead
	}
	dial := e.upstream
	e.upstream = func(ctx context.Context, ctl *fakeCtl) (net.Conn, error) {
		c, err := dial(ctx, ctl)
		if err != nil {
			return nil, err
		}
		return &armConn{Conn: c, ahead: ahead, after: int64(after)}, nil
	}
}

// armConn is the upstream connection, above TLS on TLS. Once the proxy
// read after bytes through it, the next read first fills ahead.
type armConn struct {
	net.Conn
	ahead *aheadConn
	after int64
	read  atomic.Int64
	once  sync.Once
}

func (c *armConn) Read(b []byte) (int, error) {
	if c.read.Load() >= c.after {
		c.once.Do(c.ahead.fill)
	}
	n, err := c.Conn.Read(b)
	c.read.Add(int64(n))
	return n, err
}

// aheadConn is the upstream socket. fill reads from it, for at most 10
// seconds, until a TLS record ends when records is set, or else until it
// has a byte. Those bytes go only to a read under a read deadline, which
// is the probe's (checkIdle): a read with none, the idle watch's, waits
// for one, so the bytes reach the socket, as the proxy sees it, after
// the watch and before the probe. A read under a deadline that has
// passed returns os.ErrDeadlineExceeded and no byte, as Go's own does.
type aheadConn struct {
	net.Conn
	records bool

	mu       sync.Mutex
	set      *sync.Cond // broadcast when the read deadline changes
	deadline time.Time
	filling  bool
	buf      []byte
	ends     recordEnds
}

func (c *aheadConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	c.cond().Broadcast()
	if c.filling {
		return nil
	}
	return c.Conn.SetReadDeadline(t)
}

// Close also ends a read that waits for a deadline.
func (c *aheadConn) Close() error {
	c.mu.Lock()
	c.deadline = time.Now()
	c.cond().Broadcast()
	c.mu.Unlock()
	return c.Conn.Close()
}

// cond returns set, made on first use. c.mu is held.
func (c *aheadConn) cond() *sync.Cond {
	if c.set == nil {
		c.set = sync.NewCond(&c.mu)
	}
	return c.set
}

func (c *aheadConn) fill() {
	c.mu.Lock()
	c.filling = true
	ended := c.ends.whole
	c.mu.Unlock()
	_ = c.Conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	b := make([]byte, 64<<10)
	for {
		c.mu.Lock()
		done := len(c.buf) > 0 && (!c.records || c.ends.whole > ended)
		c.mu.Unlock()
		if done {
			break
		}
		n, err := c.Conn.Read(b)
		c.mu.Lock()
		c.buf = append(c.buf, b[:n]...)
		c.ends.feed(b[:n])
		c.mu.Unlock()
		if err != nil {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.filling = false
	_ = c.Conn.SetReadDeadline(c.deadline)
}

func (c *aheadConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	if len(c.buf) == 0 {
		c.mu.Unlock()
		n, err := c.Conn.Read(b)
		c.mu.Lock()
		c.ends.feed(b[:n])
		c.mu.Unlock()
		return n, err
	}
	defer c.mu.Unlock()
	for c.deadline.IsZero() {
		c.cond().Wait()
	}
	if !time.Now().Before(c.deadline) {
		return 0, os.ErrDeadlineExceeded
	}
	n := copy(b, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

// recordEnds follows the TLS records in the bytes read from a socket,
// from its first byte, and counts the records read whole.
type recordEnds struct {
	head  []byte // the bytes of the next record's header read so far
	left  int    // the bytes of the current record's body still to come
	whole int
}

func (r *recordEnds) feed(b []byte) {
	for len(b) > 0 {
		if r.left > 0 {
			n := min(r.left, len(b))
			r.left -= n
			b = b[n:]
			if r.left == 0 {
				r.whole++
			}
			continue
		}
		n := min(5-len(r.head), len(b))
		r.head = append(r.head, b[:n]...)
		b = b[n:]
		if len(r.head) == 5 {
			r.left = int(binary.BigEndian.Uint16(r.head[3:5]))
			r.head = r.head[:0]
			if r.left == 0 {
				r.whole++
			}
		}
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
