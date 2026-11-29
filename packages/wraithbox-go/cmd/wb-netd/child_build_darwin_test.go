package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/header"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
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
	c.control.Send(&egressv1.HostdToNetd{Kind: &egressv1.HostdToNetd_BuildConnect{
		BuildConnect: &egressv1.BuildConnect{Vm: egressmsg.BuildVM, Generation: generation},
	}}, nil)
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
	c.control.Hello()
	m := egressmsg.NewNetdStart(egressmsg.BuildVM, testGen, testLink())
	m.Mode = egressv1.Mode_MODE_BUILD
	withPayload(t, c.control, &egressv1.HostdToNetd{Kind: &egressv1.HostdToNetd_NetdStart{NetdStart: m}},
		&egressv1.NetdStartPayload{})
	c.accounting.Hello()

	// The answer comes from Serve, which starts after the link opens:
	// a frame sent before that would be dropped with link-not-started.
	c.buildConnect(testGen + 1)
	r, err := c.control.Recv(10 * time.Second)
	if err != nil {
		t.Fatalf("no answer to a BuildConnect of another generation: %v\n%s", err, c.stderr.String())
	}
	failed, ref := egressmsg.DecodeNetdToHostd(r.Record, r.File != nil)
	if ref != nil || failed.GetBuildConnectFailed().GetRule() != egressmsg.RuleBuildConnectRefused {
		t.Fatalf("answer %v, %v, want BuildConnectFailed with build-connect-refused\n%s", failed, ref, c.stderr.String())
	}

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
