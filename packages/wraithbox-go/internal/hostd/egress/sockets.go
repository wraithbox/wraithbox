package egress

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// sockState is the state wb-hostd keeps for one hand-off socket
// (S07-20-handoff-sockets, "States").
type sockState int

const (
	sockOffered sockState = iota
	sockAcknowledged
	sockServing
	sockFailed
	sockClosed
	sockReplaced
	sockEnded
)

var sockStateNames = [...]string{"offered", "acknowledged", "serving", "failed", "closed", "replaced", "ended"}

func (s sockState) String() string { return sockStateNames[s] }

// final reports whether s is failed, closed, replaced or ended, which no
// socket leaves.
func (s sockState) final() bool { return s >= sockFailed }

// The checks of a notice wb-hostd refuses (S07-20-handoff-sockets,
// "Notices for another socket"), and those of a socket's end.
const (
	// checkNotOffered: a notice for a socket wb-hostd never gave the
	// sender.
	checkNotOffered = "socket-not-offered"
	// checkNotWaited: a notice the socket's state doesn't wait for, such
	// as a second one.
	checkNotWaited = "notice-not-awaited"
	// checkNetdEnded: the wb-netd the socket was given to exited or was
	// ended.
	checkNetdEnded = "netd-ended"
	// checkVMStopped: the VM stopped, or its stop end was sent.
	checkVMStopped = "vm-stopped"
)

// socket is wb-hostd's record of one hand-off socket of a VM. Its
// fields after number are guarded by the State's lock.
type socket struct {
	vm          string
	gen, number uint64
	// fresh is the HandoffSocket's fresh flag.
	fresh bool
	// running is set when the VM ran at the offer, as at a daemon's
	// restart: a failure is then charged to a daemon, where at a start
	// the start fails (S07-20-handoff-sockets, "Who a failure is charged
	// to").
	running bool
	// owner is the wb-proxyd that was given one end.
	owner *Proxyd

	state sockState
	// check says why the socket left the states that wait.
	check string
	// netd is the wb-netd that was given the other end, nil before.
	netd Ender
	// ackWait closes when the socket leaves offered, and heldWait when it
	// leaves offered or acknowledged for a state other than acknowledged.
	ackWait, heldWait chan struct{}
}

// move sets the socket's state and wakes the waits it ends. The states
// only go forward, so each channel closes once.
func (sk *socket) move(to sockState, check string) {
	from := sk.state
	sk.state, sk.check = to, check
	if from == sockOffered {
		close(sk.ackWait)
	}
	if from <= sockAcknowledged && to != sockAcknowledged {
		close(sk.heldWait)
	}
}

// vmSockets is what the State keeps of a VM slot's hand-off sockets.
// A start doesn't clear it, so a number is never reused while wb-hostd
// runs (S07-20-handoff-sockets, "Identity").
type vmSockets struct {
	// latest is the socket offered last, nil before the first. Its
	// number is the highest offered for the VM.
	latest *socket
	// stopEnded is the generation whose stop end was sent last.
	stopEnded uint64
	// stale logs the VM's stale notices, rate-limited per VM.
	stale *slog.Logger
}

// noticeError is a notice wb-hostd refuses: a crash of its sender.
type noticeError struct {
	check string
	err   error
}

func (e *noticeError) Error() string { return "egress: " + e.check + ": " + e.err.Error() }

func (e *noticeError) Unwrap() error { return e.err }

// errNoSocket: wb-proxyd was given no socket of the generation a stop
// end is for, so none is sent.
var errNoSocket = errors.New("egress: wb-proxyd holds no socket of the generation")

// sorted is how a notice sorts against the sockets of its VM.
type sorted int

const (
	sortRefused sorted = iota
	sortStale
	sortLatest
)

// sockets returns vm's sockets, made on first use. The caller holds the
// lock.
func (s *State) sockets(vm string) *vmSockets {
	vs, ok := s.socks[vm]
	if !ok {
		vs = &vmSockets{stale: ratelog.New(s.log)}
		s.socks[vm] = vs
	}
	return vs
}

// offer makes vm's next hand-off socket for generation gen, given to p,
// in the state offered. It refuses a VM that isn't started, a generation
// below the latest socket's, and a new socket while the latest one waits
// for an acknowledgment: it returns the check and the cause. A serving
// socket becomes replaced (S07-20-handoff-sockets, "States").
func (s *State) offer(vm string, gen uint64, p *Proxyd, running bool) (*socket, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vms[vm]
	if !ok || !v.started {
		return nil, checkNotStarted, errors.New("the VM isn't started")
	}
	vs := s.sockets(vm)
	number := uint64(1)
	if cur := vs.latest; cur != nil {
		switch {
		case gen < cur.gen:
			// wb-proxyd would refuse it and end its control channel.
			return nil, checkGenerationOlder, fmt.Errorf("generation %d is older than %d", gen, cur.gen)
		case !cur.state.final() && cur.state != sockServing:
			return nil, checkPending, fmt.Errorf("socket %d of the VM is %s", cur.number, cur.state)
		case cur.state == sockServing:
			cur.move(sockReplaced, "")
		}
		number = cur.number + 1
	}
	sk := &socket{
		vm: vm, gen: gen, number: number, fresh: v.cleared && v.served == 0, running: running, owner: p,
		ackWait: make(chan struct{}), heldWait: make(chan struct{}),
	}
	vs.latest = sk
	return sk, "", nil
}

// sortNotice sorts a notice for vm's socket gen and number
// (S07-20-handoff-sockets, "Notices for another socket"). It returns
// the latest socket when the notice names it and mine says it was given
// to the sender. An older number at or above floor, the first number
// given to the sender, is stale: it names a socket the latest one made
// final. Generations rise with the numbers, so its generation is at
// most the latest one's. Anything else was never given to the sender.
// The caller holds the lock.
func (s *State) sortNotice(vm string, gen, number uint64, mine func(*socket) bool, floor uint64) (*socket, sorted) {
	vs, ok := s.socks[vm]
	if !ok || vs.latest == nil || floor == 0 {
		return nil, sortRefused
	}
	cur := vs.latest
	switch {
	case number == cur.number && gen == cur.gen && mine(cur):
		if cur.state.final() {
			return cur, sortStale
		}
		return cur, sortLatest
	case number >= floor && number < cur.number && gen <= cur.gen:
		return nil, sortStale
	}
	return nil, sortRefused
}

// logStale logs a notice for a socket in a final state, rate-limited
// per VM. The caller holds the lock.
func (s *State) logStale(vm, kind string, gen, number uint64) {
	s.sockets(vm).stale.LogAttrs(context.Background(), slog.LevelWarn, "hand-off notice ignored",
		slog.String("rule", RuleNoticeStale), slog.String("decision", "ignore"), slog.String("notice", kind),
		slog.String("vm", vm), slog.Uint64("generation", gen), slog.Uint64("number", number))
}

func refuseNotice(check, kind, vm string, gen, number uint64) error {
	return &noticeError{check: check, err: fmt.Errorf("a %s for %s generation %d socket %d", kind, vm, gen, number)}
}

// ackNotice acts on a HandoffSocketAck from p, whose first socket of the VM
// had the number floor: an offered socket becomes acknowledged. It
// returns a *noticeError for a notice it refuses.
func (s *State) ackNotice(p *Proxyd, floor uint64, m *egressv1.HandoffSocketAck) error {
	const kind = "HandoffSocketAck"
	vm, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, sort := s.sortNotice(vm, gen, number, func(sk *socket) bool { return sk.owner == p }, floor)
	switch {
	case sort == sortStale:
		s.logStale(vm, kind, gen, number)
		return nil
	case sort == sortRefused:
		return refuseNotice(checkNotOffered, kind, vm, gen, number)
	case sk.state != sockOffered:
		return refuseNotice(checkNotWaited, kind, vm, gen, number)
	}
	sk.move(sockAcknowledged, "")
	s.markServed(vm, gen)
	return nil
}

// Held acts on a HandoffSocketHeld from netd, the wb-netd of the VM slot
// vm (S07-20-handoff-sockets, "`wb-netd`'s end"): an acknowledged socket
// given to netd becomes serving. It returns an error for a notice it
// refuses, and the caller ends netd. netd is compared with the Ender
// the socket was given to, so its type must be comparable.
func (s *State) Held(vm string, netd Ender, m *egressv1.HandoffSocketHeld) error {
	const kind = "HandoffSocketHeld"
	gen, number := m.GetGeneration(), m.GetNumber()
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, sort := s.sortNotice(vm, gen, number, func(sk *socket) bool { return sk.netd == netd }, 1)
	switch {
	case sort == sortStale:
		s.logStale(vm, kind, gen, number)
		return nil
	case sort == sortRefused:
		return refuseNotice(checkNotOffered, kind, vm, gen, number)
	case sk.state != sockAcknowledged:
		return refuseNotice(checkNotWaited, kind, vm, gen, number)
	}
	sk.move(sockServing, "")
	return nil
}

// charge is the daemon a HandoffSocketClosed makes wb-hostd end, after
// the State's lock is released.
type charge struct {
	netd   Ender
	proxyd bool
	// failed is set when the socket failed before it served.
	failed bool
}

// closedNotice acts on a HandoffSocketClosed from p, whose first socket
// of the VM had the number floor (S07-20-handoff-sockets, "Closing a
// socket"). A socket that didn't serve yet fails, and one that served
// closes. For a running VM it returns the daemon the rule and check are
// charged to. A notice it refuses returns a *noticeError.
func (s *State) closedNotice(p *Proxyd, floor uint64, m *egressv1.HandoffSocketClosed) (charge, error) {
	const kind = "HandoffSocketClosed"
	vm, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, sort := s.sortNotice(vm, gen, number, func(sk *socket) bool { return sk.owner == p }, floor)
	switch sort {
	case sortStale:
		s.logStale(vm, kind, gen, number)
		return charge{}, nil
	case sortRefused:
		return charge{}, refuseNotice(checkNotOffered, kind, vm, gen, number)
	case sortLatest:
		// The latest socket, which isn't final: acted on below.
	}
	serving := sk.state == sockServing
	if serving {
		sk.move(sockClosed, m.GetCheck())
	} else {
		sk.move(sockFailed, checkHandoffClosed)
	}
	c := charge{failed: !serving}
	if !serving && !sk.running {
		// A start fails at its wait (S07-20-handoff-sockets, "States").
		return c, nil
	}
	// The decoder takes only the pairs ClosedCharge knows.
	if who, _ := egressmsg.ClosedCharge(m.GetRule(), m.GetCheck()); who == egressmsg.ChargeProxyd {
		c.proxyd = true
	} else {
		c.netd = sk.netd
	}
	return c, nil
}

// fail moves sk to failed with check, unless it is final already. It
// reports whether it moved it.
func (s *State) fail(sk *socket, check string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sk.state.final() {
		return false
	}
	sk.move(sockFailed, check)
	return true
}

// give records that sk's other end goes to netd. It reports false when
// sk is no longer acknowledged.
func (s *State) give(sk *socket, netd Ender) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sk.state != sockAcknowledged {
		return false
	}
	sk.netd = netd
	return true
}

// stateOf returns sk's state and the check that moved it there.
func (s *State) stateOf(sk *socket) (sockState, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sk.state, sk.check
}

// NetdEnded is called when netd, the wb-netd of the VM slot vm, exited
// or was ended. A socket given to it that isn't final becomes ended,
// and wb-hostd sends wb-proxyd a socket end for it (S07-21-vm-end, "The
// end exchange"). A wb-netd that exits after its VM's stop end causes
// none.
func (s *State) NetdEnded(vm string, netd Ender) {
	s.mu.Lock()
	var sk *socket
	if vs, ok := s.socks[vm]; ok && vs.latest != nil && vs.latest.netd == netd && !vs.latest.state.final() {
		sk = vs.latest
		sk.move(sockEnded, checkNetdEnded)
	}
	s.mu.Unlock()
	if sk != nil {
		sk.owner.endSocket(sk)
	}
}

// stopEnd marks the stop end of vm's generation gen as sent to p and
// returns the socket it names: the latest of the generation, which
// becomes ended. It returns errNoSocket when p was given no socket of the
// generation, so it gets no end for a socket it wasn't given
// (S07-21-vm-end, "When `wb-proxyd` exits"). A second stop end for the
// generation is refused.
func (s *State) stopEnd(p *Proxyd, vm string, gen uint64) (*socket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vs := s.sockets(vm)
	if vs.stopEnded >= gen {
		return nil, fmt.Errorf("egress: the stop end of %s generation %d was sent", vm, gen)
	}
	cur := vs.latest
	if cur == nil || cur.gen != gen || cur.owner != p {
		return nil, errNoSocket
	}
	vs.stopEnded = gen
	if !cur.state.final() {
		cur.move(sockEnded, checkVMStopped)
	}
	return cur, nil
}
