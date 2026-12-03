package relay

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/sessions"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/tty"

	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
)

// shortHangupWait stands in for hangupWait in the tests.
const shortHangupWait = 50 * time.Millisecond

// abortOnce sets the harness's Abort to count its calls and run end
// once, as a cancel of the call's context ends a gRPC stream.
func (h *harness) abortOnce(end func()) *atomic.Int32 {
	var calls atomic.Int32
	h.cfg.Abort = func() {
		if calls.Add(1) == 1 {
			end()
		}
	}
	return &calls
}

// TestHangupWait is S05-02-exit-status-and-signals, "Hangup", when the
// stream never ends after SIGHUP: a guest that stopped reading holds
// wb-hostd in a send, so it never reads the hangup frame (#859). wb
// waits HangupWait, aborts the call, logs the rule, and exits with 255.
// In interactive use nothing reaches the terminal, and otherwise the
// last line on standard error names the rule.
func TestHangupWait(t *testing.T) {
	for _, tc := range []struct {
		name string
		ttys TTYs
	}{
		{"interactive", allTTYs},
		{"non-interactive", TTYs{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.ttys)
			h.cfg.HangupWait = shortHangupWait
			aborts := h.abortOnce(func() { close(h.stream.frames) })
			h.start()
			sent := time.Now()
			h.sigs <- tty.Hangup
			if got := kind(h.stream.next(t)); got != "hangup" {
				t.Fatalf("frame %q, want hangup", got)
			}
			code := h.wait(t)
			if waited := time.Since(sent); waited < shortHangupWait {
				t.Errorf("wb gave up after %s, before the wait of %s", waited, shortHangupWait)
			}
			if code != ExitFailure || aborts.Load() != 1 {
				t.Fatalf("exit status %d, %d aborts; want 255 and 1", code, aborts.Load())
			}
			if !strings.Contains(h.logs.String(), "rule="+RuleHangupDeadline) {
				t.Errorf("log %q doesn't name the rule", h.logs.String())
			}
			wantHangupReport(t, h, tc.ttys)
		})
	}
}

func wantHangupReport(t *testing.T, h *harness, ttys TTYs) {
	t.Helper()
	if ttys.Stderr {
		if s := h.e.text("stderr"); s != "" {
			t.Errorf("after SIGHUP the terminal got %q", s)
		}
		return
	}
	if l := h.lastLine(); !strings.HasPrefix(l, "wraith box:") || !strings.Contains(l, RuleHangupDeadline) {
		t.Errorf("last line %q doesn't name %s", l, RuleHangupDeadline)
	}
}

// TestHangupWaitHeldSend: the send of the hangup frame itself can be
// held, when wb-hostd stopped reading wb's stream and its flow control
// window is full. The wait starts before the send, and the abort frees
// it.
func TestHangupWaitHeldSend(t *testing.T) {
	h := newHarness(t, allTTYs)
	h.cfg.HangupWait = shortHangupWait
	h.stream.held = make(chan struct{})
	aborts := h.abortOnce(func() {
		close(h.stream.held)
		close(h.stream.frames)
	})
	h.start()
	h.e.waitOut(t, "wb: ")
	h.sigs <- tty.Hangup
	if code := h.wait(t); code != ExitFailure || aborts.Load() != 1 {
		t.Fatalf("exit status %d, %d aborts; want 255 and 1", code, aborts.Load())
	}
	if !strings.Contains(h.logs.String(), "rule="+RuleHangupDeadline) {
		t.Errorf("log %q doesn't name the rule", h.logs.String())
	}
}

// TestHangupWaitHeldLoop: the loop is already held in the Send of an
// earlier input frame when SIGHUP comes, as when a guest floods
// terminal queries and stops reading, so the replies fill wb-hostd's
// window. The wait starts outside the loop, and its abort frees the
// held Send.
func TestHangupWaitHeldLoop(t *testing.T) {
	h := newHarness(t, allTTYs)
	h.cfg.HangupWait = shortHangupWait
	h.stream.held = make(chan struct{})
	h.stream.heldIn = make(chan *terminalv1.ClientFrame, 1)
	aborts := h.abortOnce(func() {
		close(h.stream.held)
		close(h.stream.frames)
	})
	h.start()
	h.e.waitOut(t, "wb: ")
	before := len(h.e.text("stdout"))
	h.typeIn("x")
	select {
	case f := <-h.stream.heldIn:
		if got := kind(f); got != "input x" {
			t.Fatalf("held frame %q, want the input", got)
		}
	case <-time.After(waitLimit):
		t.Fatal("the input's send never started")
	}
	h.sigs <- tty.WindowChange
	h.sigs <- tty.Hangup
	if code := h.wait(t); code != ExitFailure || aborts.Load() != 1 {
		t.Fatalf("exit status %d, %d aborts; want 255 and 1", code, aborts.Load())
	}
	if !strings.Contains(h.logs.String(), "rule="+RuleHangupDeadline) {
		t.Errorf("log %q doesn't name the rule", h.logs.String())
	}
	if after := h.e.text("stdout")[before:]; after != "" {
		t.Errorf("after SIGHUP the terminal got %q", after)
	}
}

// heldHarness is a harness whose stream holds every Send until the
// abort, which also ends the stream.
func heldHarness(t *testing.T, ttys TTYs) (*harness, *atomic.Int32) {
	t.Helper()
	h := newHarness(t, ttys)
	h.cfg.HangupWait = shortHangupWait
	h.stream.held = make(chan struct{})
	h.stream.heldIn = make(chan *terminalv1.ClientFrame, 1)
	aborts := h.abortOnce(func() {
		close(h.stream.held)
		close(h.stream.frames)
	})
	return h, aborts
}

// waitHeld waits until the stream holds the Send of a frame of kind
// want.
func (h *harness) waitHeld(t *testing.T, want string) {
	t.Helper()
	select {
	case f := <-h.stream.heldIn:
		if got := kind(f); got != want {
			t.Fatalf("held frame %q, want %q", got, want)
		}
	case <-time.After(waitLimit):
		t.Fatalf("the send of %q never started", want)
	}
}

// TestSignalDropped: with the loop held in a Send, a signal past
// maxQueuedSignals is dropped and logged with its rule, and a SIGHUP
// after them still starts the wait.
func TestSignalDropped(t *testing.T) {
	h, aborts := heldHarness(t, allTTYs)
	h.start()
	h.typeIn("x")
	h.waitHeld(t, "input x")
	for range maxQueuedSignals + 1 {
		h.sigs <- tty.WindowChange
	}
	h.sigs <- tty.Hangup
	code := h.wait(t)
	if code != ExitFailure || aborts.Load() != 1 {
		t.Fatalf("exit status %d, %d aborts; want 255 and 1", code, aborts.Load())
	}
	logs := h.logs.String()
	if n := strings.Count(logs, "rule="+RuleSignalDropped); n != 1 {
		t.Errorf("%d drops logged, want 1\n%s", n, logs)
	}
	if !strings.Contains(logs, "rule="+RuleHangupDeadline) {
		t.Errorf("log %q doesn't name %s", logs, RuleHangupDeadline)
	}
}

// TestHangupDuringTerminalStop: in non-interactive use, a SIGHUP while
// the send of a SIGTSTP is held keeps wb from stopping itself once the
// abort frees the send. A stopped wb would have nobody to continue it.
func TestHangupDuringTerminalStop(t *testing.T) {
	h, aborts := heldHarness(t, TTYs{})
	h.start()
	h.sigs <- tty.TerminalStop
	h.waitHeld(t, "signal SIGNAL_TSTP")
	h.sigs <- tty.Hangup
	code := h.wait(t)
	if code != ExitFailure || aborts.Load() != 1 {
		t.Fatalf("exit status %d, %d aborts; want 255 and 1", code, aborts.Load())
	}
	if i := h.e.index("stop-self", ""); i >= 0 {
		t.Errorf("wb stopped itself after SIGHUP: %v", h.e.all())
	}
	if !strings.Contains(h.lastLine(), RuleHangupDeadline) {
		t.Errorf("last line %q doesn't name %s", h.lastLine(), RuleHangupDeadline)
	}
}

// TestHangupWaitExitWaiting: an exit frame that waits when the wait
// runs out wins over it.
func TestHangupWaitExitWaiting(t *testing.T) {
	h := newHarness(t, allTTYs)
	h.cfg.defaults()
	r := newRelay(h.cfg)
	// The stream's goroutine holds the frame it read until the loop
	// takes it, as a buffer of one does here.
	r.frames = make(chan received, 1)
	r.frames <- received{frame: exitCode(129)}
	if e := r.onGaveUp(); e.code != 129 || e.fail != nil {
		t.Errorf("exit status %d, failure %v; want 129 and none", e.code, e.fail)
	}
	if !r.hungUp {
		t.Error("the relay may still write to the terminal")
	}
}

// TestNoAbort: Run refuses a stream without an Abort, fail closed,
// before it reads a frame.
func TestNoAbort(t *testing.T) {
	h := newHarness(t, TTYs{})
	h.cfg.Abort = nil
	h.start()
	if code := h.wait(t); code != ExitFailure || !strings.Contains(h.lastLine(), RuleNoAbort) {
		t.Errorf("exit status %d, last line %q", code, h.lastLine())
	}
	select {
	case <-h.stream.closed:
	default:
		t.Error("the stream wasn't closed")
	}
	if !strings.Contains(h.logs.String(), "rule="+RuleNoAbort) {
		t.Errorf("log %q doesn't name the rule", h.logs.String())
	}
}

// TestHangupWaitEnded: a stream that ends within the wait ends wb as
// before, and the wait never aborts the call.
func TestHangupWaitEnded(t *testing.T) {
	h := newHarness(t, allTTYs)
	h.cfg.HangupWait = shortHangupWait
	aborts := h.abortOnce(func() {})
	h.start()
	h.sigs <- tty.Hangup
	if got := kind(h.stream.next(t)); got != "hangup" {
		t.Fatalf("frame %q, want hangup", got)
	}
	h.stream.serve(exitCode(129))
	if code := h.wait(t); code != 129 {
		t.Errorf("exit status %d, want 129", code)
	}
	time.Sleep(2 * shortHangupWait)
	if n := aborts.Load(); n != 0 {
		t.Errorf("%d aborts after the stream ended", n)
	}
}

// TestHangupWaitValue: wb waits longer than wb-hostd's ending deadline,
// so a session that ends at its deadline still reaches wb.
func TestHangupWaitValue(t *testing.T) {
	if endingWait != sessions.EndingWait {
		t.Errorf("endingWait %s, wb-hostd's EndingWait %s", endingWait, sessions.EndingWait)
	}
	if hangupWait <= sessions.EndingWait || hangupMargin <= 0 {
		t.Errorf("hangupWait %s isn't past EndingWait %s", hangupWait, sessions.EndingWait)
	}
	var c Config
	c.defaults()
	if c.HangupWait != hangupWait {
		t.Errorf("default HangupWait %s, want %s", c.HangupWait, hangupWait)
	}
}
