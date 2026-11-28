package handoff_test

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// TestSendLate checks that a name report the socket takes, but that
// returns after the context's deadline on the Sender's clock, fails
// (S07-05-stream-hand-off, "Transport", I736). The socket moves the
// clock inside Send, so no timer decides the outcome: the test fails on
// a Sender that reads only ctx.Err() after the send. Streams go through
// the same send.
func TestSendLate(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(1_000_000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	s := handoff.New(handoff.Config{Own: nt.Own, Log: slog.New(slog.DiscardHandler), Now: now})
	t.Cleanup(s.Close)
	conn := nt.NewConn()
	s.Replace(conn, 1, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	name, addr := nt.Name("api.example.com"), netip.MustParseAddr("198.18.0.1")
	if err := s.Report(ctx, name, addr); err != nil {
		t.Fatalf("on-time report: %v", err)
	}
	conn.DuringSend(func() {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Hour)
	})
	if err := s.Report(ctx, name, addr); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late report: %v, want context.DeadlineExceeded", err)
	}
}
