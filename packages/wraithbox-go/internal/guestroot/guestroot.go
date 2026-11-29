// Package guestroot is wb-guestroot's service, the guest end of the
// admin path (S15-05-admin-path). It serves GuestRootService
// (proto/wraithbox/guestroot/v1) to wb-hostd on its own vsock port,
// guestsock.AdminPort, apart from wb-guestd: Hello, and Shell, which
// runs `/bin/zsh -l` as root on a PTY.
//
// wb-hostd opens the connection only for a `wb vm admin` call, after it
// marked the VM's system disk. wb-guestd neither serves nor calls this
// service. guestsock.Listen closes a connection from any CID but the
// host's, and a project user can't bind the port (X27-vsock-confinement).
//
// The shell is the person's own: wb-guestroot checks the form of what
// wb-hostd sends, and gives the shell no limit a root shell couldn't
// undo. It runs at most MaxShells shells at once, and ends a shell's
// process group when the host hangs up.
package guestroot

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	guestrootv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guestroot/v1"
)

// The rules of this package. Each is in the gRPC ErrorInfo of a refusal
// or in a failure frame, and in wb-guestroot's log.
const (
	// RuleStartInvalid: the first request isn't a start, the setup isn't
	// interactive, its window size is out of range, or its environment
	// holds a name outside termsetup.EnvNames, a name twice, or a value
	// out of bounds.
	RuleStartInvalid = "guestroot-start-invalid"
	// RuleBusy: MaxShells shells are open.
	RuleBusy = "guestroot-busy"
	// RuleStartFailed: the PTY or the shell didn't start.
	RuleStartFailed = "guestroot-start-failed"
	// RuleFrameInvalid: a client frame out of form, which wb-guestroot
	// logs and drops.
	RuleFrameInvalid = "guestroot-frame-invalid"
	// RuleHangupKill: the shell's process group was still running
	// KillDelay after the hangup, and was killed.
	RuleHangupKill = "guestroot-hangup-kill"
	// RuleWaitFailed: the shell's status couldn't be read. The relay
	// ends with a failure frame, and no signal goes to the group after.
	RuleWaitFailed = "guestroot-wait-failed"
)

// ErrorDomain is the domain of the ErrorInfo of every refusal.
const ErrorDomain = "wb-guestroot"

const (
	// MaxShells is how many shells run at once. wb-hostd opens one admin
	// connection per VM (S15-05-admin-path, "Who can start it"), so a
	// second is refused here too.
	MaxShells = 1
	// MaxRecvMsgSize is wb-guestroot's receive cap: the host sends
	// nothing large (S06-12-guest-agent, "The hello").
	MaxRecvMsgSize = 64 << 10
	// KillDelay is how long a shell's process group has after a hangup
	// before the group is killed, the delay wb-guestd gives a session
	// (S13-01-process-hardening, "When a session's client goes"). Only
	// the shell's own group gets the signals. Unlike wb-guestd's session
	// kill, a job the shell put in another group or session runs on
	// until the VM stops (S15-05-admin-path, "Marked").
	KillDelay = 10 * time.Second
)

// ShellPath and ShellArgs are the program of every shell: a login zsh.
const ShellPath = "/bin/zsh"

// ShellArgs is the shell's argument list, its name first.
var ShellArgs = []string{"zsh", "-l"}

// Config is what the service runs with.
type Config struct {
	// Own is wb-guestroot's build version, normally version.Build().
	Own string
	Log *slog.Logger
	// Path and Args replace ShellPath and ShellArgs, for tests.
	Path string
	Args []string
	// KillDelay replaces KillDelay when set, for tests.
	KillDelay time.Duration
}

func (c Config) withDefaults() Config {
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	if c.Path == "" {
		c.Path, c.Args = ShellPath, ShellArgs
	}
	if c.KillDelay == 0 {
		c.KillDelay = KillDelay
	}
	return c
}

// NewServer returns the gRPC server of GuestRootService, with
// wb-guestroot's receive cap.
func NewServer(cfg Config) *grpc.Server {
	srv := grpc.NewServer(grpc.MaxRecvMsgSize(MaxRecvMsgSize))
	guestrootv1.RegisterGuestRootServiceServer(srv, NewService(cfg))
	return srv
}

// Service is GuestRootService.
type Service struct {
	guestrootv1.UnimplementedGuestRootServiceServer

	cfg  Config
	open atomic.Int32
}

// NewService returns the service of cfg.
func NewService(cfg Config) *Service { return &Service{cfg: cfg.withDefaults()} }

// Packages is the list of packages wb-guestroot serves, which wb-hostd
// compares with its own (S15-05-admin-path, "Its version").
func Packages() []string {
	return []string{string(guestrootv1.File_wraithbox_guestroot_v1_guestroot_proto.Package())}
}

// Hello answers with the build version and the served packages.
func (s *Service) Hello(ctx context.Context, _ *guestrootv1.HelloRequest) (*guestrootv1.HelloResponse, error) {
	s.cfg.Log.LogAttrs(ctx, slog.LevelInfo, "hello", slog.String("decision", "accept"))
	return &guestrootv1.HelloResponse{GuestrootVersion: s.cfg.Own, ServedPackages: Packages()}, nil
}

// withRule returns a status of code with rule as its message and as the
// reason of its ErrorInfo.
func withRule(code codes.Code, rule string) error {
	st := status.New(code, rule)
	detailed, err := st.WithDetails(&errdetails.ErrorInfo{Reason: rule, Domain: ErrorDomain})
	if err != nil {
		return st.Err()
	}
	return detailed.Err()
}
