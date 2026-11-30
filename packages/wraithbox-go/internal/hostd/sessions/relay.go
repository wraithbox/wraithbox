package sessions

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
)

// EndingWait is how long the relay waits for the report after it had
// wb-guestd hang up the session: the deadline of ending, which holds the
// hangup delay, the WIP commit and the push watchdog
// (S06-09-session-lifecycle, "Deadlines"). Past it, the relay cancels the
// stream.
const EndingWait = 7 * time.Minute

// AckWait bounds the ack's send. A guest that stopped reading holds the
// send on flow control, so past AckWait the relay cancels the stream
// (SEC13-bounded-resources), and the session's end goes on without the
// ack. The guest sends its kept report again after a reconnect.
const AckWait = 10 * time.Second

// The rules of the relay's log lines that aren't ends.
const (
	// RuleHangup: wb's stream ended, or wb sent a hangup, so wb-guestd
	// was told to hang up the session (S06-09-session-lifecycle,
	// "Closing the terminal ends the session").
	RuleHangup = "session-hangup"
	// RuleClientFrame: wb sent a message that isn't a frame after the
	// open. The relay takes it as a hangup.
	RuleClientFrame = "session-client-frame"
)

// Client is wb's side of a session: SessionService.Session's server
// stream after the opened message.
type Client interface {
	Send(*hostdv1.SessionResponse) error
	Recv() (*hostdv1.SessionRequest, error)
}

// Guest is wb-guestd's side of a session: GuestService.Session's client
// stream after the start.
type Guest interface {
	Send(*guestv1.SessionRequest) error
	Recv() (*guestv1.SessionResponse, error)
	CloseSend() error
}

// Relay joins one session's wb stream and guest stream, one frame in
// flight each way, as shells.Relay does (SEC13-bounded-resources). It
// sends wb the frames only. The server sends the end once Run returned.
type Relay struct {
	ID         string
	Slot       vm.Slot
	ProjectID  string
	Generation uint64
	Client     Client
	Guest      Guest
	// Cancel ends the guest stream. The relay calls it past EndingWait,
	// and when the guest sends too many messages after a failure. The
	// caller calls it after Run, once it sent the ack.
	Cancel context.CancelFunc
	// Down is closed when the link the guest stream runs on drops.
	Down <-chan struct{}
	// ClientDone is closed when wb's stream ends: its context's Done. The
	// loop takes it as a hangup, as readClient can be held in a send to a
	// guest that stopped reading and never see wb go
	// (S06-09-session-lifecycle, "Closing the terminal ends the session").
	ClientDone <-chan struct{}
	Checker    *shells.Checker
	// OnEnding is called once, when the relay has wb-guestd hang up the
	// session: the session is ending.
	OnEnding func()
	Log      *slog.Logger
	// After is time.After; tests set a fake.
	After func(time.Duration) <-chan time.Time

	// sendMu orders the sends on the guest stream: the client's frames,
	// the hangup and the ack.
	sendMu sync.Mutex
}

// Outcome is how a session ended in the relay: an accepted report, or a
// failure.
type Outcome struct {
	// Report is the accepted report, nil on a failure.
	Report *Report
	// Failure is the Wraith Box failure that ended the session, nil with
	// a report.
	Failure *shells.Failure
	// Lost: the link dropped under the session.
	Lost bool
}

type guestRecv struct {
	resp *guestv1.SessionResponse
	err  error
}

type relay struct {
	*Relay
	attrs []slog.Attr

	hangupOnce sync.Once
	hungUp     chan struct{}
	done       chan struct{}
	// Only the loop's goroutine uses these.
	clientGone bool
	got        bool
}

// loopState is the loop's own: the failure once one ended the session,
// the end of the wait for the report, and the count of the guest's
// messages after the failure.
type loopState struct {
	fail      *shells.Failure
	deadline  <-chan time.Time
	afterFail int
}

// Run relays until the guest sent its report, its stream closed, or
// EndingWait after the hangup passed. It returns how the session ended.
func (r *Relay) Run() Outcome {
	if r.After == nil {
		r.After = time.After
	}
	rl := &relay{
		Relay: r, hungUp: make(chan struct{}), done: make(chan struct{}),
		attrs: []slog.Attr{
			slog.String("session_id", r.ID), slog.String("project", r.ProjectID),
			slog.String("slot", string(r.Slot)), slog.Uint64("generation", r.Generation),
		},
	}
	defer close(rl.done)
	frames := rl.readGuest()
	go rl.readClient()
	return rl.loop(frames)
}

// Ack sends wb-guestd the ack of the session's report, after the server
// recorded the end (S06-09-session-lifecycle, "Reports kept in the
// guest"), and closes the send side. Past AckWait it cancels the stream,
// which ends a send held by a guest that stopped reading, and returns an
// error.
func (r *Relay) Ack() error {
	after := r.After
	if after == nil {
		after = time.After
	}
	sent := make(chan error, 1)
	go func() {
		r.sendMu.Lock()
		defer r.sendMu.Unlock()
		if err := r.Guest.Send(&guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Ack{Ack: &guestv1.SessionAck{SessionId: r.ID}}}); err != nil {
			sent <- err
			return
		}
		sent <- r.Guest.CloseSend()
	}()
	select {
	case err := <-sent:
		return err
	case <-after(AckWait):
		r.Cancel()
		return fmt.Errorf("the ack wasn't sent within %s, so the stream was cancelled", AckWait)
	}
}

func (rl *relay) loop(frames <-chan guestRecv) Outcome {
	var st loopState
	hungUp, clientDone := rl.hungUp, rl.ClientDone
	for {
		select {
		case res := <-frames:
			if res.err != nil {
				return rl.streamEnd(res.err, &st)
			}
			if out, done := rl.received(res.resp, &st); done {
				return out
			}
		case <-hungUp:
			hungUp = nil
			if st.deadline == nil {
				st.deadline = rl.After(EndingWait)
			}
		case <-clientDone:
			clientDone = nil
			rl.hangup(RuleHangup, "wb's stream ended")
		case <-st.deadline:
			return rl.timeout(&st)
		}
	}
}

// received handles one guest message. It reports whether the session
// ends now, and how.
func (rl *relay) received(resp *guestv1.SessionResponse, st *loopState) (Outcome, bool) {
	rl.got = true
	if st.fail != nil {
		return rl.afterFail(resp, st)
	}
	switch msg := resp.GetMsg().(type) {
	case *guestv1.SessionResponse_Frame:
		if f := rl.frame(msg.Frame); f != nil {
			rl.fail(f, st)
		}
		return Outcome{}, false
	case *guestv1.SessionResponse_Report:
		report, f := CheckReport(msg.Report, rl.ID)
		if f != nil {
			rl.logEnd(slog.LevelWarn, "session failed", f.Rule, "fail", f.Detail)
			return Outcome{Failure: f}, true
		}
		rl.logEnd(slog.LevelInfo, "session report", RuleEnd, "end", "")
		return Outcome{Report: report}, true
	}
	rl.fail(&shells.Failure{Rule: RuleFrame, Message: frameMessage, Detail: "a message of no known kind"}, st)
	return Outcome{}, false
}

const frameMessage = "wb-guestd sent a frame out of the session stream's bounds, so the session ended as a failure."

// frame checks one guest frame and passes it to wb. It returns the
// failure the frame ends the session with. An exit or a failure frame is
// out of bounds here: the session's end comes in the report.
func (rl *relay) frame(f *terminalv1.ServerFrame) *shells.Failure {
	switch f.GetFrame().(type) {
	case *terminalv1.ServerFrame_Exit, *terminalv1.ServerFrame_Failure:
		return &shells.Failure{Rule: RuleFrame, Message: frameMessage, Detail: "an exit or failure frame on a session's stream"}
	}
	out, fail := rl.Checker.Check(f)
	switch {
	case fail != nil:
		// Exits and failures are refused above, so the checker's only
		// failure here is a frame out of bounds.
		return &shells.Failure{Rule: RuleFrame, Message: frameMessage, Detail: fail.Detail}
	case out == nil:
		if rl.Checker.Repeats() == 1 {
			rl.Log.LogAttrs(context.Background(), slog.LevelWarn, "guest stopped frame dropped", rl.with(
				slog.String("rule", shells.RuleStoppedRepeat), slog.String("decision", "drop"))...)
		}
		return nil
	}
	rl.toClient(out)
	return nil
}

// fail records the failure that ends the session, and has wb-guestd hang
// it up, so it commits and pushes WIP and reports. The relay reads on
// until the report, the stream's close or the deadline, and the failure
// stays the session's end.
func (rl *relay) fail(f *shells.Failure, st *loopState) {
	st.fail = f
	rl.logEnd(slog.LevelWarn, "session failed", f.Rule, "fail", f.Detail)
	rl.hangup(f.Rule, "the session failed")
}

// afterFail handles a guest message after the failure. A report ends the
// relay, and isn't taken. A frame is dropped. Past shells.MaxAfterLast
// of them, the relay cancels the stream (SEC13-bounded-resources).
func (rl *relay) afterFail(resp *guestv1.SessionResponse, st *loopState) (Outcome, bool) {
	if resp.GetReport() != nil {
		rl.logEnd(slog.LevelWarn, "session report after a failure dropped", st.fail.Rule, "drop", "")
		return Outcome{Failure: st.fail}, true
	}
	st.afterFail++
	if st.afterFail > shells.MaxAfterLast {
		rl.logEnd(slog.LevelWarn, "session stream cancelled", RuleFrame, "cancel",
			fmt.Sprintf("more than %d guest frames after the failure", shells.MaxAfterLast))
		rl.Cancel()
		return Outcome{Failure: st.fail}, true
	}
	return Outcome{}, false
}

// streamEnd ends the session whose guest stream closed or failed before
// the report: lost when the link dropped, refused before the guest's
// first message, and closed otherwise.
func (rl *relay) streamEnd(err error, st *loopState) Outcome {
	lost := rl.isLost(err)
	f := st.fail
	switch {
	case f != nil:
		// The failure stays the session's end, lost or not.
	case lost:
		f = &shells.Failure{Rule: RuleLinkLost, Detail: err.Error(), Message: fmt.Sprintf(
			"the link to wb-guestd in the %s VM dropped, so the session ended as a failure. %s", rl.Slot, keptInGuest)}
	case !rl.got:
		// The guest's reason is guest text: the log gets it escaped and
		// cut, and wb never sees it.
		f = &shells.Failure{Rule: RuleRefused, Detail: "guest status " + shells.LogText(status.Convert(err).Message()), Message: fmt.Sprintf(
			"wb-guestd in the %s VM refused the session. The wb-hostd log has its reason.", rl.Slot)}
	default:
		f = &shells.Failure{Rule: RuleClosed, Detail: shells.LogText(err.Error()), Message: fmt.Sprintf(
			"wb-guestd in the %s VM ended the session's stream without a report. %s", rl.Slot, keptInGuest)}
	}
	rl.logEnd(slog.LevelWarn, "session failed", f.Rule, "fail", f.Detail)
	return Outcome{Failure: f, Lost: lost}
}

// isLost reports whether the link dropped under the guest stream. A
// failure in transport waits shells.LostWait for the link to show it.
func (rl *relay) isLost(err error) bool {
	select {
	case <-rl.Down:
		return true
	default:
	}
	if c := status.Code(err); c != codes.Unavailable && c != codes.Canceled {
		return false
	}
	select {
	case <-rl.Down:
		return true
	case <-rl.After(shells.LostWait):
		return false
	}
}

// timeout cancels a guest stream that sent no report within EndingWait
// of the hangup.
func (rl *relay) timeout(st *loopState) Outcome {
	rl.logEnd(slog.LevelWarn, "session stream cancelled", RuleEndingTimeout, "cancel", fmt.Sprintf("no report within %s", EndingWait))
	rl.Cancel()
	if st.fail != nil {
		return Outcome{Failure: st.fail}
	}
	return Outcome{Failure: &shells.Failure{Rule: RuleEndingTimeout, Message: fmt.Sprintf(
		"wb-guestd sent no report within %s of the session's hangup, so wb-hostd ended it as a failure. %s", EndingWait, keptInGuest)}}
}

// toClient sends a frame to wb. Once a send failed, wb is gone, and the
// relay reads the guest on to the end.
func (rl *relay) toClient(f *terminalv1.ServerFrame) {
	if rl.clientGone {
		return
	}
	if err := rl.Client.Send(&hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Frame{Frame: f}}); err != nil {
		rl.clientGone = true
	}
}

// readGuest reads the guest stream, one message in flight, until it
// fails or the relay is done.
func (rl *relay) readGuest() <-chan guestRecv {
	ch := make(chan guestRecv)
	go func() {
		for {
			resp, err := rl.Guest.Recv()
			select {
			case ch <- guestRecv{resp, err}:
			case <-rl.done:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return ch
}

// readClient passes wb's frames to the guest. When wb's stream ends for
// any reason, or wb sends a hangup (its SIGHUP) or a message that isn't
// a frame, it has the guest hang up the session (S06-09-session-lifecycle,
// "Closing the terminal ends the session"). That is the only way a
// closed wb ends a session: no keepalive or idle timeout applies.
func (rl *relay) readClient() {
	for {
		req, err := rl.Client.Recv()
		if err != nil {
			rl.hangup(RuleHangup, "wb's stream ended: "+err.Error())
			return
		}
		f := req.GetFrame()
		switch {
		case f == nil:
			rl.hangup(RuleClientFrame, "wb sent a message that isn't a frame")
			return
		case f.GetHangup() != nil:
			rl.hangup(RuleHangup, "wb sent a hangup")
			return
		case f.GetResume() != nil || f.GetSignal() == terminalv1.Signal_SIGNAL_CONT:
			rl.Checker.Resumed()
		}
		if !rl.toGuest(&guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Frame{Frame: f}}) {
			rl.hangup(RuleHangup, "a send to wb-guestd failed")
			return
		}
	}
}

var hangupFrame = &terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Hangup{Hangup: &terminalv1.Hangup{}}}

// hangup sends wb-guestd a hangup, once, unless the relay is done, and
// calls OnEnding. The send runs on its own, as it can wait on flow
// control, and the loop starts the ending deadline.
func (rl *relay) hangup(rule, reason string) {
	select {
	case <-rl.done:
		return
	default:
	}
	rl.hangupOnce.Do(func() {
		rl.Log.LogAttrs(context.Background(), slog.LevelInfo, "session hangup", rl.with(
			slog.String("rule", rule), slog.String("decision", "hangup"), slog.String("reason", reason))...)
		if rl.OnEnding != nil {
			rl.OnEnding()
		}
		close(rl.hungUp)
		go rl.toGuest(&guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Frame{Frame: hangupFrame}})
	})
}

// toGuest sends a message to the guest, one at a time, and reports
// whether it was sent.
func (rl *relay) toGuest(req *guestv1.SessionRequest) bool {
	rl.sendMu.Lock()
	defer rl.sendMu.Unlock()
	return rl.Guest.Send(req) == nil
}

func (rl *relay) logEnd(level slog.Level, msg, rule, decision, detail string) {
	attrs := rl.with(slog.String("rule", rule), slog.String("decision", decision))
	if detail != "" {
		attrs = append(attrs, slog.String("detail", detail))
	}
	rl.Log.LogAttrs(context.Background(), level, msg, attrs...)
}

func (rl *relay) with(attrs ...slog.Attr) []slog.Attr {
	return append(append([]slog.Attr(nil), rl.attrs...), attrs...)
}
