//go:build unix

package hostservice_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/guestconn"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/hostservice"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/kills"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/sessions"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/projectuser"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/sessionid"
)

// sessionGuest is wb-guestd's Session: it records the start and writes
// "ready". An input is echoed and ends the agent with exit code 0, and
// a hangup ends it by signal 1. Then it sends report's report, once
// hold is closed, and records the ack.
type sessionGuest struct {
	guestv1.UnimplementedGuestServiceServer
	starts chan *guestv1.SessionStart
	acks   chan string
	hold   chan struct{}
	report func(id string, exit *terminalv1.Exit) *guestv1.SessionReport
}

func (g *sessionGuest) Session(stream guestv1.GuestService_SessionServer) error {
	req, err := stream.Recv()
	if err != nil {
		return err
	}
	id := req.GetStart().GetSessionId()
	g.starts <- req.GetStart()
	if err := sendSessionOutput(stream, []byte("ready")); err != nil {
		return err
	}
	for {
		req, err := stream.Recv()
		if err != nil {
			return err
		}
		var exit *terminalv1.Exit
		switch f := req.GetFrame(); {
		case req.GetAck() != nil:
			g.acks <- req.GetAck().GetSessionId()
			continue
		case f.GetHangup() != nil:
			exit = &terminalv1.Exit{Status: &terminalv1.Exit_Signal{Signal: 1}}
		case f.GetInput() != nil:
			if err := sendSessionOutput(stream, f.GetInput()); err != nil {
				return err
			}
			exit = &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 0}}
		default:
			continue
		}
		<-g.hold
		if err := stream.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Report{Report: g.report(id, exit)}}); err != nil {
			return err
		}
	}
}

func sendSessionOutput(stream guestv1.GuestService_SessionServer, data []byte) error {
	return stream.Send(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Frame{Frame: &terminalv1.ServerFrame{
		Frame: &terminalv1.ServerFrame_Output{Output: &terminalv1.Output{Stream: terminalv1.Stream_STREAM_STDOUT, Data: data}},
	}}})
}

// sessionLinks are shellLinks with OpenSession, which opens a stream to
// sessionGuest.
type sessionLinks struct {
	*shellLinks
}

func (l sessionLinks) OpenSession(ctx context.Context, _ vm.Slot, _ uint64) (guestv1.GuestService_SessionClient, <-chan struct{}, error) {
	stream, err := l.guest.Session(ctx)
	return stream, make(chan struct{}), err
}

type sessionFixture struct {
	c         hostdv1.SessionServiceClient
	pf        *projectFixture
	links     *shellLinks
	reg       *shells.Registry
	killer    *recKiller
	audit     *audittest.Recorder
	logs      *syncBuffer
	guest     *sessionGuest
	projectID string
}

// newSessions is a SessionServer on a temporary state.db with one
// project placed in the work VM, a running work VM, and sessionGuest
// behind the links, which sends a report of no WIP and no cleanup.
func newSessions(t *testing.T, edit func(*hostservice.SessionServer)) *sessionFixture {
	t.Helper()
	return newSessionsPlaced(t, hostdv1.Placement_PLACEMENT_WORK, edit)
}

func newSessionsPlaced(t *testing.T, placement hostdv1.Placement, edit func(*hostservice.SessionServer)) *sessionFixture {
	t.Helper()
	pf := newProjects(t, nil)
	p := pf.register(t, "/r/a/.git", urls(urlA), placement).GetProject()
	hold := make(chan struct{})
	close(hold)
	guest := &sessionGuest{
		starts: make(chan *guestv1.SessionStart, 4), acks: make(chan string, 4), hold: hold,
		report: func(id string, exit *terminalv1.Exit) *guestv1.SessionReport {
			return &guestv1.SessionReport{SessionId: id, Exit: exit, Wip: guestv1.WipResult_WIP_RESULT_NONE}
		},
	}
	links := &shellLinks{guest: guestv1.NewGuestServiceClient(dialBuf(t, func(srv *grpc.Server) {
		guestv1.RegisterGuestServiceServer(srv, guest)
	}))}
	killer := &recKiller{}
	reg := shells.NewRegistry(killer, nil)
	t.Cleanup(reg.Close)
	logs, rec := &syncBuffer{}, &audittest.Recorder{}
	s := &hostservice.SessionServer{
		Store: pf.db, VMs: &fakeVMs{status: vm.Status{Phase: vm.PhaseRunning, Generation: 5}},
		Links: sessionLinks{links}, Shells: reg, Kills: noneLeft{}, Audit: rec, Log: slog.New(slog.NewJSONHandler(logs, nil)),
	}
	if edit != nil {
		edit(s)
	}
	c := hostdv1.NewSessionServiceClient(dialBuf(t, func(srv *grpc.Server) { hostdv1.RegisterSessionServiceServer(srv, s) }))
	return &sessionFixture{c: c, pf: pf, links: links, reg: reg, killer: killer, audit: rec, logs: logs, guest: guest, projectID: p.GetId()}
}

func (f *sessionFixture) openMsg() *hostdv1.SessionOpen {
	return &hostdv1.SessionOpen{ProjectId: f.projectID, Agent: "claude", Args: [][]byte{[]byte("-p"), []byte("hi")}, Setup: pipedSetup()}
}

func sessionReq(open *hostdv1.SessionOpen) *hostdv1.SessionRequest {
	return &hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Open{Open: open}}
}

// open opens a session and returns the stream and its first answer,
// or the refusal.
func (f *sessionFixture) open(ctx context.Context, t *testing.T, req *hostdv1.SessionRequest) (hostdv1.SessionService_SessionClient, *hostdv1.SessionResponse, error) {
	t.Helper()
	stream, err := f.c.Session(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(req); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	resp, err := stream.Recv()
	return stream, resp, err
}

// started opens a session, and reads its opened message and the guest's
// first output.
func (f *sessionFixture) started(ctx context.Context, t *testing.T) (hostdv1.SessionService_SessionClient, string) {
	t.Helper()
	stream, resp, err := f.open(ctx, t, sessionReq(f.openMsg()))
	if err != nil {
		t.Fatal(err)
	}
	opened := resp.GetOpened()
	if !sessionid.Valid(opened.GetSessionId()) || opened.GetProjectName() != "foo" || opened.GetVm() != "work" ||
		opened.GetGuestUser() != projectuser.UserName(shellUID) {
		t.Fatalf("opened = %+v", resp)
	}
	start := <-f.guest.starts
	if start.GetSessionId() != opened.GetSessionId() || start.GetAgent() != "claude" || len(start.GetArgs()) != 2 ||
		start.GetUser() != projectuser.UserName(shellUID) {
		t.Fatalf("start = %+v", start)
	}
	if got := string(recvSession(t, stream).GetFrame().GetOutput().GetData()); got != "ready" {
		t.Fatalf("first output = %q", got)
	}
	return stream, opened.GetSessionId()
}

func recvSession(t *testing.T, stream hostdv1.SessionService_SessionClient) *hostdv1.SessionResponse {
	t.Helper()
	resp, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	return resp
}

func sendClientFrame(t *testing.T, stream hostdv1.SessionService_SessionClient, f *terminalv1.ClientFrame) {
	t.Helper()
	if err := stream.Send(&hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: f}}); err != nil {
		t.Fatal(err)
	}
}

var (
	inputHi = &terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("hi")}}
	hangup  = &terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Hangup{Hangup: &terminalv1.Hangup{}}}
)

// row reads the session's record.
func (f *sessionFixture) row(t *testing.T, id string) state.Session {
	t.Helper()
	var row state.Session
	err := f.pf.db.Projects(t.Context(), func(tx *state.ProjectTx) error {
		var ok bool
		var err error
		row, ok, err = tx.Session(id)
		if err == nil && !ok {
			err = errors.New("no session " + id)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// summary is a record's state, generation, exit, WIP result and
// failure rule, as in "ended 5 code=0 wip=none rule=".
func summary(row state.Session) string {
	exit := "-"
	switch {
	case row.ExitCode != nil:
		exit = fmt.Sprintf("code=%d", *row.ExitCode)
	case row.ExitSignal != nil:
		exit = fmt.Sprintf("signal=%d", *row.ExitSignal)
	}
	return fmt.Sprintf("%s %d %s wip=%s rule=%s", row.State, row.Generation, exit, row.WIPResult, row.FailureRule)
}

// wantRow checks the session's record against its summary.
func (f *sessionFixture) wantRow(t *testing.T, step, id, want string) {
	t.Helper()
	if got := summary(f.row(t, id)); got != want {
		t.Fatalf("%s: record %q, want %q", step, got, want)
	}
}

// waitRow waits until the session's record is in the state.
func (f *sessionFixture) waitRow(t *testing.T, id, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		row := f.row(t, id)
		if row.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s is %s, want %s", id, row.State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// wantEnded reads the session's end and the stream's close, and returns
// the end.
func wantEnded(t *testing.T, stream hostdv1.SessionService_SessionClient, id string) *hostdv1.SessionEnded {
	t.Helper()
	ended := recvSession(t, stream).GetEnded()
	if ended.GetSessionId() != id {
		t.Fatalf("ended = %+v", ended)
	}
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("after the end: %v, want io.EOF", err)
	}
	return ended
}

// TestSessionOpenToEnded (C09 "Session lifecycle") runs a session from
// its open to its end: starting while the data mount is pending, with
// a SessionWaiting to wb, running once the guest starts it, and ended
// by the report, with the record checked at each step, the report
// acknowledged after it, the user killed after the last session, and
// both audit records.
func TestSessionOpenToEnded(t *testing.T) {
	f := newSessions(t, func(s *hostservice.SessionServer) { s.StartPoll = 5 * time.Millisecond })
	f.links.mu.Lock()
	f.links.sessionErr = &guestconn.SessionRefusal{Rule: guestconn.RuleSessionMountPending, Message: "the data mount is pending."}
	f.links.mu.Unlock()
	stream, resp, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
	if err != nil {
		t.Fatal(err)
	}
	if w := resp.GetWaiting(); w.GetRule() != guestconn.RuleSessionMountPending {
		t.Fatalf("first answer = %+v, want a wait for the mount", resp)
	}
	live := f.reg.Sessions(vm.SlotWork)
	if len(live) != 1 {
		t.Fatalf("registry = %+v", live)
	}
	f.wantRow(t, "waiting", live[0].ID, "starting 0 - wip= rule=")
	f.links.mu.Lock()
	f.links.sessionErr = nil
	f.links.mu.Unlock()
	if recvSession(t, stream).GetOpened().GetSessionId() != live[0].ID {
		t.Fatal("opened another session")
	}
	<-f.guest.starts
	recvSession(t, stream)
	id := live[0].ID
	f.wantRow(t, "running", id, "running 5 - wip= rule=")
	sendClientFrame(t, stream, inputHi)
	if got := string(recvSession(t, stream).GetFrame().GetOutput().GetData()); got != "hi" {
		t.Fatalf("echo = %q", got)
	}
	if e := wantEnded(t, stream, id).GetExit(); e == nil || e.GetCode() != 0 {
		t.Fatalf("end = %v, want exit 0", e)
	}
	f.wantRow(t, "ended", id, "ended 5 code=0 wip=none rule=")
	if ack := <-f.guest.acks; ack != id {
		t.Fatalf("ack of %q", ack)
	}
	f.wantKilled(t)
	f.wantRecords(t, "session open", "session end")
	if end := f.audit.Find("session end")[0].Fields(); end.Rule != sessions.RuleEnd || end.Session.Agent != "claude" || end.Session.WIP != state.WIPNone {
		t.Errorf("end record: rule %s, session %+v", end.Rule, end.Session)
	}
}

// wantKilled closes the registry once the handler has ended, and
// checks the project user was killed once.
func (f *sessionFixture) wantKilled(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(f.reg.Sessions(vm.SlotWork)) != 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	f.reg.Close()
	if got := f.kills(); len(got) != 1 {
		t.Fatalf("kills = %v, want one", got)
	}
}

func (f *sessionFixture) kills() []string {
	f.killer.mu.Lock()
	defer f.killer.mu.Unlock()
	return append([]string(nil), f.killer.kills...)
}

// wantRecords checks the audit records' messages, in order.
func (f *sessionFixture) wantRecords(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(f.audit.Messages()) < len(want) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := f.audit.Messages(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("records = %q, want %q", got, want)
	}
}

// TestSessionClientClose (C09 "Session lifecycle"): a hangup frame from
// wb, or wb's closed stream, has the guest hang up the session. The
// record goes to ending, and to ended by the report.
func TestSessionClientClose(t *testing.T) {
	for _, tc := range []struct {
		name  string
		close func(hostdv1.SessionService_SessionClient, context.CancelFunc)
	}{
		{"hangup frame", func(s hostdv1.SessionService_SessionClient, _ context.CancelFunc) {
			_ = s.Send(&hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: hangup}})
		}},
		{"closed stream", func(_ hostdv1.SessionService_SessionClient, cancel context.CancelFunc) { cancel() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessions(t, nil)
			hold := make(chan struct{})
			f.guest.hold = hold
			// release runs as a cleanup too, before the servers' Stop
			// cleanups, so a t.Fatal before the release can't leave the
			// guest's handler waiting on hold while Stop waits for it.
			release := sync.OnceFunc(func() { close(hold) })
			t.Cleanup(release)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stream, id := f.started(ctx, t)
			tc.close(stream, cancel)
			f.waitRow(t, id, state.SessionEnding)
			if got := f.reg.Sessions(vm.SlotWork); len(got) != 1 || got[0].State != vm.SessionEnding {
				t.Fatalf("registry = %+v", got)
			}
			release()
			f.waitRow(t, id, state.SessionEnded)
			f.wantRow(t, "ended", id, "ended 5 signal=1 wip=none rule=")
			if !strings.Contains(f.logs.String(), `"rule":"session-hangup"`) {
				t.Fatalf("log = %s", f.logs.String())
			}
			f.wantKilled(t)
		})
	}
}

// TestSessionReportFailures (C09 "Session lifecycle"): a report with an
// exit status out of range, or a WIP push that receive-pack didn't
// accept, ends the session as a failure with its rule, so wb exits with
// 255. The record keeps the rule, and an accepted report its exit.
func TestSessionReportFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		exit  *terminalv1.Exit
		wip   guestv1.WipResult
		rule  string
		row   string
		acked bool
	}{
		{"exit code 256", &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 256}}, guestv1.WipResult_WIP_RESULT_NONE, sessions.RuleExitStatus, "ended 5 - wip= rule=" + sessions.RuleExitStatus, false},
		{"signal 0", &terminalv1.Exit{Status: &terminalv1.Exit_Signal{Signal: 0}}, guestv1.WipResult_WIP_RESULT_NONE, sessions.RuleExitStatus, "ended 5 - wip= rule=" + sessions.RuleExitStatus, false},
		{"signal 65", &terminalv1.Exit{Status: &terminalv1.Exit_Signal{Signal: 65}}, guestv1.WipResult_WIP_RESULT_NONE, sessions.RuleExitStatus, "ended 5 - wip= rule=" + sessions.RuleExitStatus, false},
		{"push unconfirmed", &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 0}}, guestv1.WipResult_WIP_RESULT_PUSHED, sessions.RulePushUnconfirmed, "ended 5 code=0 wip=" + state.WIPPushFailed + " rule=" + sessions.RulePushUnconfirmed, true},
		{"push failed", &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 0}}, guestv1.WipResult_WIP_RESULT_PUSH_FAILED, sessions.RulePushFailed, "ended 5 code=0 wip=" + state.WIPPushFailed + " rule=" + sessions.RulePushFailed, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSessions(t, nil)
			f.guest.report = func(id string, _ *terminalv1.Exit) *guestv1.SessionReport {
				return &guestv1.SessionReport{SessionId: id, Exit: tc.exit, Wip: tc.wip}
			}
			stream, id := f.started(t.Context(), t)
			sendClientFrame(t, stream, inputHi)
			recvSession(t, stream)
			if fail := wantEnded(t, stream, id).GetFailure(); fail.GetRule() != tc.rule || fail.GetMessage() == "" {
				t.Fatalf("end failure = %+v, want rule %s", fail, tc.rule)
			}
			f.wantRow(t, "ended", id, tc.row)
			if tc.acked && <-f.guest.acks != id {
				t.Fatal("no ack of the accepted report")
			}
			f.wantKilled(t)
			if end := f.audit.Find("session fail"); len(end) != 1 || end[0].Fields().Rule != tc.rule || end[0].StatusID() != 2 {
				t.Fatalf("end records = %v", f.audit.Messages())
			}
		})
	}
}

// TestSessionParallel (C09 "Session lifecycle"): two sessions of one
// project run side by side, each with its own id and record, and the
// user is killed once, after the last.
func TestSessionParallel(t *testing.T) {
	f := newSessions(t, nil)
	a, idA := f.started(t.Context(), t)
	b, idB := f.started(t.Context(), t)
	if idA == idB {
		t.Fatalf("both sessions are %s", idA)
	}
	sendClientFrame(t, a, inputHi)
	recvSession(t, a)
	wantEnded(t, a, idA)
	if got := f.kills(); len(got) != 0 {
		t.Fatalf("killed with a session left: %v", got)
	}
	f.wantRow(t, "second session", idB, "running 5 - wip= rule=")
	sendClientFrame(t, b, inputHi)
	recvSession(t, b)
	wantEnded(t, b, idB)
	f.wantKilled(t)
}

// noneLeft is a kill tracker with no VM run left with processes.
type noneLeft struct{}

func (noneLeft) CheckAdmission(vm.Slot, uint64) *kills.Refusal { return nil }

type leftKills struct{}

func (leftKills) CheckAdmission(vm.Slot, uint64) *kills.Refusal {
	return &kills.Refusal{Rule: kills.RuleVMProcessesLeft, Message: "processes were left."}
}

// TestSessionRefused (C09 "Session lifecycle") feeds opens out of their
// form, past each bound, of an unknown project, with flags this build
// doesn't have, and in a VM run with processes left. Each is refused
// with its rule before anything is registered or unlocked, and audited
// as refused.
func TestSessionRefused(t *testing.T) {
	f := newSessions(t, nil)
	with := func(edit func(*hostdv1.SessionOpen)) *hostdv1.SessionRequest {
		o := f.openMsg()
		edit(o)
		return sessionReq(o)
	}
	form, flag := hostservice.RuleSessionOpenForm, hostservice.RuleSessionFlagUnavailable
	for _, tc := range []struct {
		name string
		req  *hostdv1.SessionRequest
		code codes.Code
		rule string
	}{
		{"frame first", &hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: inputHi}}, codes.InvalidArgument, form},
		{"empty", &hostdv1.SessionRequest{}, codes.InvalidArgument, form},
		{"project id short", with(func(o *hostdv1.SessionOpen) { o.ProjectId = "abc" }), codes.InvalidArgument, form},
		{"unknown agent", with(func(o *hostdv1.SessionOpen) { o.Agent = "sh" }), codes.InvalidArgument, form},
		{"4097 args", with(func(o *hostdv1.SessionOpen) { o.Args = make([][]byte, hostservice.MaxSessionArgs+1) }), codes.InvalidArgument, form},
		{"args over 1 MiB", with(func(o *hostdv1.SessionOpen) {
			o.Args = [][]byte{bytes.Repeat([]byte("a"), hostservice.MaxSessionArgBytes), []byte("b")}
		}), codes.InvalidArgument, form},
		{"NUL in an arg", with(func(o *hostdv1.SessionOpen) { o.Args = [][]byte{[]byte("a\x00b")} }), codes.InvalidArgument, form},
		{"setup missing", with(func(o *hostdv1.SessionOpen) { o.Setup = nil }), codes.InvalidArgument, form},
		{"env name", with(func(o *hostdv1.SessionOpen) {
			o.Setup = &terminalv1.Setup{Env: []*terminalv1.EnvVar{{Name: "PATH", Value: "/bin"}}}
		}), codes.InvalidArgument, form},
		{"unknown project", with(func(o *hostdv1.SessionOpen) { o.ProjectId = strings.Repeat("0", 32) }), codes.NotFound, hostservice.RuleProjectUnknown},
		{"--learn", with(func(o *hostdv1.SessionOpen) { o.Flags = &hostdv1.SessionFlags{Learn: true} }), codes.Unimplemented, flag},
		{"--ephemeral", with(func(o *hostdv1.SessionOpen) { o.Flags = &hostdv1.SessionFlags{Ephemeral: true} }), codes.Unimplemented, flag},
		{"--isolated of a work project", with(func(o *hostdv1.SessionOpen) { o.Flags = &hostdv1.SessionFlags{Isolated: true} }), codes.Unimplemented, flag},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := f.open(t.Context(), t, tc.req)
			wantRefused(t, tc.name, err, tc.code, tc.rule)
			refused := f.audit.Find("session refused")
			if len(refused) == 0 || refused[len(refused)-1].Fields().Rule != tc.rule {
				t.Fatalf("records = %v", f.audit.Messages())
			}
		})
	}
	if len(f.links.unlocked) != 0 || len(f.reg.Sessions(vm.SlotWork)) != 0 {
		t.Fatalf("unlocked %v, sessions %v", f.links.unlocked, f.reg.Sessions(vm.SlotWork))
	}
	if !strings.Contains(f.logs.String(), `"rule":"session-open-form"`) {
		t.Fatalf("log = %s", f.logs.String())
	}
}

// TestSessionFlagNamesArrival: each refused flag names when it arrives.
// --isolated on a work-placed project also names the command that
// places it in the isolated VM, not dropping the flag.
func TestSessionFlagNamesArrival(t *testing.T) {
	f := newSessions(t, nil)
	for flags, want := range map[*hostdv1.SessionFlags][]string{
		{Learn: true}:     {"V1-M5.5"},
		{Ephemeral: true}: {"after V1"},
		{Isolated: true}:  {"M4.7b (#703)", "wb project place isolated"},
	} {
		o := f.openMsg()
		o.Flags = flags
		_, _, err := f.open(t.Context(), t, sessionReq(o))
		msg := wantRefused(t, want[0], err, codes.Unimplemented, hostservice.RuleSessionFlagUnavailable)
		for _, w := range want {
			if !strings.Contains(msg, w) {
				t.Errorf("message %q doesn't name %q", msg, w)
			}
		}
		if strings.Contains(msg, "without --isolated") {
			t.Errorf("message %q advises dropping the flag", msg)
		}
	}
}

// TestSessionAdmissionRefused (C09 "Session lifecycle"): a session past
// the 64 sessions and shells of a VM, one in an isolated VM another
// project has, and one in a VM run with processes left are refused
// with their rules. A refusal after the record exists ends it as a
// failed start.
func TestSessionAdmissionRefused(t *testing.T) {
	t.Run("cap", func(t *testing.T) {
		f := newSessions(t, nil)
		for i := range shells.MaxPerVM {
			if _, err := f.reg.Register("other-"+string(rune('a'+i%26))+strings.Repeat("x", i/26), vm.SlotWork, "p", 1, false); err != nil {
				t.Fatal(err)
			}
		}
		_, _, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		wantRefused(t, "65th", err, codes.ResourceExhausted, shells.RuleSessionCap)
	})
	t.Run("isolated taken", func(t *testing.T) {
		f := newSessionsPlaced(t, hostdv1.Placement_PLACEMENT_ISOLATED, nil)
		if _, err := f.reg.Register("other", vm.SlotIsolated, strings.Repeat("e", 32), 1, false); err != nil {
			t.Fatal(err)
		}
		_, _, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		msg := wantRefused(t, "isolated taken", err, codes.FailedPrecondition, shells.RuleIsolatedTaken)
		if !strings.Contains(msg, "wb claude") {
			t.Fatalf("message = %s", msg)
		}
	})
	t.Run("processes left", func(t *testing.T) {
		f := newSessions(t, func(s *hostservice.SessionServer) { s.Kills = leftKills{} })
		_, _, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		wantRefused(t, "processes left", err, codes.FailedPrecondition, kills.RuleVMProcessesLeft)
		if len(f.reg.Sessions(vm.SlotWork)) != 0 {
			t.Fatal("registered")
		}
	})
	t.Run("no kill tracker", func(t *testing.T) {
		f := newSessions(t, func(s *hostservice.SessionServer) { s.Kills = nil })
		_, _, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		wantRefused(t, "no kill tracker", err, codes.Internal, hostservice.RuleInternal)
	})
	t.Run("failed start", func(t *testing.T) {
		f := newSessions(t, nil)
		f.links.sessionErr = &guestconn.SessionRefusal{Rule: guestconn.RuleMountRecord, Message: "the mount record failed."}
		_, _, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		wantRefused(t, "mount record", err, codes.FailedPrecondition, guestconn.RuleMountRecord)
		f.wantRecords(t, "session fail")
		id := f.audit.Find("session fail")[0].Fields().Session.ID
		f.wantRow(t, "failed start", id, "ended 0 - wip= rule="+guestconn.RuleMountRecord)
	})
}

// TestVMStopNamesSessions (C09 "Session lifecycle"): `wb vm stop` is
// refused with vm-live-sessions while a session runs, and the refusal
// names it, its state, and how it ends.
func TestVMStopNamesSessions(t *testing.T) {
	var reg *shells.Registry
	m := newManager(t, slog.New(slog.DiscardHandler), func(slot vm.Slot) []vm.Session { return reg.Sessions(slot) })
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	f := newSessions(t, func(s *hostservice.SessionServer) { s.VMs = m })
	reg = f.reg
	_, id := f.started(t.Context(), t)
	err := m.Stop(t.Context(), vm.SlotWork)
	r, ok := errors.AsType[*vm.Refusal](err)
	if !ok || r.Rule != vm.RuleLiveSessions {
		t.Fatalf("Stop = %v", err)
	}
	for _, want := range []string{id, "running", "close its terminal"} {
		if !strings.Contains(r.Message, want) {
			t.Errorf("refusal %q doesn't name %q", r.Message, want)
		}
	}
}

// TestPlaceRefusedWithSession: `wb project place` is refused with
// project-place-has-session while the project has a session that
// hasn't ended, and the refusal names it.
func TestPlaceRefusedWithSession(t *testing.T) {
	f := newSessions(t, nil)
	_, id := f.started(t.Context(), t)
	_, err := f.pf.c.PlaceProject(t.Context(), &hostdv1.PlaceProjectRequest{Id: f.projectID, Placement: hostdv1.Placement_PLACEMENT_WORK})
	if msg := wantRefused(t, "place", err, codes.FailedPrecondition, hostservice.RuleProjectPlaceHasSession); !strings.Contains(msg, id) {
		t.Fatalf("message = %s", msg)
	}
}

// TestSessionFirstSession (C09 "Session lifecycle"): the opened message
// of a project's first session sets first_session, for the login code
// warning (S14-04-commands-and-endpoints, "Warning"), and the next
// session's doesn't. An earlier start that failed before the guest
// doesn't count. returns_work is false in each, until M4.7b.
func TestSessionFirstSession(t *testing.T) {
	f := newSessions(t, nil)
	failed := "foo-20261021-1412-aaaa"
	err := f.pf.db.Projects(t.Context(), func(tx *state.ProjectTx) error {
		if err := tx.InsertSession(state.Session{ID: failed, ProjectID: f.projectID, Slot: "work", State: state.SessionStarting, Started: time.Now()}); err != nil {
			return err
		}
		return tx.EndSession(failed, state.SessionEnd{Ended: time.Now(), FailureRule: hostservice.RuleSessionStartTimeout})
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		stream, resp, err := f.open(t.Context(), t, sessionReq(f.openMsg()))
		if err != nil {
			t.Fatal(err)
		}
		o := resp.GetOpened()
		if o.GetFirstSession() != want || o.GetReturnsWork() {
			t.Fatalf("session %d: opened %+v, want first_session %t and no returns_work", i+1, o, want)
		}
		<-f.guest.starts
		recvSession(t, stream)
		sendClientFrame(t, stream, inputHi)
		recvSession(t, stream)
		wantEnded(t, stream, o.GetSessionId())
	}
}
