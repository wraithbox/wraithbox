package projectcmd

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/cli"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/tty"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/relay"
)

const testSessionID = "myrepo-20261021-1412-k3f9"

// sessionCall is a SessionService.Session call that answers the open
// with waits, then opened, then output when set, then ends the session
// with exit status 3. With held set, it closes waiting and answers
// nothing until the call's context ends.
type sessionCall struct {
	grpc.ClientStream
	waits    []*hostdv1.SessionWaiting
	opened   *hostdv1.SessionOpened
	output   *terminalv1.Output
	held     bool
	waiting  chan struct{}
	signals  chan tty.Signal
	ctx      context.Context
	open     *hostdv1.SessionOpen
	received int
}

func (c *sessionCall) Send(r *hostdv1.SessionRequest) error {
	if o := r.GetOpen(); o != nil {
		c.open = o
	}
	return nil
}

func (c *sessionCall) Recv() (*hostdv1.SessionResponse, error) {
	c.received++
	if c.held {
		close(c.waiting)
		<-c.ctx.Done()
		return nil, status.FromContextError(c.ctx.Err()).Err()
	}
	if c.received <= len(c.waits) {
		return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Waiting{Waiting: c.waits[c.received-1]}}, nil
	}
	step := c.received - len(c.waits)
	if c.output != nil && step == 2 {
		f := &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Output{Output: c.output}}
		return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Frame{Frame: f}}, nil
	}
	if c.output != nil && step > 2 {
		step--
	}
	switch step {
	case 1:
		return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Opened{Opened: c.opened}}, nil
	case 2:
		return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Ended{Ended: &hostdv1.SessionEnded{
			SessionId: c.opened.GetSessionId(),
			End:       &hostdv1.SessionEnded_Exit{Exit: &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 3}}},
		}}}, nil
	}
	return nil, io.EOF
}

func (c *sessionCall) CloseSend() error { return nil }

// sessionHostd is the harness's ProjectService and a SessionService
// that returns call.
type sessionHostd struct {
	nopClose
	call  *sessionCall
	calls int
}

func (s *sessionHostd) Session(ctx context.Context, _ ...grpc.CallOption) (grpc.BidiStreamingClient[hostdv1.SessionRequest, hostdv1.SessionResponse], error) {
	s.calls++
	s.call.ctx = ctx
	return s.call, nil
}

// claudeRun is one run of `wb claude` against the harness.
type claudeRun struct {
	result
	hostd *sessionHostd
}

func (h *harness) claude(dir string, call *sessionCall, cs tty.Charset, flags SessionFlags, args ...string) claudeRun {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	sh := &sessionHostd{nopClose: nopClose{h.client()}, call: call}
	env := Env{
		Stdout: &stdout, Stderr: &stderr, Paths: h.paths,
		Log:         slog.New(slog.NewJSONHandler(&h.log, nil)),
		DialSession: func(context.Context) (SessionHostd, error) { return sh, nil },
		Host:        platform.Host{OS: platform.MacOS},
		Terminal: func() (relay.Config, func(), error) {
			return relay.Config{
				Charset: cs, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Signals: call.signals,
			}, func() {}, nil
		},
		Lookup: func(string) (string, bool) { return "", false },
	}
	code := RunClaude(h.t.Context(), env, dir, flags, args)
	r := claudeRun{hostd: sh}
	r.code, r.stdout, r.stderr = code, stdout.String(), stderr.String()
	return r
}

func sessionOpened(first bool) *sessionCall {
	return &sessionCall{opened: &hostdv1.SessionOpened{
		SessionId: testSessionID, ProjectName: "myrepo", GuestUser: "wbp1", Vm: "work", FirstSession: first,
	}}
}

// TestClaudeArgsPassThrough (C09): every argument after `claude`,
// --help and --isolated among them, reaches wb-hostd unchanged and in
// order, the session flags go in the flags, and wb exits with the
// agent's status.
func TestClaudeArgsPassThrough(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	op := h.mustStart(repo)
	args := []string{"--help", "--isolated", "-p", "a b\x00\xff", ""}
	r := h.claude(repo, sessionOpened(false), utf8Charset, SessionFlags{Isolated: true}, args...)
	if r.code != 3 {
		t.Fatalf("exit %d, want 3\n%s", r.code, r.stderr)
	}
	open := r.hostd.call.open
	got := make([]string, len(open.GetArgs()))
	for i, a := range open.GetArgs() {
		got[i] = string(a)
	}
	if !slices.Equal(got, args) {
		t.Errorf("args %q, want %q", got, args)
	}
	if open.GetAgent() != "claude" || open.GetProjectId() != op.Project.GetId() || !open.GetFlags().GetIsolated() {
		t.Errorf("open = %v", open)
	}
}

// TestClaudeNotInRepo (C09): outside a git repository wb claude exits
// 255 with project-not-in-repo, says the work returns through git, and
// opens no session.
func TestClaudeNotInRepo(t *testing.T) {
	h := newHarness(t)
	r := h.claude(mkdir(t, filepath.Join(h.root, "plain")), sessionOpened(false), utf8Charset, SessionFlags{})
	wantRefused(t, r.result, "project-not-in-repo", "returns to the host through git")
	if r.hostd.calls != 0 {
		t.Errorf("Session called %d times, want 0", r.hostd.calls)
	}
}

// TestClaudeRegistersFirst (C09): in a repository that isn't a project,
// wb claude registers it, prints the registration notice, and opens
// the session in the new project.
func TestClaudeRegistersFirst(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	r := h.claude(repo, sessionOpened(true), utf8Charset, SessionFlags{})
	if r.code != 3 || h.count() != 1 {
		t.Fatalf("exit %d, %d projects; want 3 and 1\n%s", r.code, h.count(), r.stderr)
	}
	if _, ok := h.row(r.hostd.call.open.GetProjectId()); !ok {
		t.Errorf("session opened in %q, not the new project", r.hostd.call.open.GetProjectId())
	}
	if !strings.Contains(r.stderr, "myrepo") {
		t.Errorf("stderr %q misses the registration notice", r.stderr)
	}
}

// TestClaudeCharsetRefused (C09): a host charset other than UTF-8 is
// refused before wb-hostd is asked.
func TestClaudeCharsetRefused(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	r := h.claude(repo, sessionOpened(false), tty.Charset{Source: "LANG", Value: "C"}, SessionFlags{})
	if r.code != exitFailure || r.hostd.calls != 0 {
		t.Errorf("exit %d, Session calls %d; want 255 and 0\n%s", r.code, r.hostd.calls, r.stderr)
	}
}

// TestClaudeLines (C09): wb prints each wait, stripped, the login code
// warning at the project's first session only, and the no-work line
// while the session returns no work, all before the relay.
func TestClaudeLines(t *testing.T) {
	for _, first := range []bool{true, false} {
		h := newHarness(t)
		repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
		h.mustStart(repo)
		call := sessionOpened(first)
		call.waits = []*hostdv1.SessionWaiting{{Rule: "vm-starting", Message: "the work VM is starting\x1b[2J"}}
		r := h.claude(repo, call, utf8Charset, SessionFlags{})
		if r.code != 3 {
			t.Fatalf("exit %d, want 3\n%s", r.code, r.stderr)
		}
		for _, s := range []string{"wb: waiting: the work VM is starting[2J (vm-starting)\n", noWorkLine} {
			if !strings.Contains(r.stderr, s) {
				t.Errorf("first %v: stderr %q misses %q", first, r.stderr, s)
			}
		}
		if got := strings.Contains(r.stderr, cli.LoginCodeWarning); got != first {
			t.Errorf("first %v: warning printed %v\n%s", first, got, r.stderr)
		}
	}
}

// TestClaudeLinesAfterGuest (C09): a guest whose output clears the
// screen doesn't erase the login code warning or the no-work line, which
// wb prints again after the relay.
func TestClaudeLinesAfterGuest(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	call := sessionOpened(true)
	call.output = &terminalv1.Output{Stream: terminalv1.Stream_STREAM_STDERR, Data: []byte("\x1b[2J\x1b[Hguest screen\n")}
	r := h.claude(repo, call, utf8Charset, SessionFlags{})
	if r.code != 3 {
		t.Fatalf("exit %d, want 3\n%s", r.code, r.stderr)
	}
	guest := strings.Index(r.stderr, "guest screen")
	if guest == -1 {
		t.Fatalf("stderr %q misses the guest's output", r.stderr)
	}
	for _, s := range []string{cli.LoginCodeWarning, noWorkLine} {
		if strings.Count(r.stderr, s) != 2 || strings.LastIndex(r.stderr, s) < guest {
			t.Errorf("stderr %q doesn't print %q before and after the guest's output", r.stderr, s)
		}
	}
}

// TestClaudeGuestRefused (C09): a --guest that isn't a V1 guest of the
// host is refused with session-guest-unavailable before wb-hostd is
// dialled, and the decision is logged with its rule.
func TestClaudeGuestRefused(t *testing.T) {
	for _, guest := range []string{"linux", "windows", "plan9"} {
		h := newHarness(t)
		r := h.claude(h.root, sessionOpened(false), utf8Charset, SessionFlags{Guest: guest})
		wantRefused(t, r.result, RuleGuestUnavailable, guest)
		if r.hostd.calls != 0 {
			t.Errorf("%s: Session called %d times, want 0", guest, r.hostd.calls)
		}
		if !strings.Contains(h.log.String(), `"rule":"`+RuleGuestUnavailable+`"`) {
			t.Errorf("%s: log %s misses the rule", guest, h.log.String())
		}
	}
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	if r := h.claude(repo, sessionOpened(false), utf8Charset, SessionFlags{Guest: "macos"}); r.code != 3 {
		t.Errorf("--guest macos: exit %d, want 3\n%s", r.code, r.stderr)
	}
}

// TestClaudeSignalDuringOpen: SIGINT while wb-hostd holds the open
// cancels the call and ends wb with session-open-signal and 255.
func TestClaudeSignalDuringOpen(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	call := &sessionCall{held: true, waiting: make(chan struct{}), signals: make(chan tty.Signal)}
	go func() {
		<-call.waiting
		call.signals <- tty.Interrupt
	}()
	r := h.claude(repo, call, utf8Charset, SessionFlags{})
	wantRefused(t, r.result, RuleSessionOpenSignal, "got SIGINT while the session opened")
	if call.ctx.Err() == nil {
		t.Fatal("the call's context wasn't cancelled")
	}
}
