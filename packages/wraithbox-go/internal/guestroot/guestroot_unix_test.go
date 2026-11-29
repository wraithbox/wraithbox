//go:build darwin || linux

package guestroot_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	guestrootv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guestroot/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestroot"
)

// syncBuffer is a log sink the server's goroutines write to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// serve runs the service of cfg on an in-memory listener, with the
// program script under /bin/sh, and returns a client and the log.
func serve(t *testing.T, script string, killDelay time.Duration) (guestrootv1.GuestRootServiceClient, *syncBuffer) {
	t.Helper()
	return serveConfig(t, guestroot.Config{Path: "/bin/sh", Args: []string{"sh", "-c", script}, KillDelay: killDelay})
}

// serveConfig runs the service of cfg, with a log and a version.
func serveConfig(t *testing.T, cfg guestroot.Config) (guestrootv1.GuestRootServiceClient, *syncBuffer) {
	t.Helper()
	log := &syncBuffer{}
	cfg.Own, cfg.Log = "1.0.0+b1", slog.New(slog.NewJSONHandler(log, nil))
	srv := guestroot.NewServer(cfg)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	cc, err := grpc.NewClient("passthrough:///guestroot",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	return guestrootv1.NewGuestRootServiceClient(cc), log
}

func setup() *terminalv1.Setup {
	return &terminalv1.Setup{
		Interactive: true, Size: &terminalv1.WindowSize{Rows: 24, Cols: 80},
		Env: []*terminalv1.EnvVar{{Name: "TERM", Value: "xterm-256color"}},
	}
}

func start(s *terminalv1.Setup) *guestrootv1.ShellRequest {
	return &guestrootv1.ShellRequest{Msg: &guestrootv1.ShellRequest_Start{Start: &guestrootv1.ShellStart{Setup: s}}}
}

func frame(f *terminalv1.ClientFrame) *guestrootv1.ShellRequest {
	return &guestrootv1.ShellRequest{Msg: &guestrootv1.ShellRequest_Frame{Frame: f}}
}

func ruleOf(err error) string {
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			return info.GetReason()
		}
	}
	return ""
}

// collect reads the shell's frames until its exit, and returns the
// output and the exit.
func collect(t *testing.T, call guestrootv1.GuestRootService_ShellClient) (string, *terminalv1.Exit, error) {
	t.Helper()
	var out strings.Builder
	for {
		resp, err := call.Recv()
		if err != nil {
			return out.String(), nil, err
		}
		switch f := resp.GetFrame().GetFrame().(type) {
		case *terminalv1.ServerFrame_Output:
			out.Write(f.Output.GetData())
		case *terminalv1.ServerFrame_Exit:
			return out.String(), f.Exit, nil
		}
	}
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return c
}

// TestHello: the answer holds the build version and the package list.
func TestHello(t *testing.T) {
	c, _ := serve(t, "true", 0)
	resp, err := c.Hello(ctx(t), &guestrootv1.HelloRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.GetGuestrootVersion() != "1.0.0+b1" || !slices.Equal(resp.GetServedPackages(), []string{"wraithbox.guestroot.v1"}) {
		t.Fatalf("Hello = %v", resp)
	}
}

// TestStartRefused: a first request out of form is refused with
// RuleStartInvalid, and no shell starts.
func TestStartRefused(t *testing.T) {
	cases := map[string]*guestrootv1.ShellRequest{
		"a frame first":   frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Hangup{}}),
		"not interactive": start(&terminalv1.Setup{Size: &terminalv1.WindowSize{Rows: 24, Cols: 80}}),
		"no size":         start(&terminalv1.Setup{Interactive: true}),
		"size of zero":    start(&terminalv1.Setup{Interactive: true, Size: &terminalv1.WindowSize{}}),
		"another variable": start(&terminalv1.Setup{
			Interactive: true, Size: &terminalv1.WindowSize{Rows: 24, Cols: 80},
			Env: []*terminalv1.EnvVar{{Name: "DYLD_INSERT_LIBRARIES", Value: "/tmp/x"}},
		}),
		"a variable twice": start(&terminalv1.Setup{
			Interactive: true, Size: &terminalv1.WindowSize{Rows: 24, Cols: 80},
			Env: []*terminalv1.EnvVar{{Name: "TERM", Value: "a"}, {Name: "TERM", Value: "b"}},
		}),
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			c, log := serve(t, "echo ran", 0)
			call, err := c.Shell(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			if err := call.Send(req); err != nil {
				t.Fatal(err)
			}
			out, _, err := collect(t, call)
			if status.Code(err) != codes.InvalidArgument || ruleOf(err) != guestroot.RuleStartInvalid || out != "" {
				t.Fatalf("Shell = %q, %v; want %s", out, err, guestroot.RuleStartInvalid)
			}
			if !strings.Contains(log.String(), guestroot.RuleStartInvalid) {
				t.Fatalf("log has no rule: %s", log)
			}
		})
	}
}

// TestShellRuns: the program runs on a PTY with the setup's TERM and
// root's fixed environment, its output arrives, and its exit code ends
// the stream.
func TestShellRuns(t *testing.T) {
	c, _ := serve(t, `printf 'term=%s home=%s\n' "$TERM" "$HOME"; test -t 0 && echo tty; exit 3`, 0)
	call, err := c.Shell(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	out, exit, err := collect(t, call)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "term=xterm-256color home=/var/root") || !strings.Contains(out, "tty") {
		t.Fatalf("output %q", out)
	}
	if exit.GetCode() != 3 {
		t.Fatalf("exit %v, want code 3", exit)
	}
}

// secondShell starts a shell and returns the error that ends its stream.
func secondShell(t *testing.T, c guestrootv1.GuestRootServiceClient) error {
	t.Helper()
	call, err := c.Shell(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	_, _, err = collect(t, call)
	return err
}

// TestStartFailedGivesBack: a shell that doesn't start is refused with
// RuleStartFailed, and gives its place back, so the next try is
// refused with the same rule and not RuleBusy.
func TestStartFailedGivesBack(t *testing.T) {
	c, log := serveConfig(t, guestroot.Config{Path: "/nonexistent/sh", Args: []string{"sh"}})
	for range 2 {
		err := secondShell(t, c)
		if status.Code(err) != codes.FailedPrecondition || ruleOf(err) != guestroot.RuleStartFailed {
			t.Fatalf("Shell = %v, want %s", err, guestroot.RuleStartFailed)
		}
	}
	if strings.Count(log.String(), guestroot.RuleStartFailed) != 2 {
		t.Fatalf("log: %s", log)
	}
}

// TestBusy: a second shell while one is open is refused with RuleBusy.
func TestBusy(t *testing.T) {
	c, _ := serve(t, "echo ready; sleep 30", 50*time.Millisecond)
	first, err := c.Shell(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	// The first shell is counted once its output arrives.
	if _, err := first.Recv(); err != nil {
		t.Fatal(err)
	}
	err = secondShell(t, c)
	if ruleOf(err) != guestroot.RuleBusy || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("second shell = %v, want %s", err, guestroot.RuleBusy)
	}
	if err := first.Send(frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Hangup{Hangup: &terminalv1.Hangup{}}})); err != nil {
		t.Fatal(err)
	}
	if _, exit, err := collect(t, first); err != nil || exit == nil {
		t.Fatalf("first shell: %v, %v", exit, err)
	}
}

// TestHangupKills: a program that ignores SIGHUP is killed after the
// kill delay, and the kill is logged with its rule. A frame without a
// meaning on a terminal is dropped and logged before that.
func TestHangupKills(t *testing.T) {
	c, log := serve(t, `trap '' HUP; echo ready; while :; do sleep 1; done`, 100*time.Millisecond)
	call, err := c.Shell(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	resp, err := call.Recv()
	if err != nil || !strings.Contains(string(resp.GetFrame().GetOutput().GetData()), "ready") {
		t.Fatalf("first frame %v, %v", resp, err)
	}
	for _, f := range []*terminalv1.ClientFrame{
		{Frame: &terminalv1.ClientFrame_StdinClosed{StdinClosed: &terminalv1.StdinClosed{}}},
		{Frame: &terminalv1.ClientFrame_Resize{Resize: &terminalv1.WindowSize{Rows: 0, Cols: 80}}},
		{Frame: &terminalv1.ClientFrame_Signal{Signal: terminalv1.Signal_SIGNAL_UNSPECIFIED}},
		{},
		{Frame: &terminalv1.ClientFrame_Hangup{Hangup: &terminalv1.Hangup{}}},
	} {
		if err := call.Send(frame(f)); err != nil {
			t.Fatal(err)
		}
	}
	_, exit, err := collect(t, call)
	if err != nil {
		t.Fatal(err)
	}
	if exit.GetSignal() != 9 {
		t.Fatalf("exit %v, want signal 9", exit)
	}
	l := log.String()
	if strings.Count(l, guestroot.RuleFrameInvalid) != 4 || !strings.Contains(l, guestroot.RuleHangupKill) {
		t.Fatalf("log: %s", l)
	}
}

// TestRootShell: the shell of the default Config is a login zsh as root.
// It runs only as root, as in a guest (the VM run of I614), since it
// starts the shell wb-guestroot ships with.
func TestRootShell(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("runs as root only, in a guest")
	}
	log := &syncBuffer{}
	srv := guestroot.NewServer(guestroot.Config{Own: "1.0.0+b1", Log: slog.New(slog.NewJSONHandler(log, nil))})
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	cc, err := grpc.NewClient("passthrough:///guestroot",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	call, err := guestrootv1.NewGuestRootServiceClient(cc).Shell(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	input := []byte("echo uid=$(id -u) login=$([[ -o login ]] && echo yes) home=$HOME; exit 7\n")
	if err := call.Send(frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Input{Input: input}})); err != nil {
		t.Fatal(err)
	}
	out, exit, err := collect(t, call)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("output: %q", out)
	if !strings.Contains(out, "uid=0 login=yes home=/var/root") || exit.GetCode() != 7 {
		t.Fatalf("output %q, exit %v; want uid=0 login=yes home=/var/root and code 7", out, exit)
	}
}

// TestStreamEndHangsUp: when the host's stream ends, the shell is hung
// up, and a shell that exits on SIGHUP ends.
func TestStreamEndHangsUp(t *testing.T) {
	c, log := serve(t, `echo ready; while :; do sleep 1; done`, 10*time.Second)
	callCtx, cancel := context.WithCancel(ctx(t))
	call, err := c.Shell(callCtx)
	if err != nil {
		t.Fatal(err)
	}
	if err := call.Send(start(setup())); err != nil {
		t.Fatal(err)
	}
	if _, err := call.Recv(); err != nil {
		t.Fatal(err)
	}
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(log.String(), `"shell ended"`) {
		if time.Now().After(deadline) {
			t.Fatalf("shell didn't end: %s", log)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(log.String(), guestroot.RuleHangupKill) {
		t.Fatalf("killed, want the hangup to end it: %s", log)
	}
	if _, err := call.Recv(); !errors.Is(err, io.EOF) && status.Code(err) != codes.Canceled {
		t.Fatalf("Recv after cancel = %v", err)
	}
}
