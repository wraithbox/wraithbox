package hostservice

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/kills"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/sessions"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/startup"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/projectuser"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/termsetup"
)

// The rules of SessionService.
const (
	// RuleSessionOpenForm: the first message isn't an open, or holds a
	// project id, an agent, arguments, a terminal setup or an environment
	// out of the contract's form (S04-08-records-and-bounds).
	RuleSessionOpenForm = "session-open-form"
	// RuleSessionFlagUnavailable: the open asks for a flag this build
	// doesn't have yet. The refusal names when it arrives.
	RuleSessionFlagUnavailable = "session-flag-unavailable"
	// RuleSessionStartTimeout: the VM or its guest wasn't ready for the
	// session within the starting deadline (S06-09-session-lifecycle,
	// "Deadlines").
	RuleSessionStartTimeout = "session-start-timeout"
	// RuleSessionClientGone: wb's stream ended while the session waited
	// for its VM or guest, so the session didn't start.
	RuleSessionClientGone = "session-client-gone"
	// ruleSessionOpen: a session opened, for the log and the audit record.
	ruleSessionOpen = "session-open"
)

// The bounds of a session's open and start, as values in code
// (S04-08-records-and-bounds; SEC13-bounded-resources).
const (
	// MaxSessionArgs and MaxSessionArgBytes bound the agent's arguments:
	// their count, and their bytes in all.
	MaxSessionArgs     = 4096
	MaxSessionArgBytes = 1 << 20
	// MaxAgentEnv and MaxAgentEnvValue bound the variables wb-hostd adds
	// to the agent's environment (guest.proto, SessionStart.agent_env):
	// at most 8 names of the agent's list in agents, each with a value of
	// printable ASCII. No agent adds one yet, and M4.10a, which adds the
	// first, checks it against them.
	MaxAgentEnv      = 8
	MaxAgentEnvValue = 256
	// DefaultSessionStartWait is the starting deadline: from the
	// admission to the start in the guest (S06-09-session-lifecycle,
	// "Deadlines").
	DefaultSessionStartWait = 10 * time.Minute
)

// agents maps each agent command wb-hostd starts to the names of the
// variables it may add to the agent's environment. claude gets none
// until M4.10a adds its placeholder.
var agents = map[string][]string{"claude": nil}

// SessionLinks is the guest links as a session uses them.
// *guestconn.Links implements it.
type SessionLinks interface {
	admitLinks
	OpenSession(ctx context.Context, slot vm.Slot, generation uint64) (guestv1.GuestService_SessionClient, <-chan struct{}, error)
}

// SessionKills is the kill tracker as a session's admission uses it.
// *kills.Tracker implements it.
type SessionKills interface {
	CheckAdmission(slot vm.Slot, generation uint64) *kills.Refusal
}

// SessionServer serves wraithbox.hostd.v1.SessionService: the agent
// session of `wb claude` (S05-01-agent-commands;
// S06-09-session-lifecycle). Its sessions share the registry, and so the
// cap and the isolated VM, with ShellServer's debug shells.
type SessionServer struct {
	hostdv1.UnimplementedSessionServiceServer

	Store  ProjectStore
	VMs    ShellVMs
	Links  SessionLinks
	Shells *shells.Registry
	// Kills refuses a session in a VM run that has processes left
	// (S06-10-leftover-processes) before it is registered. Without it,
	// every session is refused.
	Kills SessionKills
	// Audit records each session's open and end, and each refusal. Every
	// session is refused without it (SEC10-audit).
	Audit ShellAudit
	// Ledger confirms a report's WIP push. nil takes sessions.NoPushes
	// until #693.
	Ledger sessions.PushLedger
	// Refusing is set in refusing mode, and every session is then refused
	// with its rule.
	Refusing *startup.Refusing
	// Log gets the decisions. nil takes slog.Default().
	Log *slog.Logger
	// StartWait is DefaultSessionStartWait and StartPoll DefaultStartPoll
	// when 0.
	StartWait time.Duration
	StartPoll time.Duration
	// OpenWait bounds the open of the guest stream. It is
	// guestlink.ShellOpenTimeout when 0.
	OpenWait time.Duration
	// After is time.After, Now time.Now and Rand crypto/rand when nil.
	After func(time.Duration) <-chan time.Time
	Now   func() time.Time
	Rand  io.Reader
}

var _ hostdv1.SessionServiceServer = (*SessionServer)(nil)

// sessionOpening is an open that passed its checks, with its project
// and VM.
type sessionOpening struct {
	open    *hostdv1.SessionOpen
	project state.Project
	slot    vm.Slot
}

// sessionRun is a session with a record in state.db.
type sessionRun struct {
	*sessionOpening
	sh   *shells.Shell
	user state.ProjectUser
}

// Session admits an agent session, starts it in the guest, and relays
// it until its report or its failure (S06-09-session-lifecycle). A
// refusal before the opened message is a status with the rule. After
// it, the end is a SessionEnded: the agent's exit, or a failure with its
// rule, for which wb exits with 255.
func (s *SessionServer) Session(stream hostdv1.SessionService_SessionServer) error {
	ctx := stream.Context()
	o, err := s.accept(ctx, stream)
	if err != nil {
		return s.refuseOpen(ctx, o, err)
	}
	r, err := s.begin(ctx, o)
	if err != nil {
		return s.refuseOpen(ctx, o, err)
	}
	// From here the session has a record, and every end moves it to
	// ended with its rule.
	if err := s.admitRun(ctx, stream, r); err != nil {
		return s.refuseStatus(ctx, err)
	}
	s.run(ctx, stream, r)
	return nil
}

// accept reads and checks the open, and finds its project and VM. o is
// nil when wb sent no open, and o.project is unset when the project
// isn't known.
func (s *SessionServer) accept(ctx context.Context, stream hostdv1.SessionService_SessionServer) (*sessionOpening, error) {
	if r := s.Refusing; r != nil {
		return nil, &projectRefusal{
			code: codes.FailedPrecondition, rule: r.Rule,
			msg: "wb-hostd is in refusing mode, and answers only wb status: " + r.Detail,
		}
	}
	open, err := readSessionOpen(stream)
	if err != nil {
		return nil, err
	}
	o := &sessionOpening{open: open}
	if err := checkFlags(open.GetFlags()); err != nil {
		return o, err
	}
	// No session opens unrecorded (SEC10-audit; S09-11-audit, "Free space
	// and failed writes").
	if s.Audit == nil {
		return o, &projectRefusal{code: codes.Internal, rule: RuleInternal, msg: "wb-hostd has no audit log"}
	}
	// No session opens unchecked for processes left
	// (S06-10-leftover-processes; SEC08-proj-isolation).
	if s.Kills == nil {
		return o, &projectRefusal{code: codes.Internal, rule: RuleInternal, msg: "wb-hostd has no kill tracker"}
	}
	if err := s.Audit.CanOpenSession(); err != nil {
		return o, err
	}
	if o.project, err = readProject(ctx, s.Store, open.GetProjectId()); err != nil {
		return o, err
	}
	o.slot, err = sessionSlot(o.project, open.GetFlags())
	return o, err
}

// readSessionOpen reads the first message and checks its form
// (SEC11-root-gains-nothing: wb-guestd checks it again).
func readSessionOpen(stream hostdv1.SessionService_SessionServer) (*hostdv1.SessionOpen, error) {
	req, err := stream.Recv()
	if err != nil {
		return nil, fmt.Errorf("read the open: %w", err)
	}
	open := req.GetOpen()
	if open == nil {
		return nil, openForm("the first message isn't an open")
	}
	if err := checkID(open.GetProjectId()); err != nil {
		return nil, openForm("the project id %q isn't %d lowercase hexadecimal characters", truncate(open.GetProjectId()), projectIDLen)
	}
	if _, ok := agents[open.GetAgent()]; !ok {
		return nil, openForm("the agent %q isn't one wb-hostd starts", truncate(open.GetAgent()))
	}
	if err := checkArgs(open.GetArgs()); err != nil {
		return nil, err
	}
	if !termsetup.ValidSize(open.GetSetup()) {
		return nil, openForm("the terminal setup is missing, or its window size is outside 1 to 65535")
	}
	if !termsetup.ValidEnv(open.GetSetup().GetEnv()) {
		return nil, openForm("the environment holds a name other than %v, a name twice, or a value that isn't 1 to %d bytes of printable ASCII",
			termsetup.EnvNames, termsetup.MaxEnvValue)
	}
	return open, nil
}

// checkArgs bounds the agent's arguments: at most MaxSessionArgs, of
// MaxSessionArgBytes in all, with no NUL byte, which no argument of a
// process can hold.
func checkArgs(args [][]byte) error {
	if len(args) > MaxSessionArgs {
		return openForm("%d arguments, more than the %d a session takes", len(args), MaxSessionArgs)
	}
	total := 0
	for i, a := range args {
		total += len(a)
		if bytes.IndexByte(a, 0) >= 0 {
			return openForm("argument %d holds a NUL byte", i+1)
		}
	}
	if total > MaxSessionArgBytes {
		return openForm("the arguments hold %d bytes, more than the %d a session takes", total, MaxSessionArgBytes)
	}
	return nil
}

func openForm(format string, args ...any) *projectRefusal {
	return &projectRefusal{code: codes.InvalidArgument, rule: RuleSessionOpenForm, msg: fmt.Sprintf(format, args...)}
}

// checkFlags refuses the flags this build doesn't have yet, and names
// when each arrives.
func checkFlags(f *hostdv1.SessionFlags) error {
	switch {
	case f.GetLearn():
		return flagUnavailable("wb claude --learn arrives with learn mode in V1-M5.5. Run it without --learn.")
	case f.GetEphemeral():
		return flagUnavailable("wb claude --ephemeral arrives after V1. Run it without --ephemeral.")
	}
	return nil
}

func flagUnavailable(msg string) *projectRefusal {
	return &projectRefusal{code: codes.Unimplemented, rule: RuleSessionFlagUnavailable, msg: msg}
}

// sessionSlot is the VM of a session: its project's placement. --isolated
// on a project placed in the isolated VM changes nothing. On a project
// placed in the work VM it asks for a one-off isolated session, which
// arrives with M4.7b.
func sessionSlot(p state.Project, f *hostdv1.SessionFlags) (vm.Slot, error) {
	if f.GetIsolated() && p.Placement == state.PlacementWork {
		return "", flagUnavailable(fmt.Sprintf("wb claude --isolated for project %s, which is placed in the work VM, arrives with M4.7b (#703). "+
			"To run its sessions in the isolated VM, run wb project place isolated in the repository.", p.Name))
	}
	return slotOfPlacement(p.Placement)
}

// begin refuses a session in a VM run with processes left, registers
// it, and records it as starting. The kill check comes first, then the
// cap and the isolated VM in the registry (S06-07-slot-admission).
func (s *SessionServer) begin(ctx context.Context, o *sessionOpening) (*sessionRun, error) {
	// A VM run with processes left takes no new session
	// (S06-10-leftover-processes, "A result of processes left";
	// SEC08-proj-isolation). The guest links check it again after the
	// VM starts.
	if st := s.VMs.Status(o.slot); st.Phase == vm.PhaseRunning {
		if r := s.Kills.CheckAdmission(o.slot, st.Generation); r != nil {
			return nil, &projectRefusal{code: codes.FailedPrecondition, rule: r.Rule, msg: r.Message}
		}
	}
	sh, err := s.entries().register(ctx, o.slot, o.project, peerPID(ctx), o.open.GetSetup().GetInteractive())
	if err != nil {
		return nil, err
	}
	err = s.Store.Projects(ctx, func(tx *state.ProjectTx) error {
		return tx.InsertSession(state.Session{
			ID: sh.ID, ProjectID: o.project.ID, Slot: string(o.slot), State: state.SessionStarting,
			WBPID: sh.PID, Started: s.now(),
		})
	})
	if err != nil {
		sh.Release()
		return nil, err
	}
	return &sessionRun{sessionOpening: o, sh: sh}, nil
}

// admitRun waits until the VM can start the session, writes its open
// record, and unlocks its project user. A refusal ends the session as a
// failed start.
func (s *SessionServer) admitRun(ctx context.Context, stream hostdv1.SessionService_SessionServer, r *sessionRun) error {
	generation, u, err := s.admission(stream).admit(ctx, r.slot, r.project.ID)
	if err == nil {
		// The session starts only once its open record is written
		// (SEC10-audit).
		err = s.Audit.Write(ctx, audit.SessionOpened(string(r.slot), generation, ruleSessionOpen, s.auditSession(r, u), auditPeer(ctx)))
	}
	if err != nil {
		r.sh.Release()
		s.endStart(ctx, r, generation, err)
		return err
	}
	r.sh.Bind(generation, u)
	r.user = u
	// The unlock runs to its answer when wb goes, as a shell's does.
	if err := s.Links.UnlockUser(context.WithoutCancel(ctx), r.slot, generation, u); err != nil {
		// End locks and kills a user the guest may have unlocked
		// (S13-01-process-hardening, "Locked users").
		r.sh.End(ctx, false)
		s.endStart(ctx, r, generation, err)
		return err
	}
	return nil
}

// endStart records a failed start: the session's record goes to ended
// with the refusal's rule, and the audit log gets its end.
func (s *SessionServer) endStart(ctx context.Context, r *sessionRun, generation uint64, err error) {
	ref := refusalOf(err)
	s.finish(ctx, r, generation, sessionEnd{failure: &shells.Failure{Rule: ref.rule, Message: ref.msg}})
}

// admission is the session's admission. It sends wb a SessionWaiting
// each time the step it waits for changes.
func (s *SessionServer) admission(stream hostdv1.SessionService_SessionServer) *admission {
	last := ""
	return &admission{
		vms: s.VMs, links: s.Links, shells: s.Shells, wait: cmp.Or(s.StartWait, DefaultSessionStartWait), poll: s.StartPoll, after: s.after,
		command: "wb claude", noun: "session", timeoutRule: RuleSessionStartTimeout, goneRule: RuleSessionClientGone,
		onWait: func(w *waiting) {
			if w.rule == last {
				return
			}
			last = w.rule
			// A failed send shows up as the stream's context ending.
			_ = stream.Send(&hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Waiting{Waiting: &hostdv1.SessionWaiting{
				Rule: w.rule, Message: w.msg,
			}}})
		},
	}
}

// entries registers the session in the registry shells share.
func (s *SessionServer) entries() entries {
	return entries{store: s.Store, reg: s.Shells, now: s.now, rand: s.rand(), command: "wb claude"}
}

// auditSession is the session as its audit records hold it.
func (s *SessionServer) auditSession(r *sessionRun, u state.ProjectUser) audit.Session {
	a := audit.Session{ID: r.sh.ID, ProjectID: r.project.ID, Interactive: r.sh.Interactive, Agent: r.open.GetAgent()}
	if u.UID != 0 {
		a.User = projectuser.UserName(u.UID)
	}
	return a
}

// refuseOpen records and logs a session refused before it had a record,
// and returns its status (SEC10-audit).
func (s *SessionServer) refuseOpen(ctx context.Context, o *sessionOpening, err error) error {
	if s.Audit != nil && s.Refusing == nil {
		ref := refusalOf(err)
		a := audit.Session{}
		if o != nil {
			a.ProjectID, a.Agent = o.open.GetProjectId(), o.open.GetAgent()
		}
		s.Audit.Record(audit.SessionRefused(ref.rule, a, auditPeer(ctx)))
	}
	return s.refuseStatus(ctx, err)
}

// refuseStatus logs a refused session with its rule and the calling wb,
// and returns its status.
func (s *SessionServer) refuseStatus(ctx context.Context, err error) error {
	r := refusalOf(err)
	attrs := append([]slog.Attr{
		slog.String("rule", r.rule), slog.String("decision", "refuse"),
		slog.String("method", "Session"), slog.String("reason", r.msg),
	}, peerAttrs(ctx)...)
	s.logger().LogAttrs(ctx, slog.LevelWarn, "session refused", attrs...)
	return r.status()
}

func (s *SessionServer) ledger() sessions.PushLedger {
	if s.Ledger == nil {
		return sessions.NoPushes{}
	}
	return s.Ledger
}

func (s *SessionServer) logger() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

func (s *SessionServer) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *SessionServer) rand() io.Reader {
	if s.Rand == nil {
		return rand.Reader
	}
	return s.Rand
}

func (s *SessionServer) after(d time.Duration) <-chan time.Time {
	if s.After == nil {
		return time.After(d)
	}
	return s.After(d)
}
