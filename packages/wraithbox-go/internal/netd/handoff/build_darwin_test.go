package handoff_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

var buildFlow = netd.Flow{
	Guest: netip.MustParseAddrPort("192.168.127.2:22"), Dest: netip.MustParseAddrPort("192.168.127.1:40000"),
}

// newBuild returns a Build whose Dial returns dial's connection, or err.
func newBuild(t *testing.T, conn netd.StreamConn, err error, hold time.Duration) *handoff.Build {
	t.Helper()
	b, nErr := handoff.NewBuild(handoff.BuildConfig{
		Dial: func(context.Context) (netd.StreamConn, netd.Flow, error) {
			if err != nil {
				return nil, netd.Flow{}, err
			}
			return conn, buildFlow, nil
		},
		Log:        quiet,
		StreamHold: hold,
	})
	if nErr != nil {
		t.Fatal(nErr)
	}
	return b
}

// takeEnd is a send that keeps a connection over its own copy of the
// end, as wb-hostd's receive of the message does.
func takeEnd(t *testing.T, got chan<- net.Conn) func(theirs *os.File) error {
	return func(theirs *os.File) error {
		c, err := net.FileConn(theirs)
		if err != nil {
			return err
		}
		t.Cleanup(func() { _ = c.Close() })
		got <- c
		return nil
	}
}

// TestBuildRelay checks the build connection's relay
// (S07-18-build-network, "The connection"): the sshd's bytes and FIN
// reach wb-hostd's end, wb-hostd's bytes reach the guest, and its close
// gives the guest a FIN.
func TestBuildRelay(t *testing.T) {
	ours, guest := nt.TCPPair(t)
	b := newBuild(t, ours, nil, 0)
	got := make(chan net.Conn, 1)
	if err := b.ConnectBuild(t.Context(), takeEnd(t, got)); err != nil {
		t.Fatal(err)
	}
	hostd := <-got
	exchange(t, guest, hostd)
	_ = hostd.Close()
	if err := guestEnd(t, guest); !errors.Is(err, io.EOF) {
		t.Fatalf("the guest's end is %v, want EOF", err)
	}
	if n := b.Recorder().Count(netd.RuleStreamHoldExpired); n != 0 {
		t.Fatalf("stream-hold-expired count %d, want 0", n)
	}
}

// TestBuildRelayHold checks that wb-netd keeps its copy of wb-hostd's
// end until the hold deadline when wb-hostd closes without a byte
// (StreamHoldTimeout, I637): the guest's FIN comes only then.
func TestBuildRelayHold(t *testing.T) {
	const hold = 300 * time.Millisecond
	ours, guest := nt.TCPPair(t)
	b := newBuild(t, ours, nil, hold)
	got := make(chan net.Conn, 1)
	start := time.Now()
	if err := b.ConnectBuild(t.Context(), takeEnd(t, got)); err != nil {
		t.Fatal(err)
	}
	_ = (<-got).Close()
	if err := guestEnd(t, guest); !errors.Is(err, io.EOF) {
		t.Fatalf("the guest's end is %v, want EOF", err)
	}
	if elapsed := time.Since(start); elapsed < hold {
		t.Fatalf("the guest's FIN came after %v, before the hold deadline %v", elapsed, hold)
	}
	if n := b.Recorder().Count(netd.RuleStreamHoldExpired); n != 1 {
		t.Fatalf("stream-hold-expired count %d, want 1", n)
	}
}

// TestBuildConnectFails checks each try that fails: a dial error comes
// back without a send, and a send that fails closes the guest's
// connection and the end, so a failed try leaves nothing open.
func TestBuildConnectFails(t *testing.T) {
	t.Run("dial", func(t *testing.T) {
		dialErr := errors.New("connection refused")
		b := newBuild(t, nil, dialErr, 0)
		err := b.ConnectBuild(t.Context(), func(*os.File) error {
			t.Fatal("send called after a failed dial")
			return nil
		})
		if !errors.Is(err, dialErr) {
			t.Fatalf("ConnectBuild = %v, want the dial's error", err)
		}
	})
	t.Run("send", func(t *testing.T) {
		ours, guest := nt.TCPPair(t)
		b := newBuild(t, ours, nil, 0)
		sendErr := errors.New("send failed")
		var sent *os.File
		err := b.ConnectBuild(t.Context(), func(theirs *os.File) error {
			sent = theirs
			return sendErr
		})
		if !errors.Is(err, sendErr) {
			t.Fatalf("ConnectBuild = %v, want the send's error", err)
		}
		if err := guestEnd(t, guest); !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
			t.Fatalf("the guest's end is %v, want its close", err)
		}
		if _, err := sent.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("the end's Stat = %v, want it closed", err)
		}
	})
}

// TestNewBuildRefuses: a Build needs its Dial.
func TestNewBuildRefuses(t *testing.T) {
	if _, err := handoff.NewBuild(handoff.BuildConfig{}); err == nil {
		t.Fatal("NewBuild took no Dial")
	}
}
