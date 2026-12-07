package relay

import (
	"fmt"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/tty"
)

// maxQueuedSignals is the most signals that wait for the loop. A
// signal past it is dropped and logged, so watchSignals never blocks.
const maxQueuedSignals = 16

// watchSignals reads Signals for the loop until the relay ends. It
// starts the hangup wait itself on the first SIGHUP, and not the loop:
// the loop can be held in a Send that wb-hostd never takes, when a guest
// that stopped reading holds wb-hostd in a send to it (#859). A held
// loop would never read the SIGHUP, and the wait would never start
// (S05-02-exit-status-and-signals, "Hangup"; SEC13-bounded-resources).
//
// Every other signal goes to the loop through signals, which never
// blocks, so a SIGHUP never waits behind a signal the loop didn't take.
func (r *relay) watchSignals() {
	sigs := r.cfg.Signals
	for {
		select {
		case s, ok := <-sigs:
			if !ok {
				sigs = nil
				continue
			}
			r.watched(s)
		case <-r.done:
			return
		}
	}
}

func (r *relay) watched(s tty.Signal) {
	if s == tty.Hangup {
		r.startHangupWait()
		return
	}
	select {
	case r.signals <- s:
	default:
		r.log.Info("relay: signal dropped, the loop is behind", "signal", s.String(), "queued", maxQueuedSignals, "rule", RuleSignalDropped)
	}
}

// startHangupWait starts the hangup wait and tells the loop of the
// SIGHUP, once. It starts nothing after the relay ended.
// It logs after it let go of timerMu, so a log write that blocks holds
// neither the timer nor finish.
func (r *relay) startHangupWait() {
	if !r.armHangupWait() {
		return
	}
	r.log.Info("relay: SIGHUP, waiting for the last frame", "wait", r.cfg.HangupWait.String())
}

// armHangupWait starts the timer and closes hangupSig, under timerMu.
// It reports whether it did.
func (r *relay) armHangupWait() bool {
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	if r.ended || r.hangupTimer != nil {
		return false
	}
	r.hangupTimer = time.AfterFunc(r.cfg.HangupWait, r.giveUp)
	close(r.hangupSig)
	return true
}

// stopHangupWait stops the hangup wait, if it runs, and keeps a later
// one from starting or giving up. It reports whether the wait already
// gave up, in which case its abort runs or ran. finish calls it.
func (r *relay) stopHangupWait() bool {
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	r.ended = true
	if r.hangupTimer != nil {
		r.hangupTimer.Stop()
	}
	return r.fired
}

// giveUp runs on the hangup timer's goroutine when the wait ran out. It
// closes gaveUp, which the loop reads, then aborts the call, which frees
// a Send or Recv held on it, then closes aborted, which finish waits
// for. gaveUp is closed first, so the loop reads the stream's error as
// wb's own abort. The loop decides and logs. Stop can't hold back a
// timer that already fired, so a giveUp that runs after the relay ended
// does nothing: Run returned, and the call is no longer its to abort.
func (r *relay) giveUp() {
	if !r.fire() {
		return
	}
	close(r.gaveUp)
	r.cfg.Abort()
	close(r.aborted)
}

// fire marks the wait as given up, under timerMu, unless the relay
// ended. It reports whether it did.
func (r *relay) fire() bool {
	r.timerMu.Lock()
	defer r.timerMu.Unlock()
	if r.ended {
		return false
	}
	r.fired = true
	return true
}

// gaveUpWaiting reports whether the hangup wait ran out.
func (r *relay) gaveUpWaiting() bool {
	select {
	case <-r.gaveUp:
		return true
	default:
		return false
	}
}

// catchHangup handles a SIGHUP that watchSignals passed on, if one is
// waiting.
func (r *relay) catchHangup() {
	select {
	case <-r.hangupSigC:
		r.hangupSigC = nil
		r.hangup()
	default:
	}
}

// onGaveUp ends the relay when the hangup wait ran out. A frame that
// already waits is read first, so a last frame that came in time wins
// over the wait.
func (r *relay) onGaveUp() end {
	r.hungUp = true
	select {
	case rc := <-r.frames:
		if e, done := r.onFrame(rc); done {
			return e
		}
	default:
	}
	return r.hangupEnd(nil)
}

// hangupEnd is the end after the hangup wait ran out: 255, with nothing
// more to a terminal. cause is the stream's error after the abort, which
// may be a failure of wb-hostd's own, and is logged with the rule.
func (r *relay) hangupEnd(cause error) end {
	r.hungUp = true
	attrs := []any{"wait", r.cfg.HangupWait.String(), "rule", RuleHangupDeadline}
	if cause != nil {
		attrs = append(attrs, "stream_err", cause.Error())
	}
	r.log.Error("relay: no last frame in time after SIGHUP, the call to wb-hostd aborted", attrs...)
	msg := fmt.Sprintf("the program didn't end within %s of SIGHUP, so wb closed its connection to wb-hostd", r.cfg.HangupWait)
	return end{code: ExitFailure, fail: &failure{rule: RuleHangupDeadline, message: msg}}
}
