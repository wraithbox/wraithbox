package projectcmd

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/cli"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/project"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/relay"
)

// The rules of `wb claude`'s own refusals.
const (
	// RuleGuestUnavailable: --guest names a guest OS this host doesn't
	// run in this build (S12-01-platform-interfaces, "Unimplemented
	// platforms fail clearly").
	RuleGuestUnavailable = "session-guest-unavailable"
	// RuleSessionOpenSignal: wb got SIGINT, SIGQUIT, SIGTERM or SIGHUP
	// while it waited for the session to open, and stopped waiting.
	RuleSessionOpenSignal = "session-open-signal"
)

// agentClaude is the agent name of `wb claude` in SessionOpen.
const agentClaude = "claude"

// noWorkLine is the line wb prints before the relay while wb-hostd's
// sessions return no work (SessionOpened.returns_work false), so nobody
// loses work unawares (S05-01-agent-commands, "No returned work yet").
const noWorkLine = "wraith box: this build's sessions return no work. The session's changes stay in the guest, " +
	"and wb shell reaches them there."

// notInRepoReason follows the refusal outside a git repository
// (S05-01-agent-commands, "Inside a git repository").
const notInRepoReason = ". wb claude runs only in a git repository, because a session's work returns to the host through git"

// SessionHostd is wb-hostd's ProjectService and SessionService on one
// connection.
type SessionHostd interface {
	Hostd
	hostdv1.SessionServiceClient
}

// SessionFlags are the session flags given before `claude`
// (S05-01-agent-commands, "Session flags").
type SessionFlags struct {
	Isolated, Ephemeral, Learn bool
	// Guest is the guest OS of --guest, "" for the default.
	Guest string
}

// RunClaude runs `wb [flags] claude <args>` in dir, the directory of
// `-C` or the current one, and returns the exit status: a refusal 255,
// and otherwise Claude Code's by S05-02-exit-status-and-signals. Every
// argument reaches Claude Code unchanged (FR01-drop-in). It resolves the
// project as a session start does, registering the repository first
// when it has no project (S05-01-agent-commands, "First run"), opens a
// session in its VM, prints the waits, the first-session warning and
// the no-work line, and relays the session through the terminal filter.
// --learn and --ephemeral go to wb-hostd, which refuses them in this
// build.
func RunClaude(ctx context.Context, env Env, dir string, flags SessionFlags, args []string) int {
	if code, refused := checkGuest(env, flags.Guest); refused {
		return code
	}
	if env.Unavailable != nil {
		return fail(env, RuleUnavailable, "wb can't find its paths: "+env.Unavailable.Error())
	}
	cfg, stop, err := env.Terminal()
	if err != nil {
		return fail(env, RuleTerminalUnsupported, "wb claude can't use this host's terminal: "+err.Error())
	}
	defer stop()
	setup, code := shellSetup(env, cfg)
	if setup == nil {
		return code
	}
	hostd, err := env.DialSession(ctx)
	if err != nil {
		return fail(env, RuleUnreachable, "wb-hostd can't be reached: "+err.Error())
	}
	defer func() { _ = hostd.Close() }()
	c := &cmd{env: env, dir: dir, hostd: hostd, open: &project.Opener{Paths: env.Paths, Hostd: hostd, Log: env.Log}}
	open := &hostdv1.SessionOpen{Agent: agentClaude, Args: argBytes(args), Setup: setup, Flags: &hostdv1.SessionFlags{
		Isolated: flags.Isolated, Ephemeral: flags.Ephemeral, Learn: flags.Learn,
	}}
	// The stream runs on streamCtx, which a signal during the open
	// cancels.
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stream relay.Stream
	var s relay.Session
	sig, err := watchOpen(cancel, cfg.Signals, env.Log, func() error {
		var err error
		stream, s, err = c.openSession(streamCtx, hostd, open)
		return err
	})
	if sig != 0 {
		return fail(env, RuleSessionOpenSignal, fmt.Sprintf("wb claude got %s while the session opened, and stopped.", sig))
	}
	if err != nil {
		return c.reportSession(err)
	}
	var notes []string
	if s.FirstSession {
		notes = append(notes, cli.LoginCodeWarning)
	}
	if !s.ReturnsWork {
		notes = append(notes, noWorkLine)
	}
	for _, n := range notes {
		fmt.Fprintln(env.Stderr, n)
	}
	// The guest's output can clear the lines off the screen, so the
	// relay prints them again after its reset (S05-01-agent-commands,
	// "First run").
	cfg.Notes = notes
	// After SIGHUP the relay waits a bounded time for the last frame,
	// then cancels the call, and the deferred Close closes the
	// connection (S05-02-exit-status-and-signals, "Hangup").
	cfg.Stream, cfg.ID, cfg.Log, cfg.Abort = stream, s.ID, env.Log, cancel
	return relay.Run(cfg)
}

// checkGuest refuses a --guest that isn't a V1 guest of this host in
// the platform matrix (S12-01-platform-interfaces, "Unimplemented
// platforms fail clearly"). It logs the decision and the rule. It
// returns the exit status and whether it refused.
func checkGuest(env Env, guest string) (int, bool) {
	if guest == "" {
		return exitOK, false
	}
	g := platform.OS(guest)
	support := platform.GuestSupport(env.Host.OS, g)
	if support == platform.V1 {
		return exitOK, false
	}
	env.Log.Info("wb claude: guest refused", "rule", RuleGuestUnavailable, "decision", "refuse",
		"guest", printable(guest), "host", string(env.Host.OS))
	const only = " This build runs macOS guests on macOS hosts only."
	var msg string
	switch {
	case g != platform.MacOS && g != platform.Linux && g != platform.Windows:
		msg = fmt.Sprintf("--guest takes macos, linux or windows, and got %q.", printable(guest))
	case support == platform.Later:
		msg = fmt.Sprintf("a %s guest on a %s host is later in the platform matrix (S12-platforms).", g, env.Host.OS)
	default:
		msg = fmt.Sprintf("a %s guest on a %s host isn't in the platform matrix (S12-platforms).", g, env.Host.OS)
	}
	return fail(env, RuleGuestUnavailable, msg+only), true
}

// argBytes is the agent's arguments as SessionOpen carries them: the
// bytes of each, unchanged.
func argBytes(args []string) [][]byte {
	out := make([][]byte, len(args))
	for i, a := range args {
		out[i] = []byte(a)
	}
	return out
}

// openSession opens the directory's project, registering it when it
// has none, prints the registration notice, and opens the session, with
// the receive cap of relay.SessionClient on the call
// (SEC13-bounded-resources). Each wait goes to standard error.
func (c *cmd) openSession(ctx context.Context, hostd SessionHostd, open *hostdv1.SessionOpen) (relay.Stream, relay.Session, error) {
	op, err := c.open.Open(ctx, c.dir)
	if err != nil {
		return nil, relay.Session{}, err
	}
	for _, l := range op.Notice() {
		fmt.Fprintln(c.env.Stderr, printable(l))
	}
	p, err := checked(op.Project)
	if err != nil {
		return nil, relay.Session{}, err
	}
	call, err := hostd.Session(ctx, grpc.MaxCallRecvMsgSize(relay.MaxRecvMsgSize))
	if err != nil {
		return nil, relay.Session{}, err
	}
	open.ProjectId = p.GetId()
	return relay.OpenSession(call, open, func(w relay.Waiting) {
		fmt.Fprintf(c.env.Stderr, "wb: waiting: %s (%s)\n", printable(w.Message), w.Rule)
	})
}

// reportSession reports a refused open. Outside a git repository the
// refusal says why wb claude needs one.
func (c *cmd) reportSession(err error) int {
	if r, ok := errors.AsType[*project.Refusal](err); ok && r.Rule == project.RuleNotInRepo {
		return fail(c.env, string(r.Rule), r.Error()+notInRepoReason)
	}
	return c.report(err)
}
