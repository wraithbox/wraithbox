package stack

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// sshPort is the guest port the build connection goes to.
const sshPort = 22

func buildConfig() netd.Config {
	cfg := nt.Config()
	cfg.Build = true
	return cfg
}

// listen makes the guest listen on port.
func (g *guest) listen(t *testing.T, port uint16) *gonet.TCPListener {
	t.Helper()
	l, err := gonet.ListenTCP(g.s, tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4(nt.Leased.As4()), Port: port}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// TestBuildEgressRefused is C01's egress refusals of the build VM
// (S07-18-build-network, SEC05-default-deny): every TCP connection the
// guest opens is reset at its first SYN, to a raw address, the gateway
// and a synthetic address, with build-egress-refused, and no hook is
// asked. A DNS query is dropped with the same rule.
func TestBuildEgressRefused(t *testing.T) {
	for _, dest := range []netip.AddrPort{
		netip.AddrPortFrom(public, 443),
		netip.AddrPortFrom(nt.Gateway, 53),
		netip.AddrPortFrom(nt.Gateway, 80),
		netip.AddrPortFrom(synthetic, 443),
		netip.AddrPortFrom(otherHost, 22),
	} {
		t.Run(dest.String(), func(t *testing.T) {
			g := newGuest(t)
			h := g.attach(t, buildConfig(), netd.Hooks{})
			if _, err := g.dial(dest); !isRefused(err) {
				t.Fatalf("dial = %v, want refused", err)
			}
			if n := g.synCount(dest); n != 1 {
				t.Errorf("the guest sent %d SYNs, want 1", n)
			}
			if n := h.s.Recorder().Count(netd.RuleBuildEgressRefused); n != 1 {
				t.Errorf("build-egress-refused count %d, want 1", n)
			}
		})
	}
	t.Run("DNS over UDP", func(t *testing.T) {
		h := start(t, buildConfig(), netd.Hooks{}, nil)
		h.send(nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(nt.Leased, nt.Gateway, uint8(header.UDPProtocolNumber), nt.UDP(5353, 53, []byte("q")))))
		h.waitRule(netd.RuleBuildEgressRefused)
		h.quiet()
	})
}

// TestBuildPing checks that the build VM's stack still answers a ping
// to the gateway, as S07-02-packet-path, "Link filter", lets through.
func TestBuildPing(t *testing.T) {
	h := start(t, buildConfig(), netd.Hooks{}, nil)
	h.send(nt.FromGuest(uint16(header.IPv4ProtocolNumber), nt.IPv4(nt.Leased, nt.Gateway, uint8(header.ICMPv4ProtocolNumber), nt.ICMP(header.ICMPv4Echo, 0))))
	reply := header.IPv4(h.receive()[header.EthernetMinimumSize:])
	if reply.TransportProtocol() != header.ICMPv4ProtocolNumber || header.ICMPv4(reply.Payload()).Type() != header.ICMPv4EchoReply {
		t.Fatalf("reply %x", []byte(reply))
	}
}

// TestNewRefusesBuildHooks: New refuses build mode with any hook that
// would serve egress.
func TestNewRefusesBuildHooks(t *testing.T) {
	for name, hooks := range map[string]netd.Hooks{
		"stream":         {Stream: policy(func(netd.Flow) netd.StreamDecision { return netd.StreamDecision{} })},
		"DNS over TCP":   {DNSOverTCP: make(sink)},
		"DNS over UDP":   {DNSOverUDP: echoUDP{}},
		"all of them":    {Stream: policy(nil), DNSOverTCP: make(sink), DNSOverUDP: echoUDP{}},
		"just DNS hooks": {DNSOverTCP: make(sink), DNSOverUDP: echoUDP{}},
	} {
		t.Run(name, func(t *testing.T) {
			m := &memTransport{in: make(chan []byte), out: func([]byte) {}, done: make(chan struct{})}
			if _, err := New(buildConfig(), m, hooks); err == nil {
				t.Fatal("New took build mode with a hook")
			}
			select {
			case <-m.done:
			default:
				t.Fatal("the transport is open")
			}
		})
	}
}

// TestDialGuestSessionRefused is C01's refusal for a session VM
// (S07-18-build-network, SEC08-proj-isolation): its stack doesn't dial,
// and sends the guest nothing, no SYN included.
func TestDialGuestSessionRefused(t *testing.T) {
	h := start(t, nt.Config(), netd.Hooks{}, nil)
	if _, _, err := h.s.DialGuest(t.Context(), sshPort); !errors.Is(err, ErrNotBuild) {
		t.Fatalf("DialGuest = %v, want ErrNotBuild", err)
	}
	time.Sleep(50 * time.Millisecond)
	h.quiet()
	if n := active(h.s); n != 0 {
		t.Fatalf("%d places taken", n)
	}
}

// TestDialGuest checks the build connection (S07-18-build-network, "The
// connection"): from the gateway's address to the guest's port 22, the
// sshd's bytes reach the stack's end and back, and the guest's close
// reaches it as end of file.
func TestDialGuest(t *testing.T) {
	g := newGuest(t)
	l := g.listen(t, sshPort)
	h := g.attach(t, buildConfig(), netd.Hooks{})
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := l.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()
	c, f, err := h.s.DialGuest(ctx, sshPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if f.Guest != netip.AddrPortFrom(nt.Leased, sshPort) || f.Dest.Addr() != nt.Gateway || f.Dest.Port() == 0 {
		t.Fatalf("flow %v", f)
	}
	var sshd net.Conn
	select {
	case sshd = <-accepted:
	case <-time.After(dialTimeout):
		t.Fatal("the guest accepted nothing")
	}
	if got := sshd.RemoteAddr().String(); got != f.Dest.String() {
		t.Fatalf("the guest sees %s, want %s", got, f.Dest)
	}
	roundTrip(t, sshd, c)
	roundTrip(t, c, sshd)
	waitActive(t, h.s, 1)
	_ = sshd.Close()
	_ = c.SetReadDeadline(time.Now().Add(dialTimeout))
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read after the guest's close = %v, want EOF", err)
	}
}

// TestDialGuestRefusedByGuest: a guest port that resets fails the dial
// and leaves no place taken, so the caller can try again.
func TestDialGuestRefusedByGuest(t *testing.T) {
	g := newGuest(t)
	h := g.attach(t, buildConfig(), netd.Hooks{})
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()
	if _, _, err := h.s.DialGuest(ctx, sshPort); !isRefused(err) {
		t.Fatalf("DialGuest = %v, want refused", err)
	}
	waitActive(t, h.s, 0)
	g.listen(t, sshPort)
	c, _, err := h.s.DialGuest(ctx, sshPort)
	if err != nil {
		t.Fatalf("the second try: %v", err)
	}
	_ = c.Close()
}

// TestDialGuestNoAnswer: a guest that never answers fails the dial when
// ctx ends, and leaves no place taken.
func TestDialGuestNoAnswer(t *testing.T) {
	h := start(t, buildConfig(), netd.Hooks{}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, _, err := h.s.DialGuest(ctx, sshPort); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("DialGuest = %v, want the deadline", err)
	}
	syn := header.TCP(header.IPv4(h.receive()[header.EthernetMinimumSize:]).Payload())
	if syn.Flags()&header.TCPFlagSyn == 0 || syn.DestinationPort() != sshPort {
		t.Fatalf("the stack sent %v to port %d, want a SYN to port 22", syn.Flags(), syn.DestinationPort())
	}
	waitActive(t, h.s, 0)
}

// TestDialGuestStopped: Run's end closes the build connection.
func TestDialGuestStopped(t *testing.T) {
	g := newGuest(t)
	g.listen(t, sshPort)
	h := g.attach(t, buildConfig(), netd.Hooks{})
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()
	c, _, err := h.s.DialGuest(ctx, sshPort)
	if err != nil {
		t.Fatal(err)
	}
	h.stop()
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("the connection is open after Run")
	}
	if _, _, err := h.s.DialGuest(ctx, sshPort); err == nil {
		t.Fatal("DialGuest dialed after Run")
	}
}
