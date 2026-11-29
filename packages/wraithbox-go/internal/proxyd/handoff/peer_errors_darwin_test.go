package handoff

import (
	"syscall"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// peerAct does to wb-netd's end of a hand-off socket what makes
// wb-proxyd's next send on it fail. raw is a copy of wb-netd's
// descriptor, closed after the act.
type peerAct func(t *testing.T, ours, theirs *fdchan.Channel, raw int)

func shutRead(t *testing.T, _, _ *fdchan.Channel, raw int) {
	t.Helper()
	if err := syscall.Shutdown(raw, syscall.SHUT_RD); err != nil {
		t.Fatal(err)
	}
}

func closeAfterRead(t *testing.T, ours, theirs *fdchan.Channel, _ int) {
	t.Helper()
	if err := ours.Send([]byte("reset"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.Recv(); err != nil {
		t.Fatal(err)
	}
	_ = theirs.Close()
}

func closePeer(_ *testing.T, _, theirs *fdchan.Channel, _ int) {
	_ = theirs.Close()
}

// peerSendError makes a real hand-off socketpair, lets act work on
// wb-netd's end, and returns the error of wb-proxyd's next send.
func peerSendError(t *testing.T, act peerAct) error {
	t.Helper()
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
	act(t, ours, theirs, raw)
	// The copy would keep wb-netd's end open.
	_ = syscall.Close(raw)
	err = ours.Send([]byte("reset"), nil)
	if err == nil {
		t.Fatal("the send succeeded")
	}
	return err
}

// TestPeerCausedSendErrors makes a send on a real hand-off socketpair
// fail by what wb-netd does to its end, and sorts the error as a
// StreamReset's would be. Each is charged to wb-netd, never to the
// wb-proxyd that every VM shares (S07-20-handoff-sockets, "Who a
// failure is charged to"; SEC08-proj-isolation).
func TestPeerCausedSendErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		act  peerAct
	}{
		{"peer shut its read side", shutRead},
		{"peer closed after a read", closeAfterRead},
		{"peer closed", closePeer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := peerSendError(t, tc.act)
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
