package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/header"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// tcpTo returns the TCP header of an IPv4 frame to the guest, or nil.
func tcpTo(frame []byte) header.TCP {
	if len(frame) < header.EthernetMinimumSize+header.IPv4MinimumSize ||
		header.Ethernet(frame).Type() != header.IPv4ProtocolNumber {
		return nil
	}
	ip := header.IPv4(frame[header.EthernetMinimumSize:])
	if ip.TransportProtocol() != header.TCPProtocolNumber || len(ip.Payload()) < header.TCPMinimumSize {
		return nil
	}
	return header.TCP(ip.Payload())
}

// buildConnect asks the child for one build connection.
func (c *child) buildConnect(generation uint64) {
	c.t.Helper()
	c.buildConnectVM(egressmsg.BuildVM, generation)
}

// buildConnectVM asks the child for one build connection to vm.
func (c *child) buildConnectVM(vm string, generation uint64) {
	c.t.Helper()
	c.control.Send(&egressv1.HostdToNetd{Kind: &egressv1.HostdToNetd_BuildConnect{
		BuildConnect: &egressv1.BuildConnect{Vm: vm, Generation: generation},
	}}, nil)
}

// wantConnectRefused reads a BuildConnectFailed with
// build-connect-refused from the control channel.
func (c *child) wantConnectRefused() {
	c.t.Helper()
	r, err := c.control.Recv(childWait)
	if err != nil {
		c.t.Fatalf("no answer to the BuildConnect: %v\n%s", err, c.stderr.String())
	}
	failed, ref := egressmsg.DecodeNetdToHostd(r.Record, r.File != nil)
	if ref != nil || failed.GetBuildConnectFailed().GetRule() != egressmsg.RuleBuildConnectRefused {
		c.t.Fatalf("answer %v, %v, want BuildConnectFailed with build-connect-refused\n%s", failed, ref, c.stderr.String())
	}
}

// noTCP fails when the guest receives a TCP segment within wait.
func (c *child) noTCP(wait time.Duration) {
	c.t.Helper()
	buf := make([]byte, 1<<16)
	if err := c.guest.SetReadDeadline(time.Now().Add(wait)); err != nil {
		c.t.Fatal(err)
	}
	for {
		n, err := c.guest.Read(buf)
		if err != nil {
			return
		}
		if h := tcpTo(buf[:n]); h != nil {
			c.t.Fatalf("the guest got a TCP segment to port %d with %v", h.DestinationPort(), h.Flags())
		}
	}
}

// TestChildSessionRefusesBuild runs a session VM's wb-netd, started
// with no mode and with a mode this build doesn't know, and asks it for
// the build connection (S07-18-build-network, SEC08-proj-isolation). It
// answers BuildConnectFailed with build-connect-refused, sends the guest
// no SYN, and puts the refusal on its event channel.
func TestChildSessionRefusesBuild(t *testing.T) {
	for name, mode := range map[string]egressv1.Mode{
		"no mode":      egressv1.Mode_MODE_UNSPECIFIED,
		"unknown mode": egressv1.Mode(7),
	} {
		t.Run(name, func(t *testing.T) {
			c := startChild(t)
			c.startMode(mode)
			c.buildConnectVM(testVM, testGen)
			c.wantConnectRefused()
			c.noTCP(time.Second)
			_ = c.controlCh.Close()
			if code, stderr := c.wait(); code != 0 {
				t.Fatalf("exit %d\n%s", code, stderr)
			}
			if runs := c.runs(); runs[string(netd.RuleBuildConnectRefused)] != 1 {
				t.Fatalf("runs %v, want 1 of %s\n%s", runs, netd.RuleBuildConnectRefused, c.stderr.String())
			}
		})
	}
}

// TestChildBuild runs the build VM's wb-netd (S07-18-build-network,
// C01-network-and-dns, "The build VM's network"): it starts in build
// mode with no policy, refuses a BuildConnect of another generation,
// resets the guest's connection to a public address with
// build-egress-refused, and for a BuildConnect of its generation sends
// the guest a SYN to port 22. It has no event channel, so it logs its
// events, and it exits 0 when wb-hostd closes the control channel.
func TestChildBuild(t *testing.T) {
	c := startChild(t)
	c.hello(c.control, "control channel")
	m := egressmsg.NewNetdStart(egressmsg.BuildVM, testGen, testLink())
	m.Mode = egressv1.Mode_MODE_BUILD
	withPayload(t, c.control, &egressv1.HostdToNetd{Kind: &egressv1.HostdToNetd_NetdStart{NetdStart: m}},
		&egressv1.NetdStartPayload{})
	c.hello(c.accounting, "accounting channel")

	// The answer comes from Serve, which starts after the link opens:
	// a frame sent before that would be dropped with link-not-started.
	c.buildConnect(testGen + 1)
	c.wantConnectRefused()

	public := netip.MustParseAddr("192.0.2.80")
	c.send(nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(nt.Leased, public, uint8(header.TCPProtocolNumber),
		nt.TCPSegment(nt.Leased, public, 40000, 443, header.TCPFlagSyn))))
	rst := c.receive(func(f []byte) bool { return tcpTo(f) != nil })
	if tcpTo(rst).Flags()&header.TCPFlagRst == 0 {
		t.Fatalf("the guest's SYN to %s got %v, want a reset", public, tcpTo(rst).Flags())
	}

	c.buildConnect(testGen)
	syn := c.receive(func(f []byte) bool {
		h := tcpTo(f)
		return h != nil && h.Flags()&header.TCPFlagSyn != 0
	})
	if port := tcpTo(syn).DestinationPort(); port != buildPort {
		t.Fatalf("wb-netd sent a SYN to port %d, want %d", port, buildPort)
	}

	_ = c.controlCh.Close()
	code, stderr := c.wait()
	for _, want := range []string{
		`"mode":"build"`, `"rule":"build-egress-refused"`, `"rule":"build-connect-refused"`,
		"netd event of the build VM, which has no event channel, not sent", `"rule":"netd-stopped"`,
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("exit %d, standard error lacks %s\n%s", code, want, stderr)
		}
	}
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, stderr)
	}
}
