package guestd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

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
	// the report, or an ack for another session. It ends the stream, and
	// hangs the session up.
	RuleSessionOrder = "session-stream-order"
)

// The bounds of a session's start, the same as wb-hostd's
// (S04-08-records-and-bounds; SEC13-bounded-resources). The codec takes
// a start of up to SessionStartMaxRecvMsgSize, and a start of empty
// entries that size decodes to tens of MiB, so the counts come first.
const (
	MaxSessionArgs     = 4096
	MaxSessionArgBytes = 1 << 20
	MaxAgentEnv        = 8
)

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
// ABORTED and the failure's rule.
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
// unless the link dropped.
func (ss *sessionStream) Recv() (*guestv1.ShellRequest, error) {
	if first := ss.first; first != nil {
		ss.first = nil
		return first, nil
	}
	ss.startPump()
	select {
	case r := <-ss.frames:
		return r, nil
	case <-ss.ended:
		ss.mu.Lock()
		defer ss.mu.Unlock()
		return nil, ss.endErr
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
// dropped.
func (ss *sessionStream) pump() {
	ctx := ss.stream.Context()
	for {
		req, err := ss.stream.Recv()
		if err != nil {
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
			continue
		}
		select {
		case ss.frames <- &guestv1.ShellRequest{Msg: &guestv1.ShellRequest_Frame{Frame: req.GetFrame()}}:
		case <-ss.ran:
		case <-ctx.Done():
			ss.end(ctx.Err(), "")
			return
		}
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
// report, or with the status of what ended it.
func (ss *sessionStream) finish(ctx context.Context) error {
	close(ss.ran)
	ss.startPump()
	if err := ss.endStatus(ctx); err != nil {
		return err
	}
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
	}
}

// endStatus returns the status the call ends with when it doesn't wait
// for the ack: a message out of order, a failure, or no report sent.
// It returns nil when the report was sent and the stream is in order.
func (ss *sessionStream) endStatus(ctx context.Context) error {
	ss.mu.Lock()
	defer ss.mu.Unlock()
	switch {
	case ss.order != "":
		return withRule(codes.InvalidArgument, RuleSessionOrder)
	case ss.failure != "":
		return withRule(codes.Aborted, ss.failure)
	case ss.endErr != nil:
		return ss.endErr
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
