//go:build !windows

// Not on Windows: the stream's ends are files made from loopback TCP
// connections, and Go's net.FileConn doesn't support Windows.

package handoff

import (
	"log/slog"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// TestStreamLate checks that a stream the socket takes, but whose send
// returns after SendTimeout on the Sender's clock, resets the guest
// connection with handoff-send-failed and leaves no stream on the
// socket (S07-05-stream-hand-off, "Transport", I736). The socket moves
// the clock inside Send, so no timer decides the outcome.
func TestStreamLate(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(1_000_000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	ev := &nt.Events{}
	s := New(Config{
		Own: nt.Own, Log: slog.New(slog.DiscardHandler), Events: ev, Now: now,
		StreamPair: loopbackPair(t),
	})
	t.Cleanup(s.Close)
	conn := nt.NewConn()
	s.Replace(conn, 1, 1)
	conn.DuringSend(func() {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(SendTimeout)
	})
	ours, _ := nt.TCPPair(t)
	addr := netip.MustParseAddr("198.18.0.9")
	s.HandOffStream(ours, netd.NamedFlow{
		Guest: netip.MustParseAddrPort("10.0.2.15:50000"), Dest: netip.AddrPortFrom(addr, 443),
		Name: nt.Name("example.com"),
	})
	if n := s.Recorder().Count(netd.RuleHandoffSendFailed); n != 1 {
		t.Fatalf("%d handoff-send-failed records, want 1", n)
	}
	if got := ev.List(); len(got) != 1 || got[0].Decision != netd.Reset || got[0].Rule != netd.RuleHandoffSendFailed {
		t.Fatalf("events %+v, want one handoff-send-failed reset", got)
	}
	s.mu.Lock()
	sock := s.sock
	s.mu.Unlock()
	sock.mu.Lock()
	left := len(sock.streams)
	sock.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d streams left on the socket after a late send", left)
	}
}

// loopbackPair is a StreamPair over a loopback TCP connection, whose
// ends are stream sockets as the socketpair's are.
func loopbackPair(t *testing.T) func() (*os.File, *os.File, error) {
	return func() (*os.File, *os.File, error) {
		a, b := nt.TCPPair(t)
		fa, err := a.File()
		if err != nil {
			return nil, nil, err
		}
		fb, err := b.File()
		if err != nil {
			_ = fa.Close()
			return nil, nil, err
		}
		_ = a.Close()
		_ = b.Close()
		return fa, fb, nil
	}
}
