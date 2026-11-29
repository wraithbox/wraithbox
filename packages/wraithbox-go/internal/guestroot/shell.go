package guestroot

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	guestrootv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guestroot/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sessionproc"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/termsetup"
)

const (
	// chunkSize is the most bytes of one output frame.
	chunkSize = 32 << 10
	// inputQueue is how many input frames wait for a shell that doesn't
	// read them before Recv waits too.
	inputQueue = 64
	// drainAfterExit bounds how long output is still read after the
	// shell exited, before the exit frame goes out.
	drainAfterExit = 200 * time.Millisecond
)

// The parts of the shell's environment that wb-guestroot sets. Nothing
// comes from wb-guestroot's own environment. envPath is only where the
// login starts: `zsh -l` runs path_helper, which rebuilds PATH from
// /etc/paths and /etc/paths.d in the guest.
const (
	rootHome = "/var/root"
	envPath  = "/usr/bin:/bin:/usr/sbin:/sbin"
)

// Stream is the server end of a Shell call.
type Stream = grpc.BidiStreamingServer[guestrootv1.ShellRequest, guestrootv1.ShellResponse]

// Shell runs the shell of the first request's setup on a PTY, and
// relays its terminal until it exits. A refused start is
// INVALID_ARGUMENT for a request out of form, RESOURCE_EXHAUSTED when
// MaxShells are open, and FAILED_PRECONDITION when the shell didn't
// start, each with its rule as the ErrorInfo reason.
func (s *Service) Shell(stream Stream) error {
	ctx := stream.Context()
	req, err := stream.Recv()
	if err != nil {
		return err
	}
	setup := req.GetStart().GetSetup()
	if rule := checkStart(req); rule != "" {
		return s.refuse(ctx, codes.InvalidArgument, rule)
	}
	if s.open.Add(1) > MaxShells {
		s.open.Add(-1)
		return s.refuse(ctx, codes.ResourceExhausted, RuleBusy)
	}
	defer s.open.Add(-1)
	sh, err := s.start(setup)
	if err != nil {
		s.cfg.Log.LogAttrs(ctx, slog.LevelError, "shell not started",
			slog.String("rule", RuleStartFailed), slog.String("decision", "refuse"), slog.String("error", err.Error()))
		return withRule(codes.FailedPrecondition, RuleStartFailed)
	}
	s.cfg.Log.LogAttrs(ctx, slog.LevelInfo, "shell started", slog.String("decision", "accept"), slog.Int("pid", sh.pid))
	sh.run(stream)
	return nil
}

// checkStart checks the start's form, and returns the rule of the first
// problem, or "".
func checkStart(req *guestrootv1.ShellRequest) string {
	setup := req.GetStart().GetSetup()
	if req.GetStart() == nil || !setup.GetInteractive() || !termsetup.ValidSize(setup) || !termsetup.ValidEnv(setup.GetEnv()) {
		return RuleStartInvalid
	}
	return ""
}

func (s *Service) refuse(ctx context.Context, code codes.Code, rule string) error {
	s.cfg.Log.LogAttrs(ctx, slog.LevelWarn, "shell refused", slog.String("rule", rule), slog.String("decision", "refuse"))
	return withRule(code, rule)
}

// environment builds the shell's whole environment from the checked
// host values and the values wb-guestroot sets for root.
func environment(env []*terminalv1.EnvVar) []string {
	out := make([]string, 0, len(env)+5)
	for _, v := range env {
		out = append(out, v.GetName()+"="+v.GetValue())
	}
	return append(out, "HOME="+rootHome, "USER=root", "LOGNAME=root", "SHELL="+ShellPath, "PATH="+envPath)
}

// shell is one running shell: the PTY's controller and the shell's
// process, which leads its own POSIX session and process group.
type shell struct {
	cfg Config
	ctl *os.File
	pid int

	// mu guards ended, which is set once the shell is reaped. No signal
	// goes to its group after that, so a group ID the kernel reuses
	// later gets none, as in wb-guestd's session helper.
	mu    sync.Mutex
	ended bool
}

// start opens a PTY of the setup's size and starts the shell on it as a
// new session's leader, with the replica as its controlling terminal.
// The replica belongs to the process's own user, root in the guest.
func (s *Service) start(setup *terminalv1.Setup) (*shell, error) {
	rows, cols, _ := termsetup.WindowSize(setup.GetSize())                        // checkStart checked it
	owner := sessionproc.Cred{UID: uint32(os.Getuid()), GID: uint32(os.Getgid())} //nolint:gosec // G115: a user and group ID on darwin and linux fit in uint32
	ctl, replica, err := sessionproc.OpenPTY(owner, rows, cols)
	if err != nil {
		return nil, err
	}
	defer func() { _ = replica.Close() }()
	p, err := sessionproc.StartHelper(sessionproc.HelperSpec{
		Path: s.cfg.Path, Args: s.cfg.Args, Env: environment(setup.GetEnv()),
		Files: []*os.File{replica, replica, replica}, Ctty: true,
	})
	if err != nil {
		_ = ctl.Close()
		return nil, err
	}
	pid := p.Pid
	_ = p.Release() // sessionproc.Wait reaps it
	return &shell{cfg: s.cfg, ctl: ctl, pid: pid}, nil
}

// events of a running shell, each from its own goroutine.
type events struct {
	out    chan []byte // nil at the end of the output
	status chan waitResult
	frames chan *terminalv1.ClientFrame
	end    chan error
	input  chan []byte
	done   chan struct{}
}

// run relays the shell until it exits, and then ends its process group.
// A hangup, or the end of the host's stream, hangs the group up, and
// kills it after the kill delay.
func (sh *shell) run(stream Stream) {
	ev := &events{
		out: make(chan []byte), status: make(chan waitResult), frames: make(chan *terminalv1.ClientFrame),
		end: make(chan error, 1), input: make(chan []byte, inputQueue), done: make(chan struct{}),
	}
	defer close(ev.done)
	defer func() { _ = sh.ctl.Close() }()
	go sh.readOutput(ev)
	go sh.wait(ev)
	go sh.recv(stream, ev)
	go sh.writeInput(ev)
	l := &loop{sh: sh, stream: stream, ev: ev, ctx: stream.Context()}
	for done := false; !done; {
		done = l.step()
	}
}

type loop struct {
	sh     *shell
	stream Stream
	ev     *events
	ctx    context.Context
	killAt <-chan time.Time
	hungUp bool
	gone   bool // the host's stream ended
}

// step handles one event, and reports whether the shell is done.
func (l *loop) step() bool {
	select {
	case data := <-l.ev.out:
		if data == nil {
			l.ev.out = nil
			return false
		}
		l.output(data)
	case r := <-l.ev.status:
		if r.err != nil {
			l.waitFailed(r.err)
			return true
		}
		return l.status(r.st)
	case f := <-l.ev.frames:
		l.frame(f)
	case err := <-l.ev.end:
		l.gone = true
		l.hangup("stream ended: " + err.Error())
	case <-l.killAt:
		l.kill()
	}
	return false
}

func (l *loop) send(f *terminalv1.ServerFrame) {
	if l.gone {
		return
	}
	if err := l.stream.Send(&guestrootv1.ShellResponse{Frame: f}); err != nil {
		l.gone = true
		l.hangup("send failed: " + err.Error())
	}
}

func (l *loop) output(data []byte) {
	l.send(&terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Output{Output: &terminalv1.Output{
		Stream: terminalv1.Stream_STREAM_STDOUT, Data: data,
	}}})
}

// status handles a wait's result, and reports whether the shell ended.
func (l *loop) status(st sessionproc.Status) bool {
	switch st.Event {
	case sessionproc.Stopped:
		l.send(&terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Stopped{Stopped: &terminalv1.Stopped{}}})
		return false
	case sessionproc.Continued:
		return false
	case sessionproc.Exited, sessionproc.Signaled:
	}
	l.drain()
	exit := &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: uint32(st.Code)}} //nolint:gosec // G115: an exit code is 0 to 255
	if st.Event == sessionproc.Signaled {
		exit.Status = &terminalv1.Exit_Signal{Signal: uint32(st.Signal)} //nolint:gosec // G115: a signal number is 1 to 64
	}
	l.send(&terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Exit{Exit: exit}})
	l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelInfo, "shell ended",
		slog.Int("code", st.Code), slog.Int("signal", st.Signal))
	// The shell is reaped, so its group gets no signal from here on.
	// The kernel hung up its terminal's foreground group when the
	// session leader exited.
	return true
}

// waitFailed ends the shell's relay when its status can't be read. The
// host gets a failure frame with the rule, never an exit made up here.
func (l *loop) waitFailed(err error) {
	l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelError, "shell status unknown",
		slog.String("rule", RuleWaitFailed), slog.String("decision", "end"), slog.String("error", err.Error()))
	l.send(&terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Failure{Failure: &terminalv1.Failure{
		Rule: RuleWaitFailed, Message: "the shell's status couldn't be read",
	}}})
}

// drain sends the output the shell wrote before it exited, for at most
// drainAfterExit.
func (l *loop) drain() {
	deadline := time.After(drainAfterExit)
	for l.ev.out != nil {
		select {
		case data := <-l.ev.out:
			if data == nil {
				return
			}
			l.output(data)
		case <-deadline:
			return
		}
	}
}

// frame handles one client frame. A frame out of form is logged with
// its rule and dropped.
func (l *loop) frame(f *terminalv1.ClientFrame) {
	switch m := f.GetFrame().(type) {
	case *terminalv1.ClientFrame_Resize:
		rows, cols, ok := termsetup.WindowSize(m.Resize)
		if !ok {
			l.invalid("resize out of range")
			return
		}
		_ = sessionproc.SetSize(l.sh.ctl, rows, cols)
	case *terminalv1.ClientFrame_Signal:
		sig, ok := signalOf(m.Signal)
		if !ok {
			l.invalid("unknown signal")
			return
		}
		l.signal(sig)
	case *terminalv1.ClientFrame_Stop:
		l.signal(sessionproc.SigStop)
	case *terminalv1.ClientFrame_Resume:
		l.signal(sessionproc.SigCont)
	case *terminalv1.ClientFrame_Hangup:
		l.hangup("hangup frame")
	default:
		// stdin_closed and stdout_closed have no meaning on a terminal,
		// and an empty frame none at all.
		l.invalid("frame without a meaning in interactive use")
	}
}

func signalOf(s terminalv1.Signal) (sessionproc.Signal, bool) {
	switch s {
	case terminalv1.Signal_SIGNAL_INT:
		return sessionproc.SigInt, true
	case terminalv1.Signal_SIGNAL_QUIT:
		return sessionproc.SigQuit, true
	case terminalv1.Signal_SIGNAL_TERM:
		return sessionproc.SigTerm, true
	case terminalv1.Signal_SIGNAL_TSTP:
		return sessionproc.SigTstp, true
	case terminalv1.Signal_SIGNAL_CONT:
		return sessionproc.SigCont, true
	case terminalv1.Signal_SIGNAL_UNSPECIFIED:
	}
	return 0, false
}

func (l *loop) invalid(what string) {
	l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelWarn, "frame dropped",
		slog.String("rule", RuleFrameInvalid), slog.String("decision", "drop"), slog.String("reason", what))
}

// signal sends sig to the shell's process group while the shell isn't
// reaped. After that it logs the skip and sends nothing.
func (l *loop) signal(sig sessionproc.Signal) {
	l.sh.mu.Lock()
	defer l.sh.mu.Unlock()
	if l.sh.ended {
		l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelInfo, "signal skipped",
			slog.String("signal", sig.String()), slog.String("decision", "skip"), slog.String("reason", "the shell was reaped"))
		return
	}
	if err := sessionproc.SignalGroup(l.sh.pid, sig); err != nil {
		l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelWarn, "signal failed",
			slog.String("signal", sig.String()), slog.String("error", err.Error()))
	}
}

// hangup sends the group SIGHUP and SIGCONT once, and arms the kill.
func (l *loop) hangup(reason string) {
	if l.hungUp {
		return
	}
	l.hungUp = true
	l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelInfo, "shell hung up", slog.String("reason", reason))
	l.signal(sessionproc.SigHup)
	l.signal(sessionproc.SigCont)
	l.killAt = time.After(l.sh.cfg.KillDelay)
}

func (l *loop) kill() {
	l.killAt = nil
	l.sh.cfg.Log.LogAttrs(l.ctx, slog.LevelWarn, "shell killed",
		slog.String("rule", RuleHangupKill), slog.String("decision", "kill"))
	l.signal(sessionproc.SigKill)
}

// readOutput reads the PTY in chunks of at most chunkSize until it ends
// or is closed, and then sends nil.
func (sh *shell) readOutput(ev *events) {
	for {
		buf := make([]byte, chunkSize)
		n, err := sh.ctl.Read(buf)
		if n > 0 {
			select {
			case ev.out <- buf[:n]:
			case <-ev.done:
				return
			}
		}
		if err != nil {
			select {
			case ev.out <- nil:
			case <-ev.done:
			}
			return
		}
	}
}

// waitResult is one result of sessionproc.Wait.
type waitResult struct {
	st  sessionproc.Status
	err error
}

// wait reports each stop, continue and end of the shell, and returns
// after its end, or after a wait that failed. Both mark the shell
// ended: a failed wait may have reaped it.
func (sh *shell) wait(ev *events) {
	for {
		st, err := sessionproc.Wait(sh.pid)
		final := err != nil || st.Event == sessionproc.Exited || st.Event == sessionproc.Signaled
		if final {
			sh.mu.Lock()
			sh.ended = true
			sh.mu.Unlock()
		}
		select {
		case ev.status <- waitResult{st: st, err: err}:
		case <-ev.done:
			return
		}
		if final {
			return
		}
	}
}

// recv reads the host's frames. Input goes to writeInput in order, and
// the other frames to the loop. A request without a frame is out of
// form, and so is a second start.
func (sh *shell) recv(stream Stream, ev *events) {
	defer close(ev.input)
	for {
		req, err := stream.Recv()
		if err != nil {
			ev.end <- err
			return
		}
		f := req.GetFrame()
		if in, ok := f.GetFrame().(*terminalv1.ClientFrame_Input); ok {
			select {
			case ev.input <- in.Input:
			case <-ev.done:
				return
			}
			continue
		}
		if f == nil {
			f = &terminalv1.ClientFrame{}
		}
		select {
		case ev.frames <- f:
		case <-ev.done:
			return
		}
	}
}

// writeInput writes input to the PTY. A write that fails is dropped:
// the PTY is closed.
func (sh *shell) writeInput(ev *events) {
	for data := range ev.input {
		if _, err := sh.ctl.Write(data); err != nil {
			sh.cfg.Log.LogAttrs(context.Background(), slog.LevelDebug, "input dropped", slog.String("error", err.Error()))
		}
	}
}
