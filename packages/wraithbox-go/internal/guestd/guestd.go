// Package guestd is wb-guestd's gRPC service, GuestService of
// proto/wraithbox/guest/v1/guest.proto, which wb-hostd calls over the
// host-guest socket (S06-12-guest-agent, "`wb-guestd`").
//
// It serves Hello, SetTime, MountData, and the project users' calls:
// EnsureUsers, UnlockUser, KillUser and RemoveUser, Shell and the
// agent's Session (internal/guestd/shell), and InstallTrust
// (internal/guestd/trust). Exec and the git transport join it later.
// When the last
// connection from the host ends, it runs the stop loop
// (S13-01-process-hardening, "When the link drops").
package guestd

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/peer"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/procs"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/trust"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/users"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/guestmount"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/guestusers"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// ServedPackages is the full name of each .proto package wb-guestd
// serves, which wb-hostd checks against its own list
// (S04-08-records-and-bounds, "With `wb-guestd`"). It comes from the
// generated descriptor, so it changes with the contract.
func ServedPackages() []string {
	return []string{string(guestv1.File_wraithbox_guest_v1_guest_proto.Package())}
}

// Option changes the service NewServer registers.
type Option func(*service)

// WithClock makes SetTime read and set c instead of the guest's clock.
func WithClock(c Clock) Option { return func(s *service) { s.clock = c } }

// WithDataMount makes MountData mount and check with d instead of the
// guest's own volumes.
func WithDataMount(d *DataMount) Option { return func(s *service) { s.dataMount = d } }

// NewServer returns a gRPC server with GuestService registered. own is
// the build version Hello reports, normally version.Build(): "" for an
// unstamped build, which the host refuses.
func NewServer(own string, log *slog.Logger, opts ...Option) *grpc.Server {
	svc := &service{version: own, log: log, clock: systemClock{}}
	for _, o := range opts {
		o(svc)
	}
	if svc.dataMount == nil {
		svc.dataMount = NewDataMount(&guestmount.System{Log: log}, nil, log)
	}
	if svc.users == nil {
		svc.users = systemUsers(log)
	}
	if svc.loops == nil {
		svc.loops = SystemProcesses(log)
	}
	if svc.emptier == nil {
		svc.emptier = &guestusers.System{Log: log}
	}
	if svc.trust == nil {
		svc.trust = trust.NewInstaller(log)
	}
	if svc.openRoot == nil {
		svc.openRoot = func() (guestusers.Root, error) { return guestusers.OpenRoot(HomePath) }
	}
	watch := &linkWatch{loops: svc.loops, log: log}
	svc.shells = newShells(svc, watch, log)
	srv := grpc.NewServer(append(serverOptions(log), grpc.StatsHandler(watch))...)
	guestv1.RegisterGuestServiceServer(srv, svc)
	return srv
}

// MaxConcurrentStreams is the most calls wb-guestd serves at once on
// one connection: the 64 sessions and shells wb-hostd opens in one VM
// (S06-11-reconnect-and-recovery, "Reconnect"), and 16 for the unary
// calls next to them. It is per connection: what wb-hostd can make
// wb-guestd hold also depends on its connections per VM. On one
// connection, it bounds the streams that can each hold a message of up
// to SessionStartMaxRecvMsgSize and the decoded message (recvCodec
// decodes one such message at a time) (S04-08-records-and-bounds, row
// "RPCs from `wb-guestd`"; SEC13-bounded-resources). A call over it
// waits in wb-hostd's client until a stream ends.
const MaxConcurrentStreams = 64 + 16

// serverOptions are the receive caps of wb-guestd's server: the
// server's own cap and the log of its refusals, recvCodec's cap per
// message, and the cap of concurrent streams.
func serverOptions(log *slog.Logger) []grpc.ServerOption {
	capLog := recvCapLog{log: log}
	return []grpc.ServerOption{
		grpc.MaxRecvMsgSize(SessionStartMaxRecvMsgSize),
		grpc.MaxConcurrentStreams(MaxConcurrentStreams),
		grpc.StatsHandler(capLog),
		grpc.ChainStreamInterceptor(capLog.logStream),
		grpc.ForceServerCodecV2(newRecvCodec(log)),
	}
}

type service struct {
	guestv1.UnimplementedGuestServiceServer

	version   string
	log       *slog.Logger
	clock     Clock
	dataMount *DataMount
	users     *users.Manager
	loops     *procs.Loops
	emptier   users.Emptier
	openRoot  func() (guestusers.Root, error)
	helper    []string
	shells    *shell.Server
	trust     trustInstaller
	// shellConfig changes the shell server's Config before NewServer
	// makes it. Only tests set it (export_test.go).
	shellConfig func(*shell.Config)
	// ackWait is how long Session waits for the ack, AckWait when 0. Only
	// tests set it.
	ackWait time.Duration
}

// Hello reports wb-guestd's build version and the packages it serves.
func (s *service) Hello(ctx context.Context, _ *guestv1.HelloRequest) (*guestv1.HelloResponse, error) {
	from := "unknown"
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		from = p.Addr.String()
	}
	s.log.LogAttrs(ctx, slog.LevelInfo, "hello",
		slog.String("peer", from), slog.String("version", version.Label(s.version)))
	return &guestv1.HelloResponse{
		GuestdVersion:  s.version,
		ServedPackages: ServedPackages(),
	}, nil
}
