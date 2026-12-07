package guestd

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/trust"
)

// TrustInstallFunc is a fake trust installer for the tests of
// InstallTrust.
type TrustInstallFunc func(ctx context.Context, ders [][]byte) *trust.Refusal

// Install calls f.
func (f TrustInstallFunc) Install(ctx context.Context, ders [][]byte) *trust.Refusal {
	return f(ctx, ders)
}

// WithTrustInstaller makes InstallTrust install with f instead of the
// guest's trust directory, which only these tests change.
func WithTrustInstaller(f TrustInstallFunc) Option { return func(s *service) { s.trust = f } }

// WithShellConfig makes NewServer change the shell server's Config with
// f before it makes the server, so a test can run its own helper as its
// own user, with fakes for the users and the mount.
func WithShellConfig(f func(*shell.Config)) Option {
	return func(s *service) { s.shellConfig = f }
}

// WithAckWait makes Session wait d for the ack instead of AckWait.
func WithAckWait(d time.Duration) Option { return func(s *service) { s.ackWait = d } }

// RecvCodec is wb-guestd's receive codec, for the test of its slot for
// large messages.
type RecvCodec = recvCodec

// NewRecvCodec returns wb-guestd's receive codec.
func NewRecvCodec(log *slog.Logger) *RecvCodec { return newRecvCodec(log) }

// HoldLargeSlot takes the codec's slot for a message over
// MaxRecvMsgSize, as a decode of one does, and returns its release.
func (c *recvCodec) HoldLargeSlot() (release func()) {
	c.large <- struct{}{}
	return func() { <-c.large }
}

// NewServerFor returns a gRPC server with wb-guestd's receive caps and
// svc registered, for the tests of a call wb-guestd doesn't serve yet.
func NewServerFor(svc guestv1.GuestServiceServer, log *slog.Logger) *grpc.Server {
	srv := grpc.NewServer(serverOptions(log)...)
	guestv1.RegisterGuestServiceServer(srv, svc)
	return srv
}
