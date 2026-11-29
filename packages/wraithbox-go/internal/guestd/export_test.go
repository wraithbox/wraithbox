package guestd

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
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

// NewServerFor returns a gRPC server with wb-guestd's receive caps and
// svc registered, for the tests of a call wb-guestd doesn't serve yet.
func NewServerFor(svc guestv1.GuestServiceServer, log *slog.Logger) *grpc.Server {
	srv := grpc.NewServer(serverOptions(log)...)
	guestv1.RegisterGuestServiceServer(srv, svc)
	return srv
}
