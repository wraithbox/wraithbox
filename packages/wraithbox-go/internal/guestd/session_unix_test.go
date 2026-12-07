//go:build darwin || linux

package guestd_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/procs"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/users"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sessionproc"
)

const (
	testSessionID = "proj-20261030-1200-ab12"
	testUserName  = "wb-test"
)

// sessionUsers knows one project user, which is neither privileged nor
// locked.
type sessionUsers struct{ u users.User }

func (f sessionUsers) KnownByName(name string) (users.User, bool) { return f.u, name == f.u.Name }

func (sessionUsers) Privileged(context.Context, users.User) (bool, error) { return false, nil }

func (sessionUsers) Hold(_ users.User, start func()) error {
	start()
	return nil
}

// sessionEnv is a wb-guestd whose shell server runs this test executable
// as the helper, as the test's own user, with Claude Code's program
// under root.
type sessionEnv struct {
	client guestv1.GuestServiceClient
	log    *logBuffer
	home   string
	// mountChecks counts the shell server's data mount checks, which
	// come after the checks of the start's form.
	mountChecks atomic.Int32
}

func newSessionEnv(t *testing.T, root string, opts ...guestd.Option) *sessionEnv {
	t.Helper()
	if os.Getuid() == 0 {
		t.Skip("the session refuses root, and the tests run as the user")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e := &sessionEnv{log: &logBuffer{}, home: t.TempDir()}
	u := users.User{
		ProjectID: "p1", Name: testUserName, UID: uint32(os.Getuid()), GID: uint32(os.Getgid()), Home: e.home,
	}
	log := slog.New(slog.NewJSONHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	table := &procTable{}
	srv := guestd.NewServer("1.2.3", log, append([]guestd.Option{
		guestd.WithProcesses(procs.New(table, table, newInstantClock(), log)),
		guestd.WithShellConfig(func(c *shell.Config) {
			c.Users = sessionUsers{u: u}
			c.MountCheck = func(context.Context) string {
				e.mountChecks.Add(1)
				return ""
			}
			c.Helper = []string{exe, sessionHelperArg, root}
			c.ProgramCheck = shell.ProgramCheck{Root: root, Owner: uint32(os.Getuid())}
			c.Credential = func(users.User) *sessionproc.Cred { return nil }
			c.KillDelay = 500 * time.Millisecond
		}),
	}, opts...)...)
	e.client = dial(t, srv)
	t.Cleanup(func() { t.Logf("guestd log:\n%s", e.log) })
	return e
}

// agentStart is a start of Claude Code's program in the test program's
// mode.
func agentStart(mode string) *guestv1.SessionStart {
	return &guestv1.SessionStart{
		SessionId: testSessionID, User: testUserName, Agent: claude.Name,
		Args: [][]byte{[]byte(sessionProgramArg), []byte(mode)}, Setup: &terminalv1.Setup{},
	}
}

// open opens a Session and sends the start.
func (e *sessionEnv) open(t *testing.T, start *guestv1.SessionStart) guestv1.GuestService_SessionClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	stream, err := e.client.Session(ctx)
	if err != nil {
		t.Fatal(err)
	}
	send(t, stream, &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: start}})
	return stream
}

func send(t *testing.T, stream guestv1.GuestService_SessionClient, req *guestv1.SessionRequest) {
	t.Helper()
	if err := stream.Send(req); err != nil {
		t.Fatal(err)
	}
}

func frame(f *terminalv1.ClientFrame) *guestv1.SessionRequest {
	return &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Frame{Frame: f}}
}

func ack(id string) *guestv1.SessionRequest {
	return &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Ack{Ack: &guestv1.SessionAck{SessionId: id}}}
}

// sessionRun is what a Session sent until its report or its end.
type sessionRun struct {
	stdout strings.Builder
	report *guestv1.SessionReport
	err    error
	// outOfBounds counts exit and failure frames, which a session's
	// stream never carries.
	outOfBounds int
}

// readToReport reads the stream until the report or an error.
func readToReport(stream guestv1.GuestService_SessionClient) *sessionRun {
	r := &sessionRun{}
	for {
		resp, err := stream.Recv()
		if err != nil {
			r.err = err
			return r
		}
		if rep := resp.GetReport(); rep != nil {
			r.report = rep
			return r
		}
		f := resp.GetFrame()
		if f.GetExit() != nil || f.GetFailure() != nil {
			r.outOfBounds++
		}
		if o := f.GetOutput(); o.GetStream() == terminalv1.Stream_STREAM_STDOUT {
			r.stdout.Write(o.GetData())
		}
	}
}

// wantReport checks a report of the test session with exit code code
// and no WIP.
func wantReport(t *testing.T, r *sessionRun, code uint32) {
	t.Helper()
	if r.err != nil || r.report == nil {
		t.Fatalf("no report: %v", r.err)
	}
	rep := r.report
	if rep.GetSessionId() != testSessionID || rep.GetWip() != guestv1.WipResult_WIP_RESULT_NONE || rep.GetCleanup() != nil {
		t.Errorf("report %v, want session %s, WIP_RESULT_NONE and no cleanup", rep, testSessionID)
	}
	if c, ok := rep.GetExit().GetStatus().(*terminalv1.Exit_Code); !ok || c.Code != code {
		t.Errorf("report exit %v, want code %d", rep.GetExit(), code)
	}
	if r.outOfBounds != 0 {
		t.Errorf("%d exit or failure frames on the session's stream", r.outOfBounds)
	}
}

// wantEndsAtAck checks that the stream stays open after the report until
// the ack, and ends with OK at it.
func wantEndsAtAck(t *testing.T, stream guestv1.GuestService_SessionClient) {
	t.Helper()
	ended := make(chan error, 1)
	go func() {
		_, err := stream.Recv()
		ended <- err
	}()
	select {
	case err := <-ended:
		t.Fatalf("the stream ended before the ack: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	send(t, stream, ack(testSessionID))
	if err := <-ended; !errors.Is(err, io.EOF) {
		t.Fatalf("after the ack: %v, want the end of the stream", err)
	}
}

// TestSessionRuns: a start runs the agent's program as
// the project user in its home, the report holds its exit status and
// WIP_RESULT_NONE, and the stream ends at the ack.
func TestSessionRuns(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("info"))
	r := readToReport(stream)
	wantReport(t, r, 0)
	home, _ := filepath.EvalSymlinks(e.home)
	var cwd string
	for line := range strings.SplitSeq(r.stdout.String(), "\n") {
		if p, ok := strings.CutPrefix(line, "cwd="); ok {
			cwd, _ = filepath.EvalSymlinks(p)
		}
	}
	if cwd != home {
		t.Errorf("working directory %q, want the user's home %q", cwd, home)
	}
	wantEndsAtAck(t, stream)
	if !strings.Contains(e.log.String(), "session report acknowledged") {
		t.Error("the log has no ack")
	}
}

// TestSessionExitCode: the report holds the
// program's own exit code.
func TestSessionExitCode(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("exit:7"))
	r := readToReport(stream)
	wantReport(t, r, 7)
	if got := r.stdout.String(); got != "out before exit\n" {
		t.Errorf("stdout %q", got)
	}
	wantEndsAtAck(t, stream)
}

// TestSessionRelay: input frames reach the
// program, its output comes back in output frames, and stdin_closed
// closes its standard input.
func TestSessionRelay(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("cat"))
	send(t, stream, frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("hello ")}}))
	send(t, stream, frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("guest\n")}}))
	send(t, stream, frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_StdinClosed{StdinClosed: &terminalv1.StdinClosed{}}}))
	r := readToReport(stream)
	wantReport(t, r, 0)
	if got := r.stdout.String(); got != "hello guest\n" {
		t.Errorf("stdout %q, want the input back", got)
	}
	wantEndsAtAck(t, stream)
}

// wantOrderEnd checks that the stream ended with RuleSessionOrder, sent
// no report, and that the log has the rule.
func wantOrderEnd(t *testing.T, e *sessionEnv, r *sessionRun) {
	t.Helper()
	if r.report != nil {
		t.Fatalf("report %v after a message out of order", r.report)
	}
	st := status.Convert(r.err)
	if st.Code() != codes.InvalidArgument {
		t.Fatalf("stream ended with %v, want %s", r.err, codes.InvalidArgument)
	}
	wantErrorInfo(t, st, guestd.RuleSessionOrder)
	if !strings.Contains(e.log.String(), `"rule":"`+guestd.RuleSessionOrder+`"`) {
		t.Error("the log doesn't name the rule")
	}
}

// TestSessionOrder: a start after the first
// message, or an ack before the report, ends the stream with
// session-stream-order and hangs the session up, and no report comes.
func TestSessionOrder(t *testing.T) {
	cases := []struct {
		name string
		req  *guestv1.SessionRequest
	}{
		{"start again", &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: agentStart("cat")}}},
		{"empty start again", &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: &guestv1.SessionStart{}}}},
		{"ack before the report", ack(testSessionID)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newSessionEnv(t, agentRoot(t))
			stream := e.open(t, agentStart("cat"))
			send(t, stream, frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("before\n")}}))
			send(t, stream, c.req)
			wantOrderEnd(t, e, readToReport(stream))
			if !strings.Contains(e.log.String(), "shell hangup") {
				t.Error("the session wasn't hung up")
			}
		})
	}
}

// TestSessionAckOtherSession: an ack for another session ends the
// stream with session-stream-order.
func TestSessionAckOtherSession(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("exit:0"))
	wantReport(t, readToReport(stream), 0)
	send(t, stream, ack("proj-20261030-1200-cd34"))
	_, err := stream.Recv()
	wantOrderEnd(t, e, &sessionRun{err: err})
}

// TestSessionCloseBeforeAck: the end of the host's side after the report
// and before the ack ends the stream with session-stream-order.
func TestSessionCloseBeforeAck(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("exit:0"))
	wantReport(t, readToReport(stream), 0)
	if err := stream.CloseSend(); err != nil {
		t.Fatal(err)
	}
	_, err := stream.Recv()
	wantOrderEnd(t, e, &sessionRun{err: err})
}

// TestSessionAckTimeout: without an ack within the ack wait, the stream
// ends with session-ack-timeout.
func TestSessionAckTimeout(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t), guestd.WithAckWait(200*time.Millisecond))
	stream := e.open(t, agentStart("exit:0"))
	wantReport(t, readToReport(stream), 0)
	_, err := stream.Recv()
	st := status.Convert(err)
	if st.Code() != codes.DeadlineExceeded {
		t.Fatalf("stream ended with %v, want %s", err, codes.DeadlineExceeded)
	}
	wantErrorInfo(t, st, guestd.RuleSessionAckTimeout)
	if !strings.Contains(e.log.String(), `"rule":"`+guestd.RuleSessionAckTimeout+`"`) {
		t.Error("the log doesn't name the rule")
	}
}

// TestSessionFramesAfterReport: frames after the report are dropped, and
// the first and the count are logged with session-frame-dropped.
func TestSessionFramesAfterReport(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("exit:0"))
	wantReport(t, readToReport(stream), 0)
	for range 3 {
		send(t, stream, frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("late")}}))
	}
	wantEndsAtAck(t, stream)
	log := e.log.String()
	if !strings.Contains(log, `"msg":"session frame dropped"`) {
		t.Error("the first dropped frame isn't logged")
	}
	if !strings.Contains(log, `"count":3,"rule":"`+guestd.RuleSessionFrameDropped+`"`) {
		t.Errorf("the log has no count of 3 dropped frames with %s", guestd.RuleSessionFrameDropped)
	}
}

// TestSessionHelperGone: a helper that dies ends the stream with ABORTED
// and session-helper-gone, sends no report, and kills what is left of
// the session.
func TestSessionHelperGone(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	r := readToReport(e.open(t, agentStart("kill-helper")))
	if r.report != nil {
		t.Fatalf("report %v after the helper died", r.report)
	}
	st := status.Convert(r.err)
	if st.Code() != codes.Aborted {
		t.Fatalf("stream ended with %v, want %s", r.err, codes.Aborted)
	}
	wantErrorInfo(t, st, shell.RuleHelperGone)
	if r.outOfBounds != 0 {
		t.Errorf("%d exit or failure frames on the session's stream", r.outOfBounds)
	}
	if !strings.Contains(e.log.String(), `"decision":"kill"`) {
		t.Error("nothing killed")
	}
}

// loopGoroutines are the frames of the shell loop's goroutines that read
// the stream and write the program's input.
var loopGoroutines = []string{"shell.(*loop).recv(", "shell.(*loop).writeInput("}

// TestSessionAckedLeavesNoGoroutines: once a session ends at the ack,
// none of its shell loop's goroutines is left.
func TestSessionAckedLeavesNoGoroutines(t *testing.T) {
	e := newSessionEnv(t, agentRoot(t))
	stream := e.open(t, agentStart("exit:0"))
	wantReport(t, readToReport(stream), 0)
	wantEndsAtAck(t, stream)
	buf := make([]byte, 1<<20)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		stacks := string(buf[:runtime.Stack(buf, true)])
		left := ""
		for _, g := range loopGoroutines {
			if strings.Contains(stacks, g) {
				left = g
			}
		}
		if left == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutine %s left after the ack:\n%s", left, stacks)
		}
	}
}

// TestSessionStartBounds: a start with too
// many arguments, too many bytes of them, or too many agent_env entries
// is refused with session-start-bounds before anything of it is
// checked or started.
func TestSessionStartBounds(t *testing.T) {
	many := func(n, size int) [][]byte {
		out := make([][]byte, n)
		for i := range out {
			out[i] = make([]byte, size)
		}
		return out
	}
	env := make([]*guestv1.AgentEnv, guestd.MaxAgentEnv+1)
	for i := range env {
		env[i] = &guestv1.AgentEnv{}
	}
	cases := []struct {
		name  string
		start func(s *guestv1.SessionStart)
	}{
		{"args", func(s *guestv1.SessionStart) { s.Args = many(guestd.MaxSessionArgs+1, 0) }},
		{"arg bytes", func(s *guestv1.SessionStart) { s.Args = many(1, guestd.MaxSessionArgBytes+1) }},
		{"agent_env", func(s *guestv1.SessionStart) { s.AgentEnv = env }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newSessionEnv(t, agentRoot(t))
			start := agentStart("exit:0")
			c.start(start)
			r := readToReport(e.open(t, start))
			st := status.Convert(r.err)
			if st.Code() != codes.InvalidArgument {
				t.Fatalf("Session = %v, want %s", r.err, codes.InvalidArgument)
			}
			wantErrorInfo(t, st, guestd.RuleSessionStartBounds)
			if n := e.mountChecks.Load(); n != 0 {
				t.Errorf("%d mount checks, want none: the start went on", n)
			}
			wantStartedNothing(t, e, guestd.RuleSessionStartBounds)
		})
	}
}

// wantStartedNothing checks that the log has the refusal's rule and no
// started helper.
func wantStartedNothing(t *testing.T, e *sessionEnv, rule string) {
	t.Helper()
	log := e.log.String()
	if !strings.Contains(log, `"rule":"`+rule+`"`) || !strings.Contains(log, `"decision":"refuse"`) {
		t.Errorf("the log has no refusal with %s", rule)
	}
	if strings.Contains(log, "shell started") {
		t.Error("a helper started")
	}
}

// TestSessionRefusals: a start the shell server
// refuses ends the call with its rule and starts nothing: one that isn't
// first, an unknown agent, and an agent program that fails its check.
func TestSessionRefusals(t *testing.T) {
	cases := []struct {
		name   string
		first  *guestv1.SessionRequest
		change func(t *testing.T, root string)
		code   codes.Code
		rule   string
	}{
		{
			name:  "frame first",
			first: frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: []byte("x")}}),
			code:  codes.InvalidArgument, rule: shell.RuleStartInvalid,
		},
		{
			name: "unknown agent",
			first: &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: &guestv1.SessionStart{
				SessionId: testSessionID, User: testUserName, Agent: "codex", Setup: &terminalv1.Setup{},
			}}},
			code: codes.InvalidArgument, rule: shell.RuleAgentUnknown,
		},
		{
			name:  "unknown user",
			first: &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: withUser(agentStart("exit:0"), "wb-other")}},
			code:  codes.FailedPrecondition, rule: shell.RuleUserUnknown,
		},
		{
			name:  "program group-writable",
			first: &guestv1.SessionRequest{Msg: &guestv1.SessionRequest_Start{Start: agentStart("exit:0")}},
			change: func(t *testing.T, root string) {
				chmod(t, filepath.Join(root, "usr/local/bin/claude"), 0o775)
			},
			code: codes.FailedPrecondition, rule: shell.RuleAgentBinaryUnsafe,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := agentRoot(t)
			e := newSessionEnv(t, root)
			if c.change != nil {
				c.change(t, root)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			stream, err := e.client.Session(ctx)
			if err != nil {
				t.Fatal(err)
			}
			send(t, stream, c.first)
			r := readToReport(stream)
			st := status.Convert(r.err)
			if st.Code() != c.code {
				t.Fatalf("Session = %v, want %s", r.err, c.code)
			}
			wantErrorInfo(t, st, c.rule)
			wantStartedNothing(t, e, c.rule)
		})
	}
}

func withUser(s *guestv1.SessionStart, user string) *guestv1.SessionStart {
	s.User = user
	return s
}
