package guestd_test

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/hostservice"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
)

// TestSessionBounds: wb-guestd bounds a start as wb-hostd does, and
// serves more streams at once than the sessions and shells wb-hostd
// opens in one VM, so a unary call never waits behind them.
func TestSessionBounds(t *testing.T) {
	if guestd.MaxSessionArgs != hostservice.MaxSessionArgs ||
		guestd.MaxSessionArgBytes != hostservice.MaxSessionArgBytes ||
		guestd.MaxAgentEnv != hostservice.MaxAgentEnv {
		t.Errorf("start bounds %d, %d, %d, want wb-hostd's %d, %d, %d",
			guestd.MaxSessionArgs, guestd.MaxSessionArgBytes, guestd.MaxAgentEnv,
			hostservice.MaxSessionArgs, hostservice.MaxSessionArgBytes, hostservice.MaxAgentEnv)
	}
	if guestd.MaxConcurrentStreams <= shells.MaxPerVM {
		t.Errorf("MaxConcurrentStreams = %d, want more than wb-hostd's %d sessions and shells",
			guestd.MaxConcurrentStreams, shells.MaxPerVM)
	}
}

// heldSessions is a GuestService whose Session counts the calls it
// serves, and holds each until release is closed.
type heldSessions struct {
	guestv1.UnimplementedGuestServiceServer
	release chan struct{}
	active  atomic.Int32
	served  atomic.Int32
	mu      sync.Mutex
	most    int32
}

func (h *heldSessions) Session(grpc.BidiStreamingServer[guestv1.SessionRequest, guestv1.SessionResponse]) error {
	n := h.active.Add(1)
	h.served.Add(1)
	h.mu.Lock()
	h.most = max(h.most, n)
	h.mu.Unlock()
	<-h.release
	h.active.Add(-1)
	return nil
}

// waitServed waits until h served n calls.
func waitServed(t *testing.T, h *heldSessions, n int32) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); h.served.Load() < n; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d calls served, want %d", h.served.Load(), n)
		}
	}
}

// TestMaxConcurrentStreams: wb-guestd's server
// serves at most MaxConcurrentStreams calls at once on one connection,
// and serves the next once one ends.
func TestMaxConcurrentStreams(t *testing.T) {
	h := &heldSessions{release: make(chan struct{})}
	client := dial(t, guestd.NewServerFor(h, slog.New(slog.DiscardHandler)))
	// A first call has the client take the server's settings, and so its
	// cap of streams, before the rest open.
	if _, err := client.Hello(t.Context(), &guestv1.HelloRequest{}); err == nil {
		t.Fatal("Hello of the fake: no error")
	}
	for range guestd.MaxConcurrentStreams + 1 {
		go func() {
			stream, err := client.Session(t.Context())
			if err == nil {
				_, _ = stream.Recv()
			}
		}()
	}
	waitServed(t, h, guestd.MaxConcurrentStreams)
	time.Sleep(200 * time.Millisecond)
	if got := h.served.Load(); got != guestd.MaxConcurrentStreams {
		t.Fatalf("%d calls served at once, want %d", got, guestd.MaxConcurrentStreams)
	}
	close(h.release)
	waitServed(t, h, guestd.MaxConcurrentStreams+1)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.most > guestd.MaxConcurrentStreams {
		t.Errorf("%d calls served at once, want at most %d", h.most, guestd.MaxConcurrentStreams)
	}
}
