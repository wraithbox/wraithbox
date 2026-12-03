package relay

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/sessions"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/tty"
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
