package egress

import (
	"context"
	"errors"
	"testing"
	"time"
)

// stopEnd starts a stop end and returns its result.
func (h *proxydHarness) stopEnd(vm string, gen uint64) chan endResult {
	return h.stopEndCtx(context.Background(), vm, gen)
}

func (h *proxydHarness) stopEndCtx(ctx context.Context, vm string, gen uint64) chan endResult {
	res := make(chan endResult, 1)
	go func() {
		seq, err := h.p.End(ctx, vm, gen)
		res <- endResult{seq, err}
	}()
	return res
}

func endOf(t *testing.T, res chan endResult) endResult {
	t.Helper()
	select {
	case r := <-res:
		return r
	case <-time.After(wait):
		t.Fatal("End didn't return")
		return endResult{}
	}
}

// TestStopEnd: the stop end names the latest socket of the generation,
// which becomes ended, and returns the answer's sequence. A notice for
// the ended socket after it is stale. A second stop end for the
// generation is refused (S07-21-vm-end, "The end exchange").
func TestStopEnd(t *testing.T) {
	h := newProxyd(t, wait)
	h.serve("work", 1, false)
	n := h.serve("work", 1, true)
	res := h.stopEnd("work", 1)
	h.expectEnd("work", 1, n, true)
	if _, st := h.latest("work"); st != sockEnded {
		t.Fatalf("socket is %s, want ended", st)
	}
	h.conn.pushMsg(t, endedOf("work", 1, n, true, 42))
	if r := endOf(t, res); r.err != nil || r.seq != 42 {
		t.Fatalf("End = %d, %v; want 42", r.seq, r.err)
	}
	expectLog(t, h.logs, "hand-off socket end answered", `"stop":true`, `"sequence":42`)
	h.conn.pushMsg(t, closedOf("work", 1, n, "handoff-socket-ended", "peer-closed"))
	expectLog(t, h.logs, `"rule":"handoff-notice-stale"`)
	if _, err := h.p.End(context.Background(), "work", 1); err == nil {
		t.Fatal("a second stop end passed")
	}
	h.expectNotEnded()
}

// TestStopEndNoSocket: a stop end for a generation this wb-proxyd was
// given no socket of sends nothing and returns 0.
func TestStopEndNoSocket(t *testing.T) {
	h := newProxyd(t, wait)
	h.serve("work", 1, false)
	for _, gen := range []uint64{2, 1} {
		vm := "isolated"
		if gen == 2 {
			vm = "work"
		}
		if seq, err := h.p.End(context.Background(), vm, gen); err != nil || seq != 0 {
			t.Fatalf("End(%s, %d) = %d, %v; want 0", vm, gen, seq, err)
		}
	}
	select {
	case s := <-h.conn.sent:
		t.Fatalf("sent %v", s)
	default:
	}
}

// TestStopEndAfterRefusedStart: a start whose socket failed gets a
// socket end, and the stop end after the refused start has its own wait
// and is answered, not stale.
func TestStopEndAfterRefusedStart(t *testing.T) {
	h := newProxyd(t, 300*time.Millisecond)
	res, n := h.handoff("work", 1, false)
	expectSetupError(t, result(t, res), checkAckTimeout)
	h.expectEnd("work", 1, n, false)
	stop := h.stopEnd("work", 1)
	h.expectEnd("work", 1, n, true)
	h.conn.pushMsg(t, endedOf("work", 1, n, true, 0))
	h.conn.pushMsg(t, endedOf("work", 1, n, false, 0))
	if r := endOf(t, stop); r.err != nil {
		t.Fatal(r.err)
	}
	h.expectNotEnded()
}

// TestStopEndForClosedSocket: a socket that closed keeps its state, and
// its stop end is sent and answered.
func TestStopEndForClosedSocket(t *testing.T) {
	h := newProxyd(t, wait)
	n := h.serve("isolated", 2, false)
	h.conn.pushMsg(t, closedOf("isolated", 2, n, "stream-reset-unsent", "deadline"))
	h.netd["isolated"].expect(t, RuleNetdEnded)
	res := h.stopEnd("isolated", 2)
	h.answerEnd("isolated", 2, n, true)
	if r := endOf(t, res); r.err != nil {
		t.Fatal(r.err)
	}
	if _, st := h.latest("isolated"); st != sockClosed {
		t.Fatalf("socket is %s, want closed", st)
	}
	if got := h.proxyd.got(); len(got) != 0 {
		t.Fatalf("wb-proxyd ended with %q", got)
	}
}

// TestSocketEndAndStopEnd: a wb-netd that ends just before its VM's stop
// end causes a socket end, and the stop end for the same number has its
// own wait. Each gets its own answer, in either order, and wb-proxyd
// goes on. A third answer matches no wait and is refused.
func TestSocketEndAndStopEnd(t *testing.T) {
	h := newProxyd(t, wait)
	n := h.serve("work", 1, false)
	h.state.NetdEnded("work", h.netd["work"])
	h.expectEnd("work", 1, n, false)
	res := h.stopEnd("work", 1)
	h.expectEnd("work", 1, n, true)
	h.conn.pushMsg(t, endedOf("work", 1, n, true, 7))
	if r := endOf(t, res); r.err != nil || r.seq != 7 {
		t.Fatalf("End = %d, %v; want 7", r.seq, r.err)
	}
	h.conn.pushMsg(t, endedOf("work", 1, n, false, 0))
	expectLog(t, h.logs, "hand-off socket end answered", `"stop":false`)
	h.state.NetdEnded("work", h.netd["work"])
	h.expectNotEnded()
	h.conn.pushMsg(t, endedOf("work", 1, n, false, 0))
	h.proxyd.expect(t, RuleControlRefused)
	expectLog(t, h.logs, `"check":"unexpected-end"`)
}

// TestEndTimeout: an end wb-proxyd doesn't answer within the deadline
// ends wb-proxyd with handoff-end-timeout (S07-21-vm-end).
func TestEndTimeout(t *testing.T) {
	h := newProxyd(t, 200*time.Millisecond)
	n := h.serve("work", 1, false)
	res := h.stopEnd("work", 1)
	h.expectEnd("work", 1, n, true)
	if r := endOf(t, res); r.err == nil {
		t.Fatal("End returned nil")
	}
	h.proxyd.expect(t, RuleEndTimeout)
	expectLog(t, h.logs, `"rule":"handoff-end-timeout"`)
}

// TestSocketEndTimeout: a socket end wb-proxyd doesn't answer ends it
// too.
func TestSocketEndTimeout(t *testing.T) {
	h := newProxyd(t, 200*time.Millisecond)
	n := h.serve("work", 1, false)
	h.state.NetdEnded("work", h.netd["work"])
	h.expectEnd("work", 1, n, false)
	h.proxyd.expect(t, RuleEndTimeout)
}

// TestStopEndCanceled: a canceled End returns at once, but its wait
// stays to the deadline. A late answer is taken and wb-proxyd goes on,
// and a missing one still ends wb-proxyd (S07-21-vm-end, "The end
// exchange", "Deadline").
func TestStopEndCanceled(t *testing.T) {
	t.Run("late answer", func(t *testing.T) {
		h := newProxyd(t, wait)
		n := h.serve("work", 1, false)
		ctx, cancel := context.WithCancel(context.Background())
		res := h.stopEndCtx(ctx, "work", 1)
		h.expectEnd("work", 1, n, true)
		cancel()
		if r := endOf(t, res); !errors.Is(r.err, context.Canceled) {
			t.Fatalf("End = %v, want canceled", r.err)
		}
		h.conn.pushMsg(t, endedOf("work", 1, n, true, 3))
		expectLog(t, h.logs, "hand-off socket end answered", `"stop":true`, `"sequence":3`)
		h.expectNotEnded()
	})
	t.Run("no answer", func(t *testing.T) {
		h := newProxyd(t, 200*time.Millisecond)
		n := h.serve("work", 1, false)
		ctx, cancel := context.WithCancel(context.Background())
		res := h.stopEndCtx(ctx, "work", 1)
		h.expectEnd("work", 1, n, true)
		cancel()
		if r := endOf(t, res); !errors.Is(r.err, context.Canceled) {
			t.Fatalf("End = %v, want canceled", r.err)
		}
		h.proxyd.expect(t, RuleEndTimeout)
	})
}

// TestHandoffAfterStopEnd: no socket of a generation follows its stop
// end, and the next generation's does (S07-21-vm-end, "Order at a VM
// stop").
func TestHandoffAfterStopEnd(t *testing.T) {
	h := newProxyd(t, wait)
	n := h.serve("work", 1, false)
	res := h.stopEnd("work", 1)
	h.answerEnd("work", 1, n, true)
	if r := endOf(t, res); r.err != nil {
		t.Fatal(r.err)
	}
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkVMStopped)
	h.serve("work", 2, false)
	h.expectNotEnded()
}

// TestStopEndAfterSocketpairFailed: the latest socket of the generation
// failed before wb-hostd gave it to anyone, so it has no owner. The
// stop end still goes to the wb-proxyd that holds an earlier socket of
// the generation, and names the highest number offered for it
// (S07-21-vm-end, "The end exchange").
func TestStopEndAfterSocketpairFailed(t *testing.T) {
	h := newProxyd(t, wait)
	n := h.serve("work", 1, false)
	h.pipes.err = errors.New("no descriptors")
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, true)), checkSocketpair)
	res := h.stopEnd("work", 1)
	h.answerEnd("work", 1, n+1, true)
	if r := endOf(t, res); r.err != nil {
		t.Fatal(r.err)
	}
	h.expectNotEnded()
}

// TestSkippedStopEndStops: a stop end that wb-hostd doesn't send, because
// this wb-proxyd holds no socket of the generation, still stops the
// generation: no socket of it follows, and a second stop end is refused
// (S07-21-vm-end, "Order at a VM stop").
func TestSkippedStopEndStops(t *testing.T) {
	h := newProxyd(t, wait)
	h.pipes.err = errors.New("no descriptors")
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkSocketpair)
	if seq, err := h.p.End(context.Background(), "work", 1); err != nil || seq != 0 {
		t.Fatalf("End = %d, %v; want 0", seq, err)
	}
	expectLog(t, h.logs, `"rule":"handoff-stop-end-skipped"`)
	h.pipes.err = nil
	expectSetupError(t, h.p.Handoff(context.Background(), h.req("work", 1, false)), checkVMStopped)
	if _, err := h.p.End(context.Background(), "work", 1); err == nil {
		t.Fatal("a second stop end passed")
	}
}
