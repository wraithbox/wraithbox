package handoff

import (
	"os"
	"syscall"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// The cases of S07-20-handoff-sockets and S07-21-vm-end that are
// wb-proxyd's: the socket number, the closes it reports and those it
// doesn't, and the end exchange.

// bareVM is addVMWith that keeps no other copy of wb-netd's end, so
// closing the channel it returns closes wb-netd's end.
func (h *harness) bareVM(vm string, gen, number uint64) *fdchan.Channel {
	h.t.Helper()
	a, b, err := fdchan.Socketpair(egressmsg.MaxRecord)
	if err != nil {
		h.t.Fatal(err)
	}
	h.send(numberedSocket(vm, gen, number), a)
	ch := newChannel(h.t, b)
	h.t.Cleanup(func() { _ = ch.Close() })
	checkVersion(h.t, ch)
	_ = a.Close()
	if err := ch.Send(hostversion.Record(testVersion), nil); err != nil {
		h.t.Fatal(err)
	}
	if ack := h.recvHostd().GetHandoffSocketAck(); ack.GetNumber() != number {
		h.t.Fatalf("HandoffSocketAck = %v, want number %d", ack, number)
	}
	return ch
}

// fullSocket returns wb-proxyd's end of a datagram socketpair whose
// other end has no room left, so wb-proxyd's first send on it fails.
func fullSocket(t *testing.T) *os.File {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fds[1]) })
	if err := syscall.SetNonblock(fds[0], true); err != nil {
		t.Fatal(err)
	}
	// Large datagrams first, then one-byte ones for the room left.
	for _, size := range []int{1024, 1} {
		for i := 0; ; i++ {
			if err := syscall.Sendto(fds[0], make([]byte, size), 0, nil); err != nil {
				break
			}
			if i > 1<<20 {
				t.Fatal("the socket never filled")
			}
		}
	}
	a := os.NewFile(uintptr(fds[0]), "full")
	t.Cleanup(func() { _ = a.Close() })
	return a
}

// TestHandoffSocketNumberRefused sends a HandoffSocket whose number isn't
// above the one held for the VM: a repeat and a lower one. Each is
// refused with handoff-socket-refused and the check number, and ends
// the control channel (S07-05-stream-hand-off, "From `wb-hostd`").
func TestHandoffSocketNumberRefused(t *testing.T) {
	for _, tc := range []struct {
		name   string
		number uint64
	}{
		{"the number held", 10},
		{"a lower number", 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, DefaultCaps())
			h.start()
			h.addVMWith(numberedSocket("work", genA, 10))
			a, b := socketpair(t, syscall.SOCK_DGRAM)
			defer func() { _ = b.Close() }()
			h.send(numberedSocket("work", genA, tc.number), a)
			_ = a.Close()
			h.expectEvent("work", RuleHandoffSocketRefused, CheckNumber)
			h.expectLog(`"rule":"handoff-socket-refused"`, `"check":"number"`, `"held_number":10`)
			h.expectServeEnded()
		})
	}
}

// TestPeerClosedReported closes wb-netd's end of a socket. wb-proxyd
// closes the socket and its streams and reports it once with
// handoff-socket-ended, peer-closed and the socket's number. VM B's
// socket goes on (S07-20-handoff-sockets, "Closing a socket").
func TestPeerClosedReported(t *testing.T) {
	h, _, b := twoVMs(t, DefaultCaps())
	a := h.bareVM("work", genA, lastNumber.Add(1))
	_ = a.Close()
	h.expectEvent("work", RuleHandoffSocketEnded, egressmsg.CheckPeerClosed)
	closed := h.recvHostd().GetHandoffSocketClosed()
	if closed.GetVm() != "work" || closed.GetGeneration() != genA || closed.GetNumber() == 0 ||
		closed.GetRule() != RuleHandoffSocketEnded || closed.GetCheck() != string(egressmsg.CheckPeerClosed) {
		t.Fatalf("HandoffSocketClosed = %v", closed)
	}
	b.report("b.example.org", wire(2))
	b.stream(genB, wire(2), 443, 1)
	if s := h.expectStream(); s.VM != "isolated" {
		t.Fatalf("VM B's stream = %+v", s)
	}
}

// TestReplacedSendsNoClosed replaces a VM's socket and then closes
// wb-netd's end of the old one. The replaced socket sends no
// HandoffSocketClosed: the next message to wb-hostd is the PolicyAck
// that follows (S07-20-handoff-sockets, "Closing a socket").
func TestReplacedSendsNoClosed(t *testing.T) {
	h, a, _ := twoVMs(t, DefaultCaps())
	h.addVM("work", genA)
	a.expectEnded()
	_ = a.ch.Close()
	h.sendPayload(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PolicyChange{
		PolicyChange: &egressv1.PolicyChange{Vm: "isolated", Sequence: 2},
	}}, policyProto(1, endpoint("b.example.org", 443)))
	if m := h.recvHostd(); m.GetPolicyAck() == nil {
		t.Fatalf("sent %v, want the PolicyAck and no notice for the replaced socket", m)
	}
}

// TestVersionRecordUnsent gives wb-proxyd a socket whose other end has
// no room, so its version record can't be sent. wb-proxyd closes the
// socket and sends HandoffSocketClosed with handoff-socket-ended and
// version-record in place of the HandoffSocketAck, and the control
// channel goes on (S07-20-handoff-sockets, "`wb-proxyd`'s end").
func TestVersionRecordUnsent(t *testing.T) {
	h := newHarness(t, DefaultCaps())
	h.start()
	h.send(numberedSocket("work", genA, 20), fullSocket(t))
	closed := h.recvHostd().GetHandoffSocketClosed()
	if closed.GetVm() != "work" || closed.GetNumber() != 20 || closed.GetRule() != RuleHandoffSocketEnded ||
		closed.GetCheck() != string(egressmsg.CheckVersionRecord) {
		t.Fatalf("HandoffSocketClosed = %v, want handoff-socket-ended version-record for number 20", closed)
	}
	h.expectEvent("work", RuleHandoffSocketEnded, egressmsg.CheckVersionRecord)
	h.addVMWith(numberedSocket("work", genA, 21))
}

// end sends a HandoffSocketEnd and checks the HandoffSocketEnded that
// answers it echoes its four values, with the sequence 0.
func (h *harness) end(vm string, gen, number uint64, stop bool) {
	h.t.Helper()
	h.send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_HandoffSocketEnd{
		HandoffSocketEnd: &egressv1.HandoffSocketEnd{Vm: vm, Generation: gen, Number: number, Stop: stop},
	}}, nil)
	got := h.recvHostd().GetHandoffSocketEnded()
	if got.GetVm() != vm || got.GetGeneration() != gen || got.GetNumber() != number || got.GetStop() != stop ||
		got.GetSequence() != 0 {
		h.t.Fatalf("HandoffSocketEnded = %v, want %s %d %d stop %v", got, vm, gen, number, stop)
	}
}

// TestHandoffSocketEnd checks the end exchange of S07-21-vm-end: an end
// closes the VM's socket of the generation at or below its number, with
// its streams and with no HandoffSocketClosed, and is answered. So is
// an end that covers no socket held: one below the number held, one
// for a socket that closed, and one after a refused start. A socket end
// and a stop end for the same number each get their own answer, and the
// control channel goes on.
func TestHandoffSocketEnd(t *testing.T) {
	h := newHarness(t, DefaultCaps())
	h.start()
	h.policy("work", 1, policyProto(1, endpoint("a.example.com", 443)))
	h.policy("isolated", 1, policyProto(1, endpoint("b.example.org", 443)))
	a := h.addVMWith(numberedSocket("work", genA, 30))
	b := h.addVMWith(numberedSocket("isolated", genB, 31))

	// Below the number held: the socket stays.
	h.end("work", genA, 29, false)
	a.barrier()
	// Another generation: the socket stays.
	h.end("work", genA-1, 30, false)
	a.barrier()

	a.report("a.example.com", wire(1))
	open := a.stream(genA, wire(1), 443, 1)
	h.expectStream()
	h.end("work", genA, 30, false)
	a.expectEnded()
	expectEOF(t, open)
	h.expectLog(`"rule":"handoff-socket-end"`, `"vm":"work"`, `"closed_number":30`)
	// The socket closed: the stop end for its number is answered too.
	h.end("work", genA, 30, true)

	// A start whose socket failed its version record, then a socket end
	// and a stop end for its number.
	h.send(numberedSocket("work", genA+1, 32), fullSocket(t))
	if closed := h.recvHostd().GetHandoffSocketClosed(); closed.GetNumber() != 32 {
		t.Fatalf("HandoffSocketClosed = %v, want number 32", closed)
	}
	h.end("work", genA+1, 32, false)
	h.end("work", genA+1, 32, true)

	// A generation that never held a socket, as after a refused start.
	h.end("work", genA+2, 33, true)

	// VM B's socket went on through all of it.
	b.report("b.example.org", wire(2))
	b.stream(genB, wire(2), 443, 1)
	if s := h.expectStream(); s.VM != "isolated" {
		t.Fatalf("VM B's stream = %+v", s)
	}
	h.policy("isolated", 2, policyProto(1, endpoint("b.example.org", 443)))
}
