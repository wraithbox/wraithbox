package egress

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
)

// pipes is a fake Socketpair of two pipes, so a test sees which ends
// wb-hostd closed.
type pipes struct {
	mu    sync.Mutex
	pairs [][2]*os.File
	err   error
}

func (p *pipes) socketpair(int) (a, b *os.File, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, nil, p.err
	}
	a, b, err = os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	p.pairs = append(p.pairs, [2]*os.File{a, b})
	return a, b, nil
}

func (p *pipes) last(t *testing.T) (a, b *os.File) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.pairs) == 0 {
		t.Fatal("no socketpair was made")
	}
	pair := p.pairs[len(p.pairs)-1]
	return pair[0], pair[1]
}

// payloadPipe is a fake Pipe. wb-hostd gets the write end of a pipe the
// test reads, and the read end of another pipe to send. With closeEarly
// the test's reader is closed before wb-hostd writes.
type payloadPipe struct{ closeEarly bool }

func (pp *payloadPipe) pipe() (r, w *os.File, err error) {
	ours, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	r, other, err := os.Pipe()
	if err != nil {
		_ = ours.Close()
		_ = w.Close()
		return nil, nil, err
	}
	_ = other.Close()
	if pp.closeEarly {
		_ = ours.Close()
		return r, w, nil
	}
	go func() {
		_, _ = io.Copy(io.Discard, ours)
		_ = ours.Close()
	}()
	return r, w, nil
}

// isClosed reports whether wb-hostd closed f.
func isClosed(f *os.File) bool { return errors.Is(f.Close(), os.ErrClosed) }

// isOpen reports whether wb-hostd still holds f, without closing it.
func isOpen(f *os.File) bool {
	_, err := f.Stat()
	return err == nil
}

// gave is one call of a HandoffRequest's Give.
type gave struct {
	vm     string
	f      *os.File
	number uint64
}

type proxydHarness struct {
	t      *testing.T
	p      *Proxyd
	conn   *fakeConn
	proxyd *ender
	netd   map[string]*ender
	state  *State
	pipes  *pipes
	pay    *payloadPipe
	logs   *syncBuffer
	served chan error
	// gave gets each wb-netd end a Handoff gives.
	gave chan gave
	// giveErr is the error Give returns.
	giveErr error

	mu sync.Mutex
	// sent is the last HandoffSocket a Handoff sent.
	sent *egressv1.HandoffSocket
	// ends are the HandoffSocketEnds sent and not yet checked.
	ends []*egressv1.HandoffSocketEnd
}

// newProxyd starts a Proxyd on a fake channel whose wb-proxyd sent its
// version record, with the work and isolated VMs started.
func newProxyd(t *testing.T, ackTimeout time.Duration) *proxydHarness {
	t.Helper()
	log, buf := newLog()
	h := &proxydHarness{
		t: t, conn: newFakeConn(), proxyd: newEnder(),
		netd:  map[string]*ender{"work": newEnder(), "isolated": newEnder()},
		state: NewState(StateConfig{Log: log}), pipes: &pipes{}, pay: &payloadPipe{}, logs: buf,
		served: make(chan error, 1), gave: make(chan gave, 8),
	}
	h.state.Start("work", false)
	h.state.Start("isolated", false)
	p, err := NewProxyd(ProxydConfig{
		Conn: h.conn, Own: own, Log: log, Proxyd: h.proxyd, State: h.state, AckTimeout: ackTimeout,
		Socketpair: h.pipes.socketpair,
		Pipe:       h.pay.pipe,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.p = p
	h.conn.expectVersion(t)
	h.conn.push(hostversion.Record(own))
	go func() { h.served <- p.Serve(context.Background()) }()
	t.Cleanup(func() { _ = h.conn.Close(); <-h.served })
	return h
}

func ackOf(vm string, gen, number uint64) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketAck{
		HandoffSocketAck: &egressv1.HandoffSocketAck{Vm: vm, Generation: gen, Number: number},
	}}
}

func closedOf(vm string, gen, number uint64, rule, check string) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketClosed{
		HandoffSocketClosed: &egressv1.HandoffSocketClosed{Vm: vm, Generation: gen, Number: number, Rule: rule, Check: check},
	}}
}

// noticeOf is a HandoffSocketClosed for work generation 1, charged to
// wb-netd.
func noticeOf(number uint64) *egressv1.ProxydToHostd {
	return closedOf("work", 1, number, "name-report-malformed", "name-form")
}

func endedOf(vm string, gen, number uint64, stop bool, seq uint64) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketEnded{
		HandoffSocketEnded: &egressv1.HandoffSocketEnded{Vm: vm, Generation: gen, Number: number, Stop: stop, Sequence: seq},
	}}
}

func heldOf(gen, number uint64) *egressv1.HandoffSocketHeld {
	return &egressv1.HandoffSocketHeld{Generation: gen, Number: number}
}

// req is a HandoffRequest for vm whose Give hands the end to the test.
func (h *proxydHarness) req(vm string, gen uint64, running bool) HandoffRequest {
	r := HandoffRequest{VM: vm, Generation: gen, Running: running, Give: func(f *os.File, number uint64) error {
		h.gave <- gave{vm: vm, f: f, number: number}
		return h.giveErr
	}}
	if e, ok := h.netd[vm]; ok {
		r.Netd = e
	}
	return r
}

// nextHandoff returns the next HandoffSocket sent. The ends sent before
// it are kept for expectEnd.
func (h *proxydHarness) nextHandoff() (*egressv1.HandoffSocket, bool) {
	h.t.Helper()
	for {
		m, hasFD := h.conn.nextControl(h.t)
		if e := m.GetHandoffSocketEnd(); e != nil {
			h.mu.Lock()
			h.ends = append(h.ends, e)
			h.mu.Unlock()
			continue
		}
		return m.GetHandoffSocket(), hasFD
	}
}

// expectEnd checks that the next HandoffSocketEnd sent names vm, gen,
// number and stop.
func (h *proxydHarness) expectEnd(vm string, gen, number uint64, stop bool) {
	h.t.Helper()
	h.mu.Lock()
	var e *egressv1.HandoffSocketEnd
	if len(h.ends) > 0 {
		e, h.ends = h.ends[0], h.ends[1:]
	}
	h.mu.Unlock()
	if e == nil {
		m, hasFD := h.conn.nextControl(h.t)
		e = m.GetHandoffSocketEnd()
		if e == nil || hasFD {
			h.t.Fatalf("sent %v (descriptor %v), want a HandoffSocketEnd", m, hasFD)
		}
	}
	if e.GetVm() != vm || e.GetGeneration() != gen || e.GetNumber() != number || e.GetStop() != stop {
		h.t.Fatalf("sent %v, want the end of %s %d socket %d, stop %v", e, vm, gen, number, stop)
	}
}

// answerEnd expects an end and answers it.
func (h *proxydHarness) answerEnd(vm string, gen, number uint64, stop bool) {
	h.t.Helper()
	h.expectEnd(vm, gen, number, stop)
	h.conn.pushMsg(h.t, endedOf(vm, gen, number, stop, 0))
}

// handoff starts a Handoff and checks the HandoffSocket message it
// sends. It returns the call's error and the socket's number.
func (h *proxydHarness) handoff(vm string, gen uint64, running bool) (chan error, uint64) {
	h.t.Helper()
	res := make(chan error, 1)
	r := h.req(vm, gen, running)
	go func() { res <- h.p.Handoff(context.Background(), r) }()
	s, hasFD := h.nextHandoff()
	if s.GetVm() != vm || s.GetGeneration() != gen || !hasFD {
		h.t.Fatalf("sent %v (descriptor %v), want a HandoffSocket for %s %d", s, hasFD, vm, gen)
	}
	h.mu.Lock()
	h.sent = s
	h.mu.Unlock()
	return res, s.GetNumber()
}

// hold waits for Give and sends wb-netd's HandoffSocketHeld for it.
func (h *proxydHarness) hold(vm string, gen uint64) {
	h.t.Helper()
	g := h.given()
	if g.vm != vm {
		h.t.Fatalf("gave %s's end, want %s's", g.vm, vm)
	}
	if err := h.state.Held(vm, h.netd[vm], heldOf(gen, g.number)); err != nil {
		h.t.Fatalf("Held: %v", err)
	}
}

func (h *proxydHarness) given() gave {
	h.t.Helper()
	select {
	case g := <-h.gave:
		return g
	case <-time.After(wait):
		h.t.Fatal("Give wasn't called")
		return gave{}
	}
}

func result(t *testing.T, res chan error) error {
	t.Helper()
	select {
	case err := <-res:
		return err
	case <-time.After(wait):
		t.Fatal("Handoff didn't return")
		return nil
	}
}

// serve sets up a serving socket and returns its number.
func (h *proxydHarness) serve(vm string, gen uint64, running bool) uint64 {
	h.t.Helper()
	res, number := h.handoff(vm, gen, running)
	h.conn.pushMsg(h.t, ackOf(vm, gen, number))
	h.hold(vm, gen)
	if err := result(h.t, res); err != nil {
		h.t.Fatalf("Handoff: %v", err)
	}
	return number
}

// latest returns the state of vm's latest socket.
func (h *proxydHarness) latest(vm string) (uint64, sockState) {
	h.state.mu.Lock()
	defer h.state.mu.Unlock()
	sk := h.state.socks[vm].latest
	return sk.number, sk.state
}

func (h *proxydHarness) expectServeEnded() {
	h.t.Helper()
	select {
	case err := <-h.served:
		if err == nil {
			h.t.Fatal("Serve returned nil")
		}
		h.served <- err
	case <-time.After(wait):
		h.t.Fatal("Serve didn't end")
	}
}

// expectNotEnded checks that no daemon was ended.
func (h *proxydHarness) expectNotEnded() {
	h.t.Helper()
	if got := h.proxyd.got(); len(got) != 0 {
		h.t.Fatalf("wb-proxyd ended with %q", got)
	}
	for vm, e := range h.netd {
		if got := e.got(); len(got) != 0 {
			h.t.Fatalf("wb-netd of %s ended with %q", vm, got)
		}
	}
}

func expectSetupError(t *testing.T, err error, check string) {
	t.Helper()
	if se, ok := errors.AsType[*SetupError](err); !ok || se.Rule != RuleSetupFailed || se.Check != check {
		t.Fatalf("error %v, want %s %s", err, RuleSetupFailed, check)
	}
}

func expectPending(t *testing.T, res chan error, what string) {
	t.Helper()
	select {
	case err := <-res:
		t.Fatalf("Handoff returned %v before %s", err, what)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestHandoffServes: Handoff numbers the socket from 1, returns only
// once wb-proxyd acknowledged its end and wb-netd held its own, and
// closes wb-hostd's copies of both (S07-20-handoff-sockets, "States").
func TestHandoffServes(t *testing.T) {
	h := newProxyd(t, wait)
	res, number := h.handoff("work", 4, false)
	if number != 1 || !h.sent.GetFresh() {
		t.Fatalf("first socket %d fresh %v, want 1 and fresh", number, h.sent.GetFresh())
	}
	proxydEnd, netdEnd := h.pipes.last(t)
	expectPending(t, res, "the ack")
	if !isOpen(proxydEnd) {
		t.Fatal("wb-hostd closed its copy of wb-proxyd's end before the ack")
	}
	h.conn.pushMsg(t, ackOf("work", 4, 1))
	g := h.given()
	if g.f != netdEnd || g.number != 1 {
		t.Fatalf("gave %v number %d, want wb-netd's end and 1", g.f, g.number)
	}
	expectPending(t, res, "HandoffSocketHeld")
	if !isOpen(netdEnd) {
		t.Fatal("wb-hostd closed its copy of wb-netd's end before HandoffSocketHeld")
	}
	if err := h.state.Held("work", h.netd["work"], heldOf(4, 1)); err != nil {
		t.Fatal(err)
	}
	if err := result(t, res); err != nil {
		t.Fatal(err)
	}
	if !isClosed(proxydEnd) || !isClosed(netdEnd) {
		t.Fatal("wb-hostd kept a copy of an end")
	}
	if n, st := h.latest("work"); n != 1 || st != sockServing {
		t.Fatalf("socket %d is %s, want 1 serving", n, st)
	}
	if n := h.serve("work", 4, true); n != 2 {
		t.Fatalf("replacement number %d, want 2", n)
	}
	h.expectNotEnded()
}

// TestHandoffNoAck: no ack within the timeout fails the start with
// proxyd-setup-failed, closes both ends and sends a socket end. At a
// start no daemon is charged. The late ack is stale, and the retry gets
// a new number that only its own ack serves (S07-20-handoff-sockets,
// "Notices for another socket").
func TestHandoffNoAck(t *testing.T) {
	h := newProxyd(t, 300*time.Millisecond)
	res, number := h.handoff("work", 1, false)
	expectSetupError(t, result(t, res), checkAckTimeout)
	proxydEnd, netdEnd := h.pipes.last(t)
	if !isClosed(proxydEnd) || !isClosed(netdEnd) {
		t.Fatal("an end is still open")
	}
	expectLog(t, h.logs, `"rule":"proxyd-setup-failed"`, `"decision":"fail-start"`, `"check":"ack-timeout"`, `"vm":"work"`)
	h.answerEnd("work", 1, number, false)
	h.conn.pushMsg(t, ackOf("work", 1, number))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`, `"notice":"HandoffSocketAck"`, `"number":1`)
	if n := h.serve("work", 1, false); n != 2 {
		t.Fatalf("retry number %d, want 2", n)
	}
	h.expectNotEnded()
}

// TestHandoffRetryAfterTimeout: a retry after a timeout gets a new
// number, and the timed-out attempt's late ack is stale and doesn't
// acknowledge the retry.
func TestHandoffRetryAfterTimeout(t *testing.T) {
	h := newProxyd(t, 300*time.Millisecond)
	res, old := h.handoff("work", 1, false)
	expectSetupError(t, result(t, res), checkAckTimeout)
	res, number := h.handoff("work", 1, false)
	h.answerEnd("work", 1, old, false)
	if number != old+1 {
		t.Fatalf("retry number %d, want %d", number, old+1)
	}
	h.conn.pushMsg(t, ackOf("work", 1, old))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`, `"number":1`)
	expectPending(t, res, "its own ack")
	h.conn.pushMsg(t, ackOf("work", 1, number))
	h.hold("work", 1)
	if err := result(t, res); err != nil {
		t.Fatal(err)
	}
	h.expectNotEnded()
}

// TestHandoffRunningDeadlines: on a running VM a missed ack ends
// wb-proxyd, and a missed HandoffSocketHeld ends the wb-netd the socket
// was given to (S07-20-handoff-sockets, "Who a failure is charged to").
// At a start neither is charged.
func TestHandoffRunningDeadlines(t *testing.T) {
	t.Run("ack-timeout", func(t *testing.T) {
		h := newProxyd(t, 100*time.Millisecond)
		res, _ := h.handoff("work", 1, true)
		expectSetupError(t, result(t, res), checkAckTimeout)
		h.proxyd.expect(t, RuleProxydEnded)
		expectLog(t, h.logs, `"rule":"handoff-proxyd-ended"`, `"check":"ack-timeout"`)
	})
	t.Run("held-timeout", func(t *testing.T) {
		h := newProxyd(t, 300*time.Millisecond)
		res, number := h.handoff("work", 1, true)
		h.conn.pushMsg(t, ackOf("work", 1, number))
		h.given()
		expectSetupError(t, result(t, res), checkHeldTimeout)
		h.netd["work"].expect(t, RuleNetdEnded)
		h.answerEnd("work", 1, number, false)
		if got := h.proxyd.got(); len(got) != 0 {
			t.Fatalf("wb-proxyd ended with %q", got)
		}
	})
	t.Run("held-timeout at a start", func(t *testing.T) {
		h := newProxyd(t, 300*time.Millisecond)
		res, number := h.handoff("work", 1, false)
		h.conn.pushMsg(t, ackOf("work", 1, number))
		h.given()
		expectSetupError(t, result(t, res), checkHeldTimeout)
		h.answerEnd("work", 1, number, false)
		h.expectNotEnded()
	})
}

// TestNoticeRefused: an ack for a number wb-hostd didn't send, a
// duplicate ack, and an ack before any socket end wb-proxyd with
// control-message-refused. A HandoffSocketHeld for a number not given to
// that wb-netd, and a duplicate, are refused, and the caller ends that
// wb-netd (S07-20-handoff-sockets, "Notices for another socket").
func TestNoticeRefused(t *testing.T) {
	t.Run("ack for an unsent number", func(t *testing.T) {
		h := newProxyd(t, wait)
		h.handoff("work", 1, false)
		h.conn.pushMsg(t, ackOf("work", 1, 2))
		h.proxyd.expect(t, RuleControlRefused)
		expectLog(t, h.logs, `"check":"socket-not-offered"`)
	})
	t.Run("duplicate ack", func(t *testing.T) {
		h := newProxyd(t, wait)
		_, number := h.handoff("work", 1, false)
		h.conn.pushMsg(t, ackOf("work", 1, number))
		h.given()
		h.conn.pushMsg(t, ackOf("work", 1, number))
		h.proxyd.expect(t, RuleControlRefused)
		expectLog(t, h.logs, `"check":"notice-not-awaited"`)
	})
	t.Run("ack for a socket not sent", func(t *testing.T) {
		h := newProxyd(t, wait)
		h.pipes.err = errors.New("no descriptors")
		expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkSocketpair)
		h.conn.pushMsg(t, ackOf("work", 1, 1))
		h.proxyd.expect(t, RuleControlRefused)
		expectLog(t, h.logs, `"check":"socket-not-offered"`)
	})
	t.Run("ack of another VM's number", func(t *testing.T) {
		h := newProxyd(t, wait)
		h.handoff("work", 1, false)
		h.conn.pushMsg(t, ackOf("isolated", 1, 1))
		h.proxyd.expect(t, RuleControlRefused)
	})
	t.Run("held", func(t *testing.T) {
		h := newProxyd(t, wait)
		res, number := h.handoff("work", 1, false)
		if err := h.state.Held("work", h.netd["work"], heldOf(1, number)); err == nil {
			t.Fatal("a Held before the ack passed")
		}
		h.conn.pushMsg(t, ackOf("work", 1, number))
		h.given()
		for _, bad := range []struct {
			name string
			netd Ender
			gen  uint64
			num  uint64
		}{
			{"unsent number", h.netd["work"], 1, number + 1},
			{"another wb-netd", h.netd["isolated"], 1, number},
			{"another generation", h.netd["work"], 2, number},
		} {
			if err := h.state.Held("work", bad.netd, heldOf(bad.gen, bad.num)); err == nil {
				t.Fatalf("%s: Held passed", bad.name)
			}
		}
		if err := h.state.Held("work", h.netd["work"], heldOf(1, number)); err != nil {
			t.Fatal(err)
		}
		if err := h.state.Held("work", h.netd["work"], heldOf(1, number)); err == nil {
			t.Fatal("a duplicate Held passed")
		}
		if err := result(t, res); err != nil {
			t.Fatal(err)
		}
	})
}

// TestHandoffClosedCharges: a HandoffSocketClosed for a serving socket
// ends the daemon its rule and check are charged to, once, and the other
// VM's socket goes on (S07-20-handoff-sockets, "Who a failure is charged
// to").
func TestHandoffClosedCharges(t *testing.T) {
	tests := []struct {
		rule, check string
		proxyd      bool
	}{
		{"name-report-malformed", "name-form", false},
		{"name-report-malformed", "synthetic-range", false},
		{"stream-reset-unsent", "buffer-full", false},
		{"handoff-socket-ended", "peer-closed", false},
		{"handoff-socket-ended", "control-cut", false},
		{"handoff-socket-ended", "receive-failed", true},
		{"handoff-socket-ended", "version-record", true},
		{"handoff-socket-ended", "send-failed", true},
	}
	for _, tt := range tests {
		t.Run(tt.rule+"/"+tt.check, func(t *testing.T) {
			h := newProxyd(t, wait)
			n := h.serve("work", 1, false)
			h.serve("isolated", 1, false)
			h.conn.pushMsg(t, closedOf("work", 1, n, tt.rule, tt.check))
			if tt.proxyd {
				h.proxyd.expect(t, RuleProxydEnded)
				expectLog(t, h.logs, `"rule":"handoff-proxyd-ended"`, `"check":"`+tt.check+`"`)
				return
			}
			h.netd["work"].expect(t, RuleNetdEnded)
			expectLog(t, h.logs, `"rule":"handoff-netd-ended"`, `"vm":"work"`, `"proxyd_rule":"`+tt.rule+`"`)
			if _, st := h.latest("work"); st != sockClosed {
				t.Fatalf("work's socket is %s, want closed", st)
			}
			if _, st := h.latest("isolated"); st != sockServing {
				t.Fatalf("isolated's socket is %s, want serving", st)
			}
			// Still once.
			h.netd["work"].expect(t, RuleNetdEnded)
			if got := append(h.proxyd.got(), h.netd["isolated"].got()...); len(got) != 0 {
				t.Fatalf("another daemon ended with %q", got)
			}
		})
	}
}

// TestLateNoticeForReplaced: a late HandoffSocketClosed for a replaced
// socket is stale, and the replacement keeps serving.
func TestLateNoticeForReplaced(t *testing.T) {
	h := newProxyd(t, wait)
	old := h.serve("work", 1, false)
	n := h.serve("work", 1, true)
	h.conn.pushMsg(t, noticeOf(old))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`, `"notice":"HandoffSocketClosed"`)
	if got, st := h.latest("work"); got != n || st != sockServing {
		t.Fatalf("socket %d is %s, want %d serving", got, st, n)
	}
	h.expectNotEnded()
}

// TestOldNoticeRefused: a notice for an older socket is refused when
// that socket didn't go to the sender under the notice's generation,
// when it repeats a notice the socket got, stale or not, and when the
// socket is older than the ones wb-hostd keeps (S07-20-handoff-sockets,
// "Notices for another socket"). So a sender can't flood stale notices.
func TestOldNoticeRefused(t *testing.T) {
	tests := []struct {
		name  string
		check string
		send  func(h *proxydHarness, old uint64)
	}{
		{"another generation", checkNotOffered, func(h *proxydHarness, old uint64) {
			h.conn.pushMsg(h.t, closedOf("work", 2, old, "handoff-socket-ended", "peer-closed"))
		}},
		{"second closed", checkNotWaited, func(h *proxydHarness, old uint64) {
			h.conn.pushMsg(h.t, noticeOf(old))
			h.conn.pushMsg(h.t, noticeOf(old))
		}},
		{"second ack", checkNotWaited, func(h *proxydHarness, old uint64) {
			h.conn.pushMsg(h.t, ackOf("work", 1, old))
		}},
		{"past the kept sockets", checkNotOffered, func(h *proxydHarness, old uint64) {
			for range keptSockets {
				h.serve("work", 1, true)
			}
			h.conn.pushMsg(h.t, noticeOf(old))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newProxyd(t, wait)
			old := h.serve("work", 1, false)
			h.serve("work", 1, true)
			tt.send(h, old)
			h.proxyd.expect(t, RuleControlRefused)
			expectLog(t, h.logs, `"check":"`+tt.check+`"`)
		})
	}
}

// TestOldHeldRefused: a wb-netd's second HandoffSocketHeld for a socket
// is refused, stale or not, and so is one for a socket given to the
// wb-netd before it.
func TestOldHeldRefused(t *testing.T) {
	h := newProxyd(t, wait)
	old := h.serve("work", 1, false)
	first := h.netd["work"]
	h.state.NetdEnded("work", first)
	h.answerEnd("work", 1, old, false)
	h.netd["work"] = newEnder()
	n := h.serve("work", 1, true)
	for _, bad := range []struct {
		name   string
		netd   Ender
		number uint64
	}{
		{"repeat for the latest", h.netd["work"], n},
		{"repeat for the old socket", first, old},
		{"old socket from the new wb-netd", h.netd["work"], old},
	} {
		err := h.state.Held("work", bad.netd, heldOf(1, bad.number))
		if _, ok := errors.AsType[*noticeError](err); !ok {
			t.Fatalf("%s: Held = %v, want a refusal", bad.name, err)
		}
	}
	h.expectNotEnded()
}

// TestNetdRestartLateClosed: after a wb-netd ends, its socket is ended
// and gets a socket end. A late HandoffSocketClosed for it is stale and
// doesn't end the restarted wb-netd.
func TestNetdRestartLateClosed(t *testing.T) {
	h := newProxyd(t, wait)
	old := h.serve("work", 1, false)
	first := h.netd["work"]
	h.state.NetdEnded("work", first)
	h.answerEnd("work", 1, old, false)
	if _, st := h.latest("work"); st != sockEnded {
		t.Fatalf("socket is %s, want ended", st)
	}
	h.netd["work"] = newEnder()
	n := h.serve("work", 1, true)
	h.state.NetdEnded("work", first)
	h.conn.pushMsg(t, closedOf("work", 1, old, "handoff-socket-ended", "peer-closed"))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`, `"number":1`)
	if got, st := h.latest("work"); got != n || st != sockServing {
		t.Fatalf("socket %d is %s, want %d serving", got, st, n)
	}
	h.expectNotEnded()
}

// TestHandoffNoticeBeforeAck: a HandoffSocketClosed for the socket a
// Handoff waits on fails that Handoff with handoff-closed and closes
// both ends, so wb-netd never gets a socket wb-proxyd closed. At a start
// no daemon is ended, and the ack after the notice is stale.
func TestHandoffNoticeBeforeAck(t *testing.T) {
	h := newProxyd(t, wait)
	res, number := h.handoff("work", 1, false)
	h.conn.pushMsg(t, noticeOf(number))
	expectSetupError(t, result(t, res), checkHandoffClosed)
	proxydEnd, netdEnd := h.pipes.last(t)
	if !isClosed(proxydEnd) || !isClosed(netdEnd) {
		t.Fatal("an end is still open")
	}
	expectLog(t, h.logs, "hand-off socket closed before it served", `"rule":"proxyd-setup-failed"`, `"vm":"work"`)
	h.conn.pushMsg(t, ackOf("work", 1, number))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`)
	h.serve("work", 2, false)
	h.expectNotEnded()
}

// TestHandoffProxydEnds: the end of wb-proxyd's channel while a start
// waits fails the start, and closes wb-netd's end.
func TestHandoffProxydEnds(t *testing.T) {
	h := newProxyd(t, wait)
	res, _ := h.handoff("work", 1, false)
	close(h.conn.in)
	expectSetupError(t, result(t, res), checkProxydEnded)
	if _, netdEnd := h.pipes.last(t); !isClosed(netdEnd) {
		t.Fatal("wb-netd's end is open")
	}
}

// TestHandoffSendFails: a failed send ends wb-proxyd, fails the start,
// and leaves no end open.
func TestHandoffSendFails(t *testing.T) {
	h := newProxyd(t, wait)
	h.conn.mu.Lock()
	h.conn.sendErr = errors.New("broken")
	h.conn.mu.Unlock()
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkSend)
	h.proxyd.expect(t, RuleControlFailed)
	if a, b := h.pipes.last(t); !isClosed(a) || !isClosed(b) {
		t.Fatal("an end is open")
	}
}

// TestHandoffGiveFails: a failed Give fails the start, and the socket
// gets a socket end.
func TestHandoffGiveFails(t *testing.T) {
	h := newProxyd(t, wait)
	h.giveErr = errors.New("no channel")
	res, number := h.handoff("work", 1, false)
	h.conn.pushMsg(t, ackOf("work", 1, number))
	h.given()
	expectSetupError(t, result(t, res), checkGive)
	h.answerEnd("work", 1, number, false)
	h.expectNotEnded()
}

// TestHandoffRefusedBeforeSend: a request with no wb-netd, a failed
// socketpair, an older generation, and a canceled start fail the start.
func TestHandoffRefusedBeforeSend(t *testing.T) {
	h := newProxyd(t, wait)
	expectSetupError(t, h.p.Handoff(context.Background(), HandoffRequest{VM: "work", Generation: 1}), checkRequest)
	h.pipes.err = errors.New("no descriptors")
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkSocketpair)
	h.pipes.err = nil

	h.serve("work", 5, false)
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 4, false)), checkGenerationOlder)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	expectSetupError(t, h.p.Handoff(ctx, h.req("work", 6, false)), checkCanceled)
}

// TestControlMessageRefused: a message wb-hostd refuses, an ack or an
// answer it didn't ask for, a StoreFetched that answers no placeholder
// message, and a kind with no handler yet (a CA reply) end wb-proxyd
// with control-message-refused, and Serve stops.
func TestControlMessageRefused(t *testing.T) {
	tests := []struct {
		name string
		push func(t *testing.T, c *fakeConn)
	}{
		{"garbage", func(_ *testing.T, c *fakeConn) { c.push([]byte{0xff}) }},
		{"no kind", func(t *testing.T, c *fakeConn) { t.Helper(); c.pushMsg(t, &egressv1.ProxydToHostd{}) }},
		{"unasked ack", func(t *testing.T, c *fakeConn) { t.Helper(); c.pushMsg(t, ackOf("work", 1, 1)) }},
		{"unasked notice", func(t *testing.T, c *fakeConn) { t.Helper(); c.pushMsg(t, noticeOf(1)) }},
		{"unasked end answer", func(t *testing.T, c *fakeConn) { t.Helper(); c.pushMsg(t, endedOf("work", 1, 1, true, 0)) }},
		{"unasked policy ack", func(t *testing.T, c *fakeConn) {
			t.Helper()
			c.pushMsg(t, &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PolicyAck{PolicyAck: &egressv1.PolicyAck{Vm: "work", Sequence: 1}}})
		}},
		{"CA reply", func(t *testing.T, c *fakeConn) {
			t.Helper()
			c.pushMsg(t, &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_CaRemoved{CaRemoved: &egressv1.CaRemoved{}}})
		}},
		{"unasked StoreFetched", func(t *testing.T, c *fakeConn) {
			t.Helper()
			c.pushMsg(t, &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_StoreFetched{StoreFetched: &egressv1.StoreFetched{
				Vm: "work", Fetches: []*egressv1.StoreFetch{{Binding: "claude-oauth-token"}},
			}}})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newProxyd(t, wait)
			tt.push(t, h.conn)
			h.proxyd.expect(t, RuleControlRefused)
			h.expectServeEnded()
			expectLog(t, h.logs, `"rule":"control-message-refused"`, `"decision":"end-sender"`)
		})
	}
}

// TestProxydVersionRefused: another build's version record ends
// wb-proxyd before any message is read.
func TestProxydVersionRefused(t *testing.T) {
	log, _ := newLog()
	conn, end := newFakeConn(), newEnder()
	p, err := NewProxyd(ProxydConfig{Conn: conn, Own: own, Log: log, Proxyd: end, State: NewState(StateConfig{Log: log})})
	if err != nil {
		t.Fatal(err)
	}
	conn.push(hostversion.Record("9.9.9"))
	if err := p.Serve(context.Background()); err == nil {
		t.Fatal("Serve returned nil")
	}
	end.expect(t, hostversion.RuleMismatch)
}

// TestHandoffNotStarted: a Handoff for a VM the State doesn't hold as
// started fails the start before anything is sent.
func TestHandoffNotStarted(t *testing.T) {
	h := newProxyd(t, wait)
	h.state.Stop("work")
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkNotStarted)
	r := h.req("build", 1, false)
	r.Netd = newEnder()
	expectSetupError(t, h.p.Handoff(context.Background(), r), checkNotStarted)
	select {
	case s := <-h.conn.sent:
		t.Fatalf("sent %v", s)
	default:
	}
}

// TestHandoffPending: a second Handoff for a VM while its latest socket
// waits is refused, and the first still serves.
func TestHandoffPending(t *testing.T) {
	h := newProxyd(t, wait)
	res, number := h.handoff("work", 1, false)
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkPending)
	h.conn.pushMsg(t, ackOf("work", 1, number))
	h.hold("work", 1)
	if err := result(t, res); err != nil {
		t.Fatal(err)
	}
}

// TestWithheldHeldDoesNotDelayOtherVM: a wb-netd that withholds its
// HandoffSocketHeld after a wb-proxyd restart delays only its own VM's
// socket. The other VM serves at once, and the withholding wb-netd is
// ended at the deadline.
func TestWithheldHeldDoesNotDelayOtherVM(t *testing.T) {
	h := newProxyd(t, 500*time.Millisecond)
	slow, slowNumber := h.handoff("isolated", 1, true)
	h.conn.pushMsg(t, ackOf("isolated", 1, slowNumber))
	h.given()
	start := time.Now()
	h.serve("work", 1, true)
	if d := time.Since(start); d >= 500*time.Millisecond {
		t.Fatalf("work waited %v for isolated's wb-netd", d)
	}
	expectSetupError(t, result(t, slow), checkHeldTimeout)
	h.netd["isolated"].expect(t, RuleNetdEnded)
	h.answerEnd("isolated", 1, slowNumber, false)
	if got := append(h.proxyd.got(), h.netd["work"].got()...); len(got) != 0 {
		t.Fatalf("another daemon ended with %q", got)
	}
}

// TestHandoffFresh: the first HandoffSocket after a start that cleared
// the VM's state is fresh, and so is a retry after a timeout. A
// replacement after a served one and the first after a restore aren't
// (S07-06-name-mapping, "Lifetime").
func TestHandoffFresh(t *testing.T) {
	h := newProxyd(t, 300*time.Millisecond)
	for _, step := range []struct {
		name    string
		restart func()
		gen     uint64
		ack     bool
		fresh   bool
	}{
		{"start", nil, 1, false, true},
		{"retry after a timeout", nil, 1, true, true},
		{"wb-netd restart", nil, 1, true, false},
		{"restore", func() { h.state.Stop("work"); h.state.Start("work", true) }, 2, true, false},
		{"start after a stop", func() { h.state.Stop("work"); h.state.Start("work", false) }, 3, true, true},
	} {
		if step.restart != nil {
			step.restart()
		}
		res, number := h.handoff("work", step.gen, false)
		if h.sent.GetFresh() != step.fresh {
			t.Fatalf("%s: fresh = %v, want %v", step.name, h.sent.GetFresh(), step.fresh)
		}
		if !step.ack {
			expectSetupError(t, result(t, res), checkAckTimeout)
			h.answerEnd("work", step.gen, number, false)
			continue
		}
		h.conn.pushMsg(t, ackOf("work", step.gen, number))
		h.hold("work", step.gen)
		if err := result(t, res); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
	}
}

// TestNewActivePeriod: wb-hostd clears its own set of the VM's
// wildcard names, then sends wb-proxyd an ActivePeriodStart with no
// descriptor.
func TestNewActivePeriod(t *testing.T) {
	h := newProxyd(t, wait)
	h.serve("work", 1, false)
	mustRecord(t, h.state, ProxydSource(), proxydNameRecord(t, "work", "x.wild.example.com"))
	if _, _, kept := h.state.Kept("work"); len(kept) != 1 {
		t.Fatalf("wb-proxyd's names before the new period: %v", names(kept))
	}
	if err := h.p.NewActivePeriod("work"); err != nil {
		t.Fatal(err)
	}
	if _, _, kept := h.state.Kept("work"); len(kept) != 0 {
		t.Fatalf("wb-proxyd's names after the new period: %v", names(kept))
	}
	m, hasFD := h.conn.nextControl(t)
	if m.GetActivePeriodStart().GetVm() != "work" || hasFD {
		t.Fatalf("sent %v (descriptor %v), want an ActivePeriodStart for work", m, hasFD)
	}
}

// TestNewActivePeriodSendFails: a failed ActivePeriodStart ends
// wb-proxyd, and isn't logged or returned as a failed VM start.
func TestNewActivePeriodSendFails(t *testing.T) {
	h := newProxyd(t, wait)
	h.conn.mu.Lock()
	h.conn.sendErr = errors.New("broken")
	h.conn.mu.Unlock()
	err := h.p.NewActivePeriod("work")
	var se *SetupError
	if err == nil || errors.As(err, &se) {
		t.Fatalf("NewActivePeriod = %v, want an error that isn't a *SetupError", err)
	}
	h.proxyd.expect(t, RuleControlFailed)
	expectLog(t, h.logs, "new active period's message to wb-proxyd failed", `"rule":"control-channel-failed"`, `"vm":"work"`)
	if strings.Contains(h.logs.String(), "fail-start") {
		t.Fatalf("logged as a failed start:\n%s", h.logs.String())
	}
}
