package guestd

// DEMO SHORTCUT, branch demo/2026-12-07 only, never to be merged.
//
// GuestService.Session isn't served on main yet. This adapts a Session
// stream onto shell.Server.Agent, which already runs an agent through
// the session helper's agent form. It sends no SessionReport: the demo's
// sessions return no work.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
)

func (s *service) Session(stream grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse]) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	st := first.GetStart()
	if st == nil {
		return withRule(codes.InvalidArgument, shell.RuleStartInvalid)
	}
	a := shell.AgentStart{Name: st.GetAgent(), Args: st.GetArgs(), Env: st.GetAgentEnv()}
	ad := &demoSessionStream{log: s.log, s: stream, id: st.GetSessionId(), first: &guestv1.ShellRequest{Msg: &guestv1.ShellRequest_Start{Start: &guestv1.ShellStart{
		ShellId: st.GetSessionId(), User: st.GetUser(), Setup: st.GetSetup(),
	}}}}
	err = s.shells.Agent(ad, a)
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

type demoSessionStream struct {
	s     grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse]
	first *guestv1.ShellRequest
	id    string
	log   *slog.Logger
}

func (d *demoSessionStream) Context() context.Context { return d.s.Context() }

// Send passes frames on, except the end: a session ends with a
// SessionReport holding the exit, not an exit frame. A failure frame is
// dropped, and the host sees the stream close without a report.
func (d *demoSessionStream) Send(r *guestv1.ShellResponse) error {
	f := r.GetFrame()
	if e := f.GetExit(); e != nil {
		return d.s.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Report{Report: &guestv1.SessionReport{
			SessionId: d.id, Exit: e, Wip: guestv1.WipResult_WIP_RESULT_NONE,
		}}})
	}
	if f.GetFailure() != nil {
		return nil
	}
	return d.s.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Frame{Frame: f}})
}

func (d *demoSessionStream) Recv() (*guestv1.ShellRequest, error) {
	if f := d.first; f != nil {
		d.first = nil
		return f, nil
	}
	for {
		m, err := d.s.Recv()
		if err != nil {
			return nil, err
		}
		d.log.Info("demo session recv", "kind", fmt.Sprintf("%T", m.GetMsg()), "frame", fmt.Sprintf("%T", m.GetFrame().GetFrame()))
		if fr := m.GetFrame(); fr != nil {
			return &guestv1.ShellRequest{Msg: &guestv1.ShellRequest_Frame{Frame: fr}}, nil
		}
		if m.GetAck() != nil {
			return nil, io.EOF
		}
	}
}
