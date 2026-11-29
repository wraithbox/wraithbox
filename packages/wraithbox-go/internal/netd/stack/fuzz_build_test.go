package stack

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// FuzzLinkEndpointBuild is FuzzLinkEndpoint for the build VM's stack
// with a DialGuest in flight (S07-18-build-network): the stack's SYN to
// the guest's port 22 is out, and the guest answers with any frames. A
// TCP frame to port 0 is sent to the dial's port instead, and one with
// ACK and acknowledgment number 0 acknowledges the stack's SYN, so the
// fuzzer reaches the dial's own four-tuple and its handshake. The stack sends frames only to the
// guest's MAC or broadcast, ARP replies only for the gateway, and a
// SYN-ACK only on the dial's tuple, which a simultaneous open makes.
// DialGuest returns once its context ends.
func FuzzLinkEndpointBuild(f *testing.F) {
	tcp := func(src netip.Addr, srcPort, dstPort uint16, flags header.TCPFlags) []byte {
		return nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(src, nt.Gateway, uint8(header.TCPProtocolNumber),
			nt.TCPSegment(src, nt.Gateway, srcPort, dstPort, flags)))
	}
	seeds := [][3][]byte{
		{tcp(nt.Leased, sshPort, 0, header.TCPFlagSyn|header.TCPFlagAck), nil, nil},
		{tcp(nt.Leased, sshPort, 0, header.TCPFlagSyn), tcp(nt.Leased, sshPort, 0, header.TCPFlagAck), nil},
		{tcp(nt.Leased, sshPort, 0, header.TCPFlagRst|header.TCPFlagAck), tcp(nt.Leased, 40000, 80, header.TCPFlagSyn), nil},
		{tcp(nt.Leased, sshPort, 0, header.TCPFlagSyn|header.TCPFlagAck|header.TCPFlagFin), tcp(nt.Leased, sshPort, 0, header.TCPFlagFin), nil},
		{tcp(nt.Gateway, sshPort, 0, header.TCPFlagSyn|header.TCPFlagAck), tcp(public, sshPort, 0, header.TCPFlagSyn), nil},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1], s[2])
	}
	f.Fuzz(func(t *testing.T, a, b, c []byte) {
		sent, dialPort, _ := runBuildFrames(t, [][]byte{a, b, c}, 10*time.Millisecond)
		for _, frame := range sent {
			if err := checkSentBuild(frame, dialPort); err != "" {
				t.Fatalf("%s: %x", err, frame)
			}
		}
	})
}

// runBuildFrames runs a build stack, starts a DialGuest, and once its
// SYN is out feeds the frames, made to reach the dial by toDial. It
// waits up to wait for the dial, then ends it, and returns the frames
// the stack sent, the dial's port, and whether the dial connected.
func runBuildFrames(t *testing.T, frames [][]byte, wait time.Duration) (sent [][]byte, dialPort uint16, connected bool) {
	t.Helper()
	var mu sync.Mutex
	syn := make(chan header.TCP, 1)
	in := make(chan []byte, len(frames))
	m := &memTransport{in: in, out: func(f []byte) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, f)
		if h := sentTCP(f); h != nil && h.Flags() == header.TCPFlagSyn {
			select {
			case syn <- h:
			default:
			}
		}
	}, done: make(chan struct{})}
	s, err := New(buildConfig(), m, netd.Hooks{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		_ = s.Run(context.Background())
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dialed := make(chan struct{})
	go func() {
		defer close(dialed)
		if conn, _, err := s.DialGuest(ctx, sshPort); err == nil {
			connected = true
			_ = conn.Close()
		}
	}()
	var first header.TCP
	select {
	case first = <-syn:
	case <-time.After(5 * time.Second):
		t.Fatal("no SYN to the guest")
	}
	dialPort = first.SourcePort()
	for _, f := range frames {
		in <- toDial(f, dialPort, first.SequenceNumber()+1)
	}
	select {
	case <-dialed:
	case <-time.After(wait):
		cancel()
		<-dialed
	}
	close(in)
	<-ran
	mu.Lock()
	defer mu.Unlock()
	return sent, dialPort, connected
}

// toDial returns frame with its TCP segment sent to port when it was to
// port 0, and acknowledging ack when it has ACK and acknowledgment
// number 0, with the checksum made again. It changes a copy, since the
// fuzz engine owns its input. Any other frame is returned as it is.
func toDial(frame []byte, port uint16, ack uint32) []byte {
	frame = slices.Clone(frame)
	if len(frame) < header.EthernetMinimumSize+header.IPv4MinimumSize ||
		header.Ethernet(frame).Type() != header.IPv4ProtocolNumber {
		return frame
	}
	ip := header.IPv4(frame[header.EthernetMinimumSize:])
	if !ip.IsValid(len(ip)) || ip.TransportProtocol() != header.TCPProtocolNumber {
		return frame
	}
	h := header.TCP(ip.Payload())
	if len(h) < header.TCPMinimumSize || int(h.DataOffset()) < header.TCPMinimumSize ||
		int(h.DataOffset()) > len(h) || h.DestinationPort() != 0 {
		return frame
	}
	h.SetDestinationPort(port)
	if h.Flags().Contains(header.TCPFlagAck) && h.AckNumber() == 0 {
		h.SetAckNumber(ack)
	}
	h.SetChecksum(0)
	sum := header.PseudoHeaderChecksum(header.TCPProtocolNumber, ip.SourceAddress(), ip.DestinationAddress(), uint16(len(h)))
	sum = checksum.Checksum(h[h.DataOffset():], sum)
	h.SetChecksum(^h.CalculateChecksum(sum))
	return frame
}

// sentTCP returns the TCP header of an IPv4 frame, or nil.
func sentTCP(frame []byte) header.TCP {
	if len(frame) < header.EthernetMinimumSize+header.IPv4MinimumSize ||
		header.Ethernet(frame).Type() != header.IPv4ProtocolNumber {
		return nil
	}
	ip := header.IPv4(frame[header.EthernetMinimumSize:])
	if !ip.IsValid(len(ip)) || ip.TransportProtocol() != header.TCPProtocolNumber || len(ip.Payload()) < header.TCPMinimumSize {
		return nil
	}
	return header.TCP(ip.Payload())
}

// checkSentBuild is checkSent for the build stack: a SYN-ACK is allowed
// only from the gateway's dial port to the guest's port 22. Every other
// check of checkSent, the MAC addresses first, still applies to it.
func checkSentBuild(frame []byte, dialPort uint16) string {
	if err := checkSent(frame); err != "a SYN-ACK" {
		return err
	}
	h := sentTCP(frame)
	ip := header.IPv4(frame[header.EthernetMinimumSize:])
	if ip.SourceAddress() != tcpip.AddrFrom4(nt.Gateway.As4()) || ip.DestinationAddress() != tcpip.AddrFrom4(nt.Leased.As4()) ||
		h.SourcePort() != dialPort || h.DestinationPort() != sshPort {
		return "a SYN-ACK off the dial's tuple"
	}
	return ""
}

// TestRunBuildFrames checks FuzzLinkEndpointBuild's harness: the
// guest's SYN-ACK to port 0 reaches the dial, which connects, and a
// guest SYN to the gateway's port 80 is reset.
func TestRunBuildFrames(t *testing.T) {
	synAck := nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(nt.Leased, nt.Gateway, uint8(header.TCPProtocolNumber),
		nt.TCPSegment(nt.Leased, nt.Gateway, sshPort, 0, header.TCPFlagSyn|header.TCPFlagAck)))
	syn80 := nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(nt.Leased, nt.Gateway, uint8(header.TCPProtocolNumber),
		nt.TCPSegment(nt.Leased, nt.Gateway, 40000, 80, header.TCPFlagSyn)))
	sent, _, connected := runBuildFrames(t, [][]byte{synAck, syn80}, 5*time.Second)
	if !connected {
		t.Fatal("the dial didn't connect")
	}
	for _, f := range sent {
		if h := sentTCP(f); h != nil && h.DestinationPort() == 40000 && h.Flags().Contains(header.TCPFlagRst) {
			return
		}
	}
	t.Fatal("no reset for the guest's SYN to port 80")
}
