package hostlink_test

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/hostlink"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// TestWriteLate checks that a write the channel takes, but that returns
// after the context's deadline on the writer's clock, fails
// (S04-08-records-and-bounds, "Accounting records", I736). The channel
// moves the clock inside Send, so no timer decides the outcome: the test
// fails on a writer that reads only ctx.Err() after the send.
func TestWriteLate(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(1_000_000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	conn := nt.NewConn()
	a, err := hostlink.NewAccounting(hostlink.AccountingConfig{
		Conn: conn, Own: nt.Own, Log: slog.New(slog.DiscardHandler), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	addr := netip.MustParseAddr("198.18.0.1")
	if err := a.Release(ctx, addr); err != nil {
		t.Fatalf("on-time write: %v", err)
	}
	conn.DuringSend(func() {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Hour)
	})
	if err := a.Release(ctx, addr); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late write: %v, want context.DeadlineExceeded", err)
	}
}
