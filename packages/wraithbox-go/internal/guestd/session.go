package guestd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/procs"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
)

// The rules of the Session handler's own decisions
// (S06-08-projects-and-sessions, "The guest's side of a session"). The
// shell server's rules cover the rest of a start's checks and the
// helper's failures.
const (
	// RuleSessionStartBounds: a start with more than MaxSessionArgs
	// arguments, more than MaxSessionArgBytes of them, or more than
	// MaxAgentEnv agent_env entries. It is refused before anything else
	// of the start is read.
	RuleSessionStartBounds = "session-start-bounds"
	// RuleSessionOrder: a start after the first message, an ack before
	// the report, an ack for another session, or the end of the host's
	// side before the ack. It ends the stream, and hangs the session up.
	RuleSessionOrder = "session-stream-order"
	// RuleSessionAckTimeout: no ack came within AckWait of the report.
	// It ends the stream.
	RuleSessionAckTimeout = "session-ack-timeout"
	// RuleSessionFrameDropped: a frame from the host after the report,
	// or after the session's processes ended. It is dropped.
	RuleSessionFrameDropped = "session-frame-dropped"
)

// The bounds of a session's start, the same as wb-hostd's
// (S04-08-records-and-bounds; SEC13-bounded-resources). The handler
// checks them before it acts on the start. The codec has already decoded
// the start by then, so they bound the work after the decode, and the
// decode itself is bounded by recvCodec.
const (
	MaxSessionArgs     = 4096
	MaxSessionArgBytes = 1 << 20
	MaxAgentEnv        = 8
)

// AckWait bounds the wait for the host's ack after the report, as
// wb-hostd's own wait for the ack's send (S04-08-records-and-bounds;
// SEC13-bounded-resources).
const AckWait = 10 * time.Second

// Session runs an agent session as a project user on the terminal
// stream (S06-09-session-lifecycle; SEC08-proj-isolation;
// SEC12-least-privilege). The first request must hold the start. The
// handler checks its counts, and the shell server checks the rest and
// starts the agent through the session helper's agent form. Frames go
// both ways as for Shell, but the exit comes as the last SessionReport,
// and the stream ends at the host's ack of it.
//
// A refused start is INVALID_ARGUMENT for a request out of form, and
// FAILED_PRECONDITION otherwise, with the rule as the ErrorInfo reason,
// and starts nothing. A stream out of order ends with INVALID_ARGUMENT
// and RuleSessionOrder once the session's processes ended. A helper
// failure, which has no exit status to report, ends the stream with
// ABORTED and the failure's rule. No ack within AckWait of the report
// ends it with DEADLINE_EXCEEDED and RuleSessionAckTimeout.
func (s *service) Session(stream grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse]) error {
	ctx := stream.Context()
	req, err := stream.Recv()
	if err != nil {
		return err
	}
	start := req.GetStart()
	if detail := checkSessionCounts(start); detail != "" {
		s.log.LogAttrs(ctx, slog.LevelWarn, "session refused",
			slog.String("session_id", procs.Label(start.GetSessionId())), slog.String("detail", detail),
			slog.String("rule", RuleSessionStartBounds), slog.String("decision", "refuse"))
		return withRule(codes.InvalidArgument, RuleSessionStartBounds)
	}
	ss := newSessionStream(stream, start, s.log)
	ss.ackWait = AckWait
	if s.ackWait != 0 {
		ss.ackWait = s.ackWait
	}
	err = s.shells.Agent(ss, shell.AgentStart{Name: start.GetAgent(), Args: start.GetArgs(), Env: start.GetAgentEnv()})
	if err != nil {
		return refusalStatus(err)
	}
	return ss.finish(ctx)
}

// checkSessionCounts returns what puts start over its bounds, or "". A
// missing start has no entries: the shell server refuses it.
func checkSessionCounts(start *guestv1.SessionStart) string {
	args, env := start.GetArgs(), start.GetAgentEnv()
	if len(args) > MaxSessionArgs {
		return fmt.Sprintf("%d arguments, over %d", len(args), MaxSessionArgs)
	}
	if len(env) > MaxAgentEnv {
		return fmt.Sprintf("%d agent_env entries, over %d", len(env), MaxAgentEnv)
	}
	total := 0
	for _, a := range args {
		total += len(a)
	}
	if total > MaxSessionArgBytes {
		return fmt.Sprintf("%d bytes of arguments, over %d", total, MaxSessionArgBytes)
	}
	return ""
}

// sessionStream is the shell server's Stream on a Session call. The
// first Recv returns the start as a ShellStart. After it, one pump
// goroutine reads the call: it hands each frame to the shell's loop, one
// in flight, takes the ack, and ends the stream at a message out of
// order. Send passes output and stopped frames on, turns the exit into
// the report, and keeps a failure's rule for the call's status.
type sessionStream struct {
	stream grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse]
	log    *slog.Logger
	id     string
	// ackWait bounds the wait for the ack after the shell's loop ended.
	ackWait time.Duration
	// first is the start as the shell server reads it, nil once read.
	// Only the shell server's first Recv uses it.
	first *guestv1.ShellRequest

	pumpOnce sync.Once
	frames   chan *guestv1.ShellRequest
	// ran is closed once the shell's loop ended. The pump then drops
	// frames.
	ran chan struct{}
	// acked is closed at the ack of the report, and ended when the pump
	// ended for any other reason. Only one of them is closed.
	acked chan struct{}
	ended chan struct{}

	mu sync.Mutex
	// endErr is why the pump ended, set before ended is closed.
	endErr error
	// order is the stream's message out of order, "" for none.
	order string
	// failure is the rule of the helper's failure, "" for none.
	failure  string
	reported bool
	// dropped counts the frames dropped after the report or after the
	// shell's loop ended.
	dropped int
}

func newSessionStream(stream grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse],
	start *guestv1.SessionStart, log *slog.Logger,
) *sessionStream {
	first := &guestv1.ShellRequest{}
	if start != nil {
		first.Msg = &guestv1.ShellRequest_Start{Start: &guestv1.ShellStart{
			ShellId: start.GetSessionId(), User: start.GetUser(), Setup: start.GetSetup(),
		}}
	}
	return &sessionStream{
		stream: stream, log: log, id: start.GetSessionId(), first: first,
		frames: make(chan *guestv1.ShellRequest), ran: make(chan struct{}),
		acked: make(chan struct{}), ended: make(chan struct{}),
	}
}

func (ss *sessionStream) Context() context.Context { return ss.stream.Context() }

// Recv returns the start first, and then the frames the pump read. Once
// the pump ended, it returns why: the shell's loop hangs the session up
// unless the link dropped. After the ack, or once the call ended, it
// returns an error too, so the shell loop's reader never outlives the
// call (SEC13-bounded-resources).
func (ss *sessionStream) Recv() (*guestv1.ShellRequest, error) {
	if first := ss.first; first != nil {
		ss.first = nil
		return first, nil
	}
	ss.startPump()
	ctx := ss.stream.Context()
	select {
	case r := <-ss.frames:
		return r, nil
	case <-ss.ended:
		ss.mu.Lock()
		defer ss.mu.Unlock()
		return nil, ss.endErr
	case <-ss.acked:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Send sends output and stopped frames. The exit becomes the report,
// and a failure's rule is kept for the call's status: a session's stream
// carries neither frame (guest.proto, Session).
func (ss *sessionStream) Send(r *guestv1.ShellResponse) error {
	f := r.GetFrame()
	switch fr := f.GetFrame().(type) {
	case *terminalv1.ServerFrame_Exit:
		return ss.report(fr.Exit)
	case *terminalv1.ServerFrame_Failure:
		ss.mu.Lock()
		ss.failure = fr.Failure.GetRule()
		ss.mu.Unlock()
		return nil
	}
	return ss.stream.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Frame{Frame: f}})
}

// report sends the report of the agent's exit. Nothing is committed or
// pushed until M4.7b (#703), so its WIP result is always NONE. It holds
// no cleanup: the kill loop after a project's last session reports with
// #702. After a message out of order, no report is sent.
func (ss *sessionStream) report(exit *terminalv1.Exit) error {
	ss.mu.Lock()
	if ss.order != "" {
		ss.mu.Unlock()
		return nil
	}
	// Set before the send, so the pump takes an ack that comes at once.
	ss.reported = true
	ss.mu.Unlock()
	ss.log.LogAttrs(ss.stream.Context(), slog.LevelInfo, "session report sent",
		slog.String("session_id", procs.Label(ss.id)), slog.String("exit", exit.String()),
		slog.String("wip", guestv1.WipResult_WIP_RESULT_NONE.String()))
	return ss.stream.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Report{Report: &guestv1.SessionReport{
		SessionId: ss.id, Exit: exit, Wip: guestv1.WipResult_WIP_RESULT_NONE,
	}}})
}

func (ss *sessionStream) startPump() {
	ss.pumpOnce.Do(func() { go ss.pump() })
}

// pump reads the call until it fails, a message is out of order, or the
// ack comes. A frame waits until the shell's loop takes it, so one frame
// is in flight. Frames after the report, or after the loop ended, are
// dropped and counted. The end of the host's side before the ack is out
// of order: the host closes its side only after the ack.
func (ss *sessionStream) pump() {
	ctx := ss.stream.Context()
	for {
		req, err := ss.stream.Recv()
		switch {
		case errors.Is(err, io.EOF):
			ss.end(nil, "the host's side ended before the ack")
			return
		case err != nil:
			ss.end(err, "")
			return
		}
		switch m := req.GetMsg().(type) {
		case *guestv1.SessionRequest_Start:
			ss.end(nil, "a start after the first message")
			return
		case *guestv1.SessionRequest_Ack:
			ss.ack(m.Ack)
			return
		}
		if ss.isReported() {
			ss.drop(ctx)
			continue
		}
		select {
		case ss.frames <- &guestv1.ShellRequest{Msg: &guestv1.ShellRequest_Frame{Frame: req.GetFrame()}}:
		case <-ss.ran:
			ss.drop(ctx)
		case <-ctx.Done():
			ss.end(ctx.Err(), "")
			return
		}
	}
}

// drop counts a dropped frame, and logs the first with
// RuleSessionFrameDropped. finish logs the count.
func (ss *sessionStream) drop(ctx context.Context) {
	ss.mu.Lock()
	ss.dropped++
	first := ss.dropped == 1
	ss.mu.Unlock()
	if first {
		ss.log.LogAttrs(ctx, slog.LevelInfo, "session frame dropped",
			slog.String("session_id", procs.Label(ss.id)),
			slog.String("rule", RuleSessionFrameDropped), slog.String("decision", "drop"))
	}
}

// logDropped logs the count of dropped frames once, when there were any.
func (ss *sessionStream) logDropped(ctx context.Context) {
	ss.mu.Lock()
	n := ss.dropped
	ss.mu.Unlock()
	if n > 0 {
		ss.log.LogAttrs(ctx, slog.LevelInfo, "session frames dropped",
			slog.String("session_id", procs.Label(ss.id)), slog.Int("count", n),
			slog.String("rule", RuleSessionFrameDropped), slog.String("decision", "drop"))
	}
}

// ack takes the ack of the report, or ends the stream at an ack before
// the report or for another session.
func (ss *sessionStream) ack(a *guestv1.SessionAck) {
	switch {
	case !ss.isReported():
		ss.end(nil, "an ack before the report")
	case a.GetSessionId() != ss.id:
		ss.end(nil, "an ack for another session")
	default:
		close(ss.acked)
	}
}

func (ss *sessionStream) isReported() bool {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	return ss.reported
}

// end records why the pump ended, and closes ended. order names a
// message out of order, which it logs with RuleSessionOrder.
func (ss *sessionStream) end(err error, order string) {
	if order != "" {
		ss.log.LogAttrs(ss.stream.Context(), slog.LevelWarn, "session stream out of order",
			slog.String("session_id", procs.Label(ss.id)), slog.String("detail", order),
			slog.String("rule", RuleSessionOrder), slog.String("decision", "end-stream"))
		err = fmt.Errorf("%s: %s", RuleSessionOrder, order)
	}
	ss.mu.Lock()
	ss.endErr, ss.order = err, order
	ss.mu.Unlock()
	close(ss.ended)
}

// finish ends the call once the shell's loop ended: at the ack of the
// report, with the status of what ended it, or past ackWait with
// RuleSessionAckTimeout.
func (ss *sessionStream) finish(ctx context.Context) error {
	close(ss.ran)
	ss.startPump()
	defer ss.logDropped(ctx)
	if err := ss.endStatus(ctx); err != nil {
		return err
	}
	timer := time.NewTimer(ss.ackWait)
	defer timer.Stop()
	select {
	case <-ss.acked:
		ss.log.LogAttrs(ctx, slog.LevelInfo, "session report acknowledged",
			slog.String("session_id", procs.Label(ss.id)), slog.String("decision", "end"))
		return nil
	case <-ss.ended:
		if err := ss.endStatus(ctx); err != nil {
			return err
		}
		return status.Error(codes.Internal, "the session's stream ended without a status")
	case <-timer.C:
		ss.log.LogAttrs(ctx, slog.LevelWarn, "session report not acknowledged",
			slog.String("session_id", procs.Label(ss.id)), slog.Duration("wait", ss.ackWait),
			slog.String("rule", RuleSessionAckTimeout), slog.String("decision", "end-stream"))
		return withRule(codes.DeadlineExceeded, RuleSessionAckTimeout)
	}
}

// endStatus returns the status the call ends with when it doesn't wait
// for the ack: a failure, a message out of order, the call's own end, or
// no report sent. A failure comes first: it names what happened to the
// session's processes, also after a message out of order hung them up.
// It returns nil when the report was sent and the stream is in order.
func (ss *sessionStream) endStatus(ctx context.Context) error {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	switch {
	case ss.failure != "":
		return withRule(codes.Aborted, ss.failure)
	case ss.order != "":
		return withRule(codes.InvalidArgument, RuleSessionOrder)
	case ss.endErr != nil:
		if _, ok := status.FromError(ss.endErr); ok {
			return ss.endErr
		}
		return status.FromContextError(ss.endErr).Err()
	case !ss.reported:
		if err := ctx.Err(); err != nil {
			return status.FromContextError(err).Err()
		}
		return status.Error(codes.Internal, "the session ended without a report")
	}
	return nil
}

// refusalStatus maps a *shell.Refusal to its status: INVALID_ARGUMENT
// for a request out of form, and FAILED_PRECONDITION otherwise, with the
// rule as the ErrorInfo reason. Any other error is returned as it is.
func refusalStatus(err error) error {
	var r *shell.Refusal
	if !errors.As(err, &r) {
		return err
	}
	code := codes.FailedPrecondition
	if r.Invalid {
		code = codes.InvalidArgument
	}
	return withRule(code, r.Rule)
}
