package hostservice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/sessions"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/projectuser"
)

// sessionEnd is how a session ended: the agent's exit, a Wraith Box
// failure, or both, when the report was accepted and its WIP result
// ends the session as a failure.
type sessionEnd struct {
	exit    *terminalv1.Exit
	failure *shells.Failure
	// wip is the WIP result to record, empty without an accepted report.
	wip string
	// acked: the report was accepted, so the guest gets its ack once the
	// end is recorded.
	acked bool
	lost  bool
}

// rule is the rule of the end: the failure's, or session-end.
func (e sessionEnd) rule() string {
	if e.failure != nil {
		return e.failure.Rule
	}
	return sessions.RuleEnd
}

// run sends the opened message, starts the session in the guest, relays
// it to its end, and records the end.
func (s *SessionServer) run(ctx context.Context, stream hostdv1.SessionService_SessionServer, r *sessionRun) {
	generation, name := r.sh.Generation(), projectuser.UserName(r.user.UID)
	attrs := append([]slog.Attr{
		slog.String("rule", ruleSessionOpen), slog.String("decision", "open"),
		slog.String("session_id", r.sh.ID), slog.String("project", r.project.ID), slog.String("slot", string(r.slot)),
		slog.Uint64("generation", generation), slog.String("user", name), slog.String("agent", r.open.GetAgent()),
	}, peerAttrs(ctx)...)
	s.logger().LogAttrs(ctx, slog.LevelInfo, "session open", attrs...)
	opened := &hostdv1.SessionOpened{
		SessionId: r.sh.ID, ProjectName: r.project.Name, GuestUser: name, Vm: string(r.slot),
		// No session returns its work until M4.7b (#703) builds the
		// return path, and wb says so before the relay.
		ReturnsWork:  false,
		FirstSession: s.firstSession(ctx, r),
	}
	if err := stream.Send(&hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Opened{Opened: opened}}); err != nil {
		// wb went before the session started: nothing ran.
		s.end(ctx, stream, r, nil, sessionEnd{failure: &shells.Failure{Rule: sessions.RuleHangup, Message: "wb went before the session started."}})
		return
	}
	// The guest stream outlives wb's, so a closed wb ends the session by
	// a hangup and never by a cancel (S06-09-session-lifecycle, "Closing
	// the terminal ends the session").
	guestCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	guest, down, err := openBounded(s.OpenWait, cancel, func() (guestv1.GuestService_SessionClient, <-chan struct{}, error) {
		return s.Links.OpenSession(guestCtx, r.slot, generation)
	})
	if err != nil {
		f := &shells.Failure{Rule: sessions.RuleRefused, Detail: err.Error(), Message: fmt.Sprintf(
			"wb-hostd couldn't open the session's stream to wb-guestd in the %s VM. Try again.", r.slot)}
		s.logger().LogAttrs(ctx, slog.LevelWarn, "session stream not opened", slog.String("rule", f.Rule), slog.String("decision", "fail"),
			slog.String("session_id", r.sh.ID), slog.String("slot", string(r.slot)), slog.String("detail", f.Detail))
		s.end(ctx, stream, r, nil, sessionEnd{failure: f})
		return
	}
	// An error of the send shows up as the guest stream's end.
	_ = guest.Send(&guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: &guestv1.SessionStart{
		SessionId: r.sh.ID, User: name, Agent: r.open.GetAgent(), Args: r.open.GetArgs(), Setup: r.open.GetSetup(),
		AgentEnv: demoAgentEnv(),
	}}})
	// The guest sends no message when the agent has started, so the
	// session is running from the start's send.
	s.move(ctx, r, state.SessionRunning, vm.SessionRunning)
	relay := &sessions.Relay{
		ID: r.sh.ID, Slot: r.slot, ProjectID: r.project.ID, Generation: generation,
		Client: stream, ClientDone: ctx.Done(), Guest: guest, Cancel: cancel, Down: down,
		Checker:  shells.NewChecker(r.open.GetSetup()),
		OnEnding: func() { s.move(ctx, r, state.SessionEnding, vm.SessionEnding) },
		Log:      s.logger(), After: s.After,
	}
	s.end(ctx, stream, r, relay, s.settle(ctx, r, relay.Run()))
}

// firstSession reports whether the project has no earlier session that
// reached the guest, for the login code warning wb prints at a
// project's first session (S14-04-commands-and-endpoints, "Warning").
// When state.db can't answer, it reports true: an extra warning is the
// safe side of an unknown.
func (s *SessionServer) firstSession(ctx context.Context, r *sessionRun) bool {
	var earlier bool
	err := s.Store.Projects(context.WithoutCancel(ctx), func(tx *state.ProjectTx) error {
		var err error
		earlier, err = tx.ReachedGuest(r.project.ID, r.sh.ID)
		return err
	})
	if err != nil {
		s.logger().LogAttrs(ctx, slog.LevelError, "session history not read", slog.String("rule", RuleInternal),
			slog.String("decision", "warn"), slog.String("session_id", r.sh.ID), slog.String("error", err.Error()))
		return true
	}
	return !earlier
}

// settle is the end of a relay's outcome. An accepted report's WIP
// result is checked against the push ledger, and a failed or unconfirmed
// push ends the session as a failure.
func (s *SessionServer) settle(ctx context.Context, r *sessionRun, out sessions.Outcome) sessionEnd {
	if out.Report == nil {
		return sessionEnd{failure: out.Failure, lost: out.Lost}
	}
	wip, fail := sessions.SettleWIP(ctx, s.ledger(), r.project.ID, r.sh.ID, out.Report)
	if fail != nil {
		s.logger().LogAttrs(ctx, slog.LevelWarn, "session failed", slog.String("rule", fail.Rule), slog.String("decision", "fail"),
			slog.String("session_id", r.sh.ID), slog.String("wip", wip), slog.String("detail", fail.Detail))
	}
	if c := out.Report.Cleanup; c != nil {
		// The cleanup's result is logged only, until M4.11a reports it.
		s.logger().LogAttrs(ctx, slog.LevelInfo, "session cleanup", slog.String("rule", sessions.RuleEnd), slog.String("decision", "end"),
			slog.String("session_id", r.sh.ID), slog.Int("processes_left", c.ProcessesLeft))
	}
	return sessionEnd{exit: out.Report.Exit, failure: fail, wip: wip, acked: true}
}

// end records the session's end, tells wb, acknowledges an accepted
// report, and removes the session from the registry. The registry's End
// locks and kills the project user after the project's last session.
// sessions.AckWait bounds the ack, so the registry's end never waits on
// a guest that stopped reading.
func (s *SessionServer) end(ctx context.Context, stream hostdv1.SessionService_SessionServer, r *sessionRun, relay *sessions.Relay, e sessionEnd) {
	recorded := s.finish(ctx, r, r.sh.Generation(), e)
	ended := &hostdv1.SessionEnded{SessionId: r.sh.ID}
	if e.failure != nil {
		ended.End = &hostdv1.SessionEnded_Failure{Failure: e.failure.Frame().GetFailure()}
	} else {
		ended.End = &hostdv1.SessionEnded_Exit{Exit: e.exit}
	}
	// wb may be gone: the end is recorded either way.
	_ = stream.Send(&hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Ended{Ended: ended}})
	// The ack follows the record, so a report is never deleted in the
	// guest before the host holds it (S06-09-session-lifecycle, "Reports
	// kept in the guest"). Without the record, the guest keeps it.
	if e.acked && relay != nil && recorded {
		if err := relay.Ack(); err != nil {
			s.logger().LogAttrs(ctx, slog.LevelWarn, "session ack failed", slog.String("rule", sessions.RuleEnd),
				slog.String("decision", "ack"), slog.String("session_id", r.sh.ID), slog.String("error", err.Error()))
		}
	}
	r.sh.End(ctx, e.lost)
}

// finish moves the session's record to ended with the end's rule, and
// writes its audit record (S09-11-audit). A failed write of the record
// is logged: the session has ended in the guest either way. It reports
// whether the record was written.
func (s *SessionServer) finish(ctx context.Context, r *sessionRun, generation uint64, e sessionEnd) bool {
	end := state.SessionEnd{Ended: s.now(), WIPResult: e.wip}
	if e.failure != nil {
		end.FailureRule = e.failure.Rule
	}
	a := s.auditSession(r, r.user)
	a.WIP = e.wip
	switch st := e.exit.GetStatus().(type) {
	case *terminalv1.Exit_Code:
		code := int(st.Code)
		end.ExitCode, a.ExitCode = &code, &code
	case *terminalv1.Exit_Signal:
		signal := int(st.Signal)
		end.ExitSignal, a.Signal = &signal, &signal
	}
	err := s.Store.Projects(context.WithoutCancel(ctx), func(tx *state.ProjectTx) error { return tx.EndSession(r.sh.ID, end) })
	if err != nil {
		s.logger().LogAttrs(ctx, slog.LevelError, "session record not ended", slog.String("rule", RuleInternal),
			slog.String("decision", "fail"), slog.String("session_id", r.sh.ID), slog.String("error", err.Error()))
	}
	decision := "end"
	if e.failure != nil {
		decision = "fail"
	}
	s.logger().LogAttrs(ctx, slog.LevelInfo, "session ended", slog.String("rule", e.rule()), slog.String("decision", decision),
		slog.String("session_id", r.sh.ID), slog.String("project", r.project.ID), slog.String("slot", string(r.slot)))
	s.Audit.Record(audit.SessionEnded(string(r.slot), generation, decision, e.rule(), a))
	return err == nil
}

// move moves the session's record and its registry entry to a state.
// A record already past it, as at a hangup during the end, stays.
func (s *SessionServer) move(ctx context.Context, r *sessionRun, to string, entry vm.SessionState) {
	err := s.Store.Projects(context.WithoutCancel(ctx), func(tx *state.ProjectTx) error {
		return tx.MoveSession(r.sh.ID, to, r.sh.Generation())
	})
	if err != nil && !errors.Is(err, state.ErrSessionState) {
		s.logger().LogAttrs(ctx, slog.LevelError, "session record not moved", slog.String("rule", RuleInternal),
			slog.String("decision", "fail"), slog.String("session_id", r.sh.ID), slog.String("to", to), slog.String("error", err.Error()))
	}
	r.sh.SetState(entry)
}
