package projectcmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/tty"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/relay"
)

// shellCall is a ShellService.Shell call that answers the open with
// opened, or with refused, then sends an exit status. With held set, it
// closes waiting and answers nothing until the call's context ends.
// signals are the signals the terminal delivers. With silent set, it
// never ends the stream after the open: it closes streaming, records a
// hangup frame in hungUp, and answers nothing until the call's context
// ends. hangupWait is the relay's HangupWait.
type shellCall struct {
	grpc.ClientStream
	opened     *hostdv1.ShellOpened
	refused    error
	held       bool
	waiting    chan struct{}
	signals    chan tty.Signal
	ctx        context.Context
	open       *hostdv1.ShellOpen
	received   int
	silent     bool
	streaming  chan struct{}
	hungUp     atomic.Bool
	hangupWait time.Duration
}

func (c *shellCall) Send(r *hostdv1.ShellRequest) error {
	if o := r.GetOpen(); o != nil {
		c.open = o
	}
	if r.GetFrame().GetHangup() != nil {
		c.hungUp.Store(true)
	}
	return nil
}

func (c *shellCall) Recv() (*hostdv1.ShellResponse, error) {
	c.received++
	if c.held {
		close(c.waiting)
		<-c.ctx.Done()
		return nil, status.FromContextError(c.ctx.Err()).Err()
	}
	switch {
	case c.received == 1 && c.refused != nil:
		return nil, c.refused
	case c.received == 1:
		return &hostdv1.ShellResponse{Msg: &hostdv1.ShellResponse_Opened{Opened: c.opened}}, nil
	case c.silent:
		close(c.streaming)
		<-c.ctx.Done()
		return nil, status.FromContextError(c.ctx.Err()).Err()
	case c.received == 2:
		exit := &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Exit{Exit: &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: 3}}}}
		return &hostdv1.ShellResponse{Msg: &hostdv1.ShellResponse_Frame{Frame: exit}}, nil
	}
	return nil, io.EOF
}

func (c *shellCall) CloseSend() error { return nil }

// shellHostd is the harness's ProjectService and a ShellService that
// returns call.
type shellHostd struct {
	nopClose
	call   *shellCall
	calls  int
	closed bool
}

// Close records that wb closed its connection.
func (s *shellHostd) Close() error {
	s.closed = true
	return nil
}

func (s *shellHostd) Shell(ctx context.Context, _ ...grpc.CallOption) (grpc.BidiStreamingClient[hostdv1.ShellRequest, hostdv1.ShellResponse], error) {
	s.calls++
	s.call.ctx = ctx
	return s.call, nil
}

// shellRun is one run of `wb shell` against the harness, with a piped
// terminal whose charset is cs.
type shellRun struct {
	result
	hostd *shellHostd
}

func (h *harness) shell(dir string, call *shellCall, cs tty.Charset, termErr error, args ...string) shellRun {
	h.t.Helper()
	var stdout, stderr bytes.Buffer
	sh := &shellHostd{nopClose: nopClose{h.client()}, call: call}
	env := Env{
		Stdout: &stdout, Stderr: &stderr, Paths: h.paths,
		Log:       slog.New(slog.NewJSONHandler(&h.log, nil)),
		DialShell: func(context.Context) (ShellHostd, error) { return sh, nil },
		Terminal: func() (relay.Config, func(), error) {
			if termErr != nil {
				return relay.Config{}, nil, termErr
			}
			return relay.Config{
				Charset: cs, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Signals: call.signals,
				HangupWait: call.hangupWait,
			}, func() {}, nil
		},
		Lookup: func(name string) (string, bool) {
			if name == "TERM" {
				return "xterm\x1b", true
			}
			return "", false
		},
	}
	code := RunShell(h.t.Context(), env, dir, args)
	r := shellRun{hostd: sh}
	r.code, r.stdout, r.stderr = code, stdout.String(), stderr.String()
	return r
}

var utf8Charset = tty.Charset{Source: "LANG", Value: "en_US.UTF-8", UTF8: true}

func opened() *shellCall {
	return &shellCall{opened: &hostdv1.ShellOpened{ShellId: "myrepo-20261021-1412-k3f9", ProjectName: "myrepo", GuestUser: "wbp1"}}
}

// TestShellRelays: wb shell opens the shell of the directory's project,
// prints the label line and the variable left out, and exits with the
// shell's status.
func TestShellRelays(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	op := h.mustStart(repo)
	r := h.shell(repo, opened(), utf8Charset, nil)
	if r.code != 3 {
		t.Fatalf("exit %d, want 3\n%s", r.code, r.stderr)
	}
	if got := r.hostd.call.open.GetProjectId(); got != op.Project.GetId() {
		t.Errorf("opened project %q, want %q", got, op.Project.GetId())
	}
	for _, s := range []string{
		"wb: debug shell myrepo-20261021-1412-k3f9 in project myrepo, as guest user wbp1.",
		"wb: left out of the guest's environment: TERM",
	} {
		if !strings.Contains(r.stderr, s) {
			t.Errorf("stderr %q misses %q", r.stderr, s)
		}
	}
}

// TestShellProjectFlag: --project names the project wherever wb runs.
func TestShellProjectFlag(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	op := h.mustStart(repo)
	r := h.shell(mkdir(t, filepath.Join(h.root, "elsewhere")), opened(), utf8Charset, nil, "--project", op.Project.GetId())
	if r.code != 3 || r.hostd.call.open.GetProjectId() != op.Project.GetId() {
		t.Errorf("exit %d, opened %q\n%s", r.code, r.hostd.call.open.GetProjectId(), r.stderr)
	}
}

// TestShellSignalDuringOpen: SIGINT while wb-hostd holds the open
// cancels the call and ends wb with shell-open-signal and 255, and a
// window change before it is dropped.
func TestShellSignalDuringOpen(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	call := &shellCall{held: true, waiting: make(chan struct{}), signals: make(chan tty.Signal)}
	go func() {
		<-call.waiting
		call.signals <- tty.WindowChange
		call.signals <- tty.Interrupt
	}()
	r := h.shell(repo, call, utf8Charset, nil)
	if r.code != exitFailure || !strings.Contains(r.stderr, "got SIGINT while the shell opened") ||
		!strings.Contains(r.stderr, "(shell-open-signal)") {
		t.Fatalf("exit %d\n%s", r.code, r.stderr)
	}
	if call.ctx.Err() == nil {
		t.Fatal("the call's context wasn't cancelled")
	}
	if !strings.Contains(h.log.String(), "a signal during the open dropped") {
		t.Fatalf("log = %s", h.log.String())
	}
}

// TestShellHangupWait is S05-02-exit-status-and-signals, "Hangup", with
// a wb-hostd that never ends the stream after the hangup, as when a
// guest that stopped reading holds it in a send (#859). wb sends the
// hangup frame, waits the hangup wait, then cancels the call, closes
// its connection to wb-hostd, logs the rule, and exits with 255.
func TestShellHangupWait(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	call := opened()
	call.silent, call.streaming, call.signals = true, make(chan struct{}), make(chan tty.Signal)
	call.hangupWait = 50 * time.Millisecond
	sent := make(chan time.Time, 1)
	go func() {
		<-call.streaming
		sent <- time.Now()
		call.signals <- tty.Hangup
	}()
	r := h.shell(repo, call, utf8Charset, nil)
	waited := time.Since(<-sent)
	if r.code != exitFailure || !call.hungUp.Load() {
		t.Fatalf("exit %d, hangup sent %v; want 255 and a hangup\n%s", r.code, call.hungUp.Load(), r.stderr)
	}
	if waited < call.hangupWait {
		t.Errorf("wb gave up after %s, before the wait of %s", waited, call.hangupWait)
	}
	if call.ctx.Err() == nil || !r.hostd.closed {
		t.Errorf("call cancelled %v, connection closed %v; want both", call.ctx.Err() != nil, r.hostd.closed)
	}
	if !strings.Contains(h.log.String(), relay.RuleHangupDeadline) {
		t.Errorf("log %s doesn't name %s", h.log.String(), relay.RuleHangupDeadline)
	}
	if !strings.Contains(r.stderr, "(rule "+relay.RuleHangupDeadline+")") {
		t.Errorf("stderr %q doesn't name %s", r.stderr, relay.RuleHangupDeadline)
	}
}

// TestShellNotRegistered: a repository that isn't a project is refused
// before a shell is asked for, naming the commands that register one.
func TestShellNotRegistered(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	r := h.shell(repo, opened(), utf8Charset, nil)
	wantRefused(t, r.result, "project-not-registered", "wb claude", "wb project place")
	if r.hostd.calls != 0 {
		t.Errorf("Shell called %d times, want 0", r.hostd.calls)
	}
}

// TestShellTerminalUnsupported: a host without terminal support for
// wb shell is refused with exit 255.
func TestShellTerminalUnsupported(t *testing.T) {
	h := newHarness(t)
	r := h.shell(h.root, opened(), utf8Charset, errors.ErrUnsupported)
	wantRefused(t, r.result, RuleTerminalUnsupported)
}

// TestShellCharsetRefused: a charset other than UTF-8 is refused before
// wb-hostd is asked.
func TestShellCharsetRefused(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	r := h.shell(repo, opened(), tty.Charset{Source: "LANG", Value: "C"}, nil)
	if r.code != exitFailure || r.hostd.calls != 0 {
		t.Errorf("exit %d, Shell calls %d; want 255 and 0\n%s", r.code, r.hostd.calls, r.stderr)
	}
}

// TestShellHostdRefusal: wb-hostd's refusal prints its message and its
// rule, without the relay's wrapping.
func TestShellHostdRefusal(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	st, err := status.New(codes.ResourceExhausted, "the VM has 64 shells open").
		WithDetails(&errdetails.ErrorInfo{Reason: "vm-session-cap"})
	if err != nil {
		t.Fatal(err)
	}
	r := h.shell(repo, &shellCall{refused: st.Err()}, utf8Charset, nil)
	wantRefused(t, r.result, "vm-session-cap", "wraith box: the VM has 64 shells open (vm-session-cap)")
}

// TestShellOpenedInvalid: a ShellOpened out of its bounds ends wb shell
// with 255.
func TestShellOpenedInvalid(t *testing.T) {
	h := newHarness(t)
	repo := newRepo(t, filepath.Join(h.root, "myrepo"), "first", "")
	h.mustStart(repo)
	call := &shellCall{opened: &hostdv1.ShellOpened{ShellId: "../x", ProjectName: "p", GuestUser: "u"}}
	r := h.shell(repo, call, utf8Charset, nil)
	if r.code != exitFailure || !strings.Contains(r.stderr, "session id form") {
		t.Errorf("exit %d, want 255 naming the id form\n%s", r.code, r.stderr)
	}
}
