package stack

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
)

// ErrNotBuild is DialGuest's error on a stack that isn't in build mode.
var ErrNotBuild = errors.New("stack: only the build VM's stack connects to its guest")

// DialGuest opens one TCP connection from the gateway's address to the
// guest's leased address on port, and returns it once it is
// established, with its flow: the guest's side and the gateway's.
// Only a stack in build mode dials (S07-18-build-network, "The
// connection"). A session VM's stack refuses with ErrNotBuild, so no
// session VM gets a path into its guest (SEC08-proj-isolation). The
// connection takes a place under Caps.EstablishedTCP, as an accepted
// one does (SEC13-bounded-resources), and stop closes it.
//
// A reset from the guest, a ctx that ends first, or a stack that
// stopped returns an error, and DialGuest leaves nothing open. The
// caller tries again.
func (s *Stack) DialGuest(ctx context.Context, port uint16) (netd.StreamConn, netd.Flow, error) {
	if !s.cfg.Build {
		return nil, netd.Flow{}, ErrNotBuild
	}
	if !s.enter() {
		return nil, netd.Flow{}, errors.New("stack: stopped")
	}
	defer s.accepting.Done()
	if !s.reserve() {
		return nil, netd.Flow{}, fmt.Errorf("stack: %s: no place under the established cap", netd.RuleTCPCap)
	}
	var wq waiter.Queue
	ep, err := s.connect(ctx, &wq, port)
	if err != nil {
		s.release()
		return nil, netd.Flow{}, err
	}
	local, _ := ep.GetLocalAddress()
	f := netd.Flow{
		Guest: netip.AddrPortFrom(s.cfg.Leased, port),
		Dest:  netip.AddrPortFrom(s.cfg.Gateway, local.Port),
	}
	p := s.newPlace()
	s.releaseWhenClosed(ep, &wq, p)
	c := s.track(&conn{TCPConn: gonet.NewTCPConn(&wq, ep), s: s, ep: ep, flow: f, place: p})
	if c == nil {
		return nil, netd.Flow{}, errors.New("stack: stopped")
	}
	return c, f, nil
}

// connect binds a new endpoint to the gateway's address and connects
// it to the guest's port, as gonet.DialTCPWithBind does. An endpoint
// that doesn't reach the established state is closed.
func (s *Stack) connect(ctx context.Context, wq *waiter.Queue, port uint16) (tcpip.Endpoint, error) {
	ep, tErr := s.gv.NewEndpoint(tcp.ProtocolNumber, ipv4.ProtocolNumber, wq)
	if tErr != nil {
		return nil, fmt.Errorf("stack: open a TCP endpoint: %s", tErr)
	}
	entry, notify := waiter.NewChannelEntry(waiter.WritableEvents)
	wq.EventRegister(&entry)
	defer wq.EventUnregister(&entry)
	if tErr = ep.Bind(tcpip.FullAddress{NIC: nicID, Addr: addr(s.cfg.Gateway)}); tErr != nil {
		ep.Close()
		return nil, fmt.Errorf("stack: bind the gateway's address: %s", tErr)
	}
	tErr = ep.Connect(tcpip.FullAddress{NIC: nicID, Addr: addr(s.cfg.Leased), Port: port})
	if _, started := tErr.(*tcpip.ErrConnectStarted); started {
		select {
		case <-ctx.Done():
			ep.Abort()
			ep.Close()
			return nil, fmt.Errorf("stack: connect to the guest's port %d: %w", port, context.Cause(ctx))
		case <-notify:
		}
		tErr = ep.LastError()
	}
	if tErr == nil && ep.State() != uint32(tcp.StateEstablished) {
		// Defensive: gVisor signals writable only once the handshake
		// ends, and a failed one leaves its error.
		tErr = &tcpip.ErrConnectionRefused{}
	}
	if tErr != nil {
		// Abort, not a graceful close: DialGuest releases the place at
		// once, so the endpoint must not linger in FIN_WAIT outside
		// Caps.EstablishedTCP (SEC13-bounded-resources).
		ep.Abort()
		ep.Close()
		return nil, fmt.Errorf("stack: connect to the guest's port %d: %s", port, tErr)
	}
	return ep, nil
}
