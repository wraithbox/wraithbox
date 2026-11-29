package handoff

import (
	"syscall"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// TestPeerCausedSendErrors makes a send on a real hand-off socketpair
// fail by what wb-netd does to its end, and sorts the error as a
// StreamReset's would be. Each is charged to wb-netd, never to the
// wb-proxyd that every VM shares (S07-20-handoff-sockets, "Who a
// failure is charged to"; SEC08-proj-isolation).
func TestPeerCausedSendErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		// peer does to wb-netd's end what makes the next send fail.
		peer func(t *testing.T, ours, theirs *fdchan.Channel, raw int)
	}{
		{"peer shut its read side", func(t *testing.T, _, _ *fdchan.Channel, raw int) {
			t.Helper()
			if err := syscall.Shutdown(raw, syscall.SHUT_RD); err != nil {
				t.Fatal(err)
			}
		}},
		{"peer closed after a read", func(t *testing.T, ours, theirs *fdchan.Channel, _ int) {
			t.Helper()
			if err := ours.Send([]byte("reset"), nil); err != nil {
				t.Fatal(err)
			}
			if _, err := theirs.Recv(); err != nil {
				t.Fatal(err)
			}
			_ = theirs.Close()
		}},
		{"peer closed", func(t *testing.T, _, theirs *fdchan.Channel, _ int) {
			t.Helper()
			_ = theirs.Close()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b, err := fdchan.Socketpair(egressmsg.MaxRecord)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := syscall.Dup(int(b.Fd()))
			if err != nil {
				t.Fatal(err)
			}
			ours, theirs := newChannel(t, a), newChannel(t, b)
			t.Cleanup(func() { _ = ours.Close(); _ = theirs.Close() })
			tc.peer(t, ours, theirs, raw)
			// The copy for Shutdown would keep wb-netd's end open.
			_ = syscall.Close(raw)
			err = ours.Send([]byte("reset"), nil)
			if err == nil {
				t.Fatal("the send succeeded")
			}
			c := resetUnsent(err)
			charge, ok := egressmsg.ClosedCharge(c.rule, string(c.check))
			if !ok || charge != egressmsg.ChargeNetd {
				t.Fatalf("send error %v sorts into %s %s, charged to %v (known %v), want wb-netd",
					err, c.rule, c.check, charge, ok)
			}
			t.Logf("send error %v: %s %s", err, c.rule, c.check)
		})
	}
}
