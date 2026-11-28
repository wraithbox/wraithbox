package egress

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// HandoffRequest is what Handoff needs to set up one hand-off socket.
type HandoffRequest struct {
	// VM is the VM slot, and Generation its generation.
	VM         string
	Generation uint64
	// Running is set when the VM runs, as at a wb-netd or wb-proxyd
	// restart. A failure is then charged to a daemon, where at a start
	// or restore it only fails the start (S07-20-handoff-sockets, "Who a
	// failure is charged to").
	Running bool
	// Netd is the wb-netd that gets the other end. Its type must be
	// comparable: State.Held and State.NetdEnded name it.
	Netd Ender
	// Give sends netdEnd to Netd with the socket's generation and
	// number, as a HandoffSocket on its control channel. wb-hostd keeps
	// its copy until Netd acknowledges it with HandoffSocketHeld, which
	// the caller passes to State.Held.
	Give func(netdEnd *os.File, number uint64) error
}

// Handoff sets up the VM's next hand-off socket (S07-20-handoff-sockets,
// "States"). It numbers the socket, passes one end to wb-proxyd and
// waits for its HandoffSocketAck, then gives the other end to wb-netd and
// waits for its HandoffSocketHeld. It returns nil once the socket is
// serving, and only then may the VM start or resume.
//
// The caller calls State.Start for the VM first. Handoff refuses a VM
// that isn't started, a generation below the latest socket's, and a new
// socket while the VM's latest one waits. On any failure it closes its
// copies of both ends and returns a *SetupError, and a start fails. A
// socket that fails by a deadline or a cancel gets a socket end
// (S07-21-vm-end), and for a running VM an ack-timeout ends wb-proxyd and
// a held-timeout ends wb-netd.
//
// The first socket after a start that cleared the VM's state is fresh,
// so wb-proxyd clears what the VM's previous run left
// (S07-06-name-mapping, "Lifetime"). The caller sends the run's first
// Policy after it, as wb-proxyd drops the VM's policy at a fresh socket.
func (p *Proxyd) Handoff(ctx context.Context, req HandoffRequest) error {
	if req.Netd == nil || req.Give == nil {
		return p.setupFailed(req.VM, checkRequest, errors.New("the request has no wb-netd"))
	}
	sk, check, err := p.cfg.State.offer(req.VM, req.Generation, p, req.Running)
	if err != nil {
		return p.setupFailed(req.VM, check, err)
	}
	proxydEnd, netdEnd, err := p.cfg.Socketpair(egressmsg.MaxRecord)
	if err != nil {
		p.cfg.State.fail(sk, checkSocketpair)
		return p.setupFailed(req.VM, checkSocketpair, err)
	}
	// wb-hostd keeps its copy of wb-netd's end until wb-netd holds it
	// (S04-12-descriptor-passing).
	defer func() { _ = netdEnd.Close() }()
	if err := p.offerSocket(ctx, sk, proxydEnd); err != nil {
		return err
	}
	return p.giveSocket(ctx, sk, req, netdEnd)
}

// offerSocket sends wb-proxyd its end and waits for its acknowledgment.
func (p *Proxyd) offerSocket(ctx context.Context, sk *socket, proxydEnd *os.File) error {
	// wb-hostd keeps its copy of wb-proxyd's end until the wait ends:
	// the ack shows wb-proxyd holds it. On macOS the kernel's collector
	// of sockets in flight can take a socket whose every reference is in
	// a message, and wb-proxyd would then read a 0-byte record on it
	// (S07-05-stream-hand-off, "Transport").
	defer func() { _ = proxydEnd.Close() }()
	p.given(sk.vm, sk.number)
	m := &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_HandoffSocket{
		HandoffSocket: &egressv1.HandoffSocket{Vm: sk.vm, Generation: sk.gen, Number: sk.number, Fresh: sk.fresh},
	}}
	if err := p.send(sk.vm, m, proxydEnd); err != nil {
		p.cfg.State.fail(sk, checkSend)
		return err
	}
	return p.await(ctx, sk, sk.ackWait, sockAcknowledged, checkAckTimeout)
}

// giveSocket gives wb-netd its end and waits for its HandoffSocketHeld.
func (p *Proxyd) giveSocket(ctx context.Context, sk *socket, req HandoffRequest, netdEnd *os.File) error {
	if !p.cfg.State.give(sk, req.Netd) {
		return p.outcome(sk, sockAcknowledged)
	}
	if err := req.Give(netdEnd, sk.number); err != nil {
		if p.cfg.State.fail(sk, checkGive) {
			p.endSocket(sk)
		}
		return p.setupFailed(sk.vm, checkGive, err)
	}
	return p.await(ctx, sk, sk.heldWait, sockServing, checkHeldTimeout)
}

// await waits for woken, which closes when sk leaves the state it waits
// in, within the ack timeout. It returns nil when sk then is in want. A
// wait that gives up fails sk, sends a socket end unless wb-proxyd ended,
// and charges a deadline on a running VM.
func (p *Proxyd) await(ctx context.Context, sk *socket, woken <-chan struct{}, want sockState, deadline string) error {
	timer := time.NewTimer(p.cfg.AckTimeout)
	defer timer.Stop()
	var check string
	var cause error
	select {
	case <-woken:
		return p.outcome(sk, want)
	case <-timer.C:
		check, cause = deadline, fmt.Errorf("no acknowledgment of socket %d within %v", sk.number, p.cfg.AckTimeout)
	case <-p.done:
		check, cause = checkProxydEnded, errors.New("wb-proxyd's control channel ended")
	case <-ctx.Done():
		check, cause = checkCanceled, ctx.Err()
	}
	if !p.cfg.State.fail(sk, check) {
		// The socket moved as the wait gave up.
		return p.outcome(sk, want)
	}
	err := p.setupFailed(sk.vm, check, cause)
	if check != checkProxydEnded {
		p.endSocket(sk)
	}
	if sk.running && check == deadline {
		p.chargeDeadline(sk, check)
	}
	return err
}

// outcome returns nil when sk is in want, and otherwise a *SetupError
// with the check that moved it.
func (p *Proxyd) outcome(sk *socket, want sockState) error {
	state, check := p.cfg.State.stateOf(sk)
	if state == want {
		return nil
	}
	return p.setupFailed(sk.vm, check, fmt.Errorf("socket %d is %s", sk.number, state))
}

// chargeDeadline ends the daemon a running VM's missed acknowledgment is
// charged to (S07-20-handoff-sockets, "Who a failure is charged to"):
// wb-proxyd for its HandoffSocketAck, and the wb-netd the socket was
// given to for its HandoffSocketHeld.
func (p *Proxyd) chargeDeadline(sk *socket, check string) {
	if check == checkAckTimeout {
		_ = p.endProxyd(RuleProxydEnded, check, fmt.Errorf("no HandoffSocketAck for %s socket %d", sk.vm, sk.number))
		return
	}
	p.log.LogAttrs(context.Background(), slog.LevelError, "wb-netd ended",
		slog.String("rule", RuleNetdEnded), slog.String("decision", "end-sender"), slog.String("check", check),
		slog.String("vm", sk.vm), slog.Uint64("generation", sk.gen), slog.Uint64("number", sk.number))
	sk.netd.End(RuleNetdEnded)
}

// given records that wb-proxyd was given vm's socket number: the first
// one of each VM is the floor of the notices it may send.
func (p *Proxyd) given(vm string, number uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.first[vm] == 0 {
		p.first[vm] = number
	}
}

// floor returns the number of the first socket of vm given to wb-proxyd,
// and 0 for none.
func (p *Proxyd) floor(vm string) uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.first[vm]
}
