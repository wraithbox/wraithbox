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

// noticeKind is one kind of notice a socket gets from a daemon. Each
// kind comes at most once per socket.
type noticeKind uint8

const (
	noticeAck noticeKind = 1 << iota
	noticeHeld
	noticeClosed
)

// socket is wb-hostd's record of one hand-off socket of a VM. Its
// fields after running are guarded by the State's lock.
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

	// owner is the wb-proxyd that was given one end, nil before.
	owner *Proxyd
	// noticed holds the kinds of notice the socket got, stale or not.
	noticed noticeKind
	state   sockState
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

// keptSockets is how many of a VM's sockets wb-hostd keeps to sort
// notices by. A daemon sends its notice for a socket before it
// acknowledges a later one, so an honest notice names one of the last
// few sockets (S07-20-handoff-sockets, "Notices for another socket").
const keptSockets = 16

// vmSockets is what the State keeps of a VM slot's hand-off sockets.
// A start doesn't clear it, so a number is never reused while wb-hostd
// runs (S07-20-handoff-sockets, "Identity").
type vmSockets struct {
	// latest is the socket offered last, nil before the first. Its
	// number is the highest offered for the VM.
	latest *socket
	// kept are the VM's last keptSockets sockets, oldest first, with
	// latest last. Only latest may be in a state that isn't final.
	kept []*socket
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

// NoticeCheck returns the check of a notice the State refused, such as
// socket-not-offered, and "" for another error.
func NoticeCheck(err error) string {
	if ne, ok := errors.AsType[*noticeError](err); ok {
		return ne.check
	}
	return ""
}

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

// offer makes vm's next hand-off socket for generation gen in the state
// offered. It refuses a VM that isn't started, a generation whose stop
// end was sent, a generation below the latest socket's, and a new socket
// while the latest one waits for an acknowledgment: it returns the check
// and the cause. A serving socket becomes replaced
// (S07-20-handoff-sockets, "States").
func (s *State) offer(vm string, gen uint64, running bool) (*socket, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vms[vm]
	if !ok || !v.started {
		return nil, checkNotStarted, errors.New("the VM isn't started")
	}
	vs := s.sockets(vm)
	if gen <= vs.stopEnded {
		// No socket follows a generation's stop end (S07-21-vm-end,
		// "Order at a VM stop").
		return nil, checkVMStopped, fmt.Errorf("the stop end of generation %d was sent", vs.stopEnded)
	}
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
		vm: vm, gen: gen, number: number, fresh: v.cleared && v.served == 0, running: running,
		ackWait: make(chan struct{}), heldWait: make(chan struct{}),
	}
	vs.latest = sk
	vs.kept = append(vs.kept, sk)
	if len(vs.kept) > keptSockets {
		vs.kept = append(vs.kept[:0], vs.kept[len(vs.kept)-keptSockets:]...)
	}
	return sk, "", nil
}

// handTo records that p is given sk's end, before wb-hostd sends it.
func (s *State) handTo(sk *socket, p *Proxyd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk.owner = p
}

// sortNotice sorts a notice of kind for vm's socket gen and number
// (S07-20-handoff-sockets, "Notices for another socket"). When a kept
// socket has the number and generation and mine says it was given to
// the sender, it returns the socket with sortLatest if it isn't final
// and sortStale if it is. Otherwise it returns sortRefused and the
// check: checkNotOffered for a socket that isn't kept, has another
// generation or wasn't given to the sender, and checkNotWaited for a
// second notice of a kind for one socket. The caller holds the lock.
func (s *State) sortNotice(vm string, gen, number uint64, kind noticeKind, mine func(*socket) bool) (*socket, sorted, string) {
	var sk *socket
	if vs, ok := s.socks[vm]; ok {
		for _, k := range vs.kept {
			if k.number == number {
				sk = k
			}
		}
	}
	switch {
	case sk == nil || sk.gen != gen || !mine(sk):
		return nil, sortRefused, checkNotOffered
	case sk.noticed&kind != 0:
		return nil, sortRefused, checkNotWaited
	}
	sk.noticed |= kind
	if sk.state.final() {
		return sk, sortStale, ""
	}
	return sk, sortLatest, ""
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

// ackNotice acts on a HandoffSocketAck from p: an offered socket
// becomes acknowledged. It returns a *noticeError for a notice it
// refuses.
func (s *State) ackNotice(p *Proxyd, m *egressv1.HandoffSocketAck) error {
	const kind = "HandoffSocketAck"
	vm, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, sort, check := s.sortNotice(vm, gen, number, noticeAck, func(sk *socket) bool { return sk.owner == p })
	switch {
	case sort == sortStale:
		s.logStale(vm, kind, gen, number)
		return nil
	case sort == sortRefused:
		return refuseNotice(check, kind, vm, gen, number)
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
	sk, sort, check := s.sortNotice(vm, gen, number, noticeHeld, func(sk *socket) bool { return sk.netd == netd })
	switch {
	case sort == sortStale:
		s.logStale(vm, kind, gen, number)
		return nil
	case sort == sortRefused:
		return refuseNotice(check, kind, vm, gen, number)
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

// closedNotice acts on a HandoffSocketClosed from p
// (S07-20-handoff-sockets, "Closing a socket"). A socket that didn't serve yet fails, and one that served
// closes. For a running VM it returns the daemon the rule and check are
// charged to. A notice it refuses returns a *noticeError.
func (s *State) closedNotice(p *Proxyd, m *egressv1.HandoffSocketClosed) (charge, error) {
	const kind = "HandoffSocketClosed"
	vm, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, sort, check := s.sortNotice(vm, gen, number, noticeClosed, func(sk *socket) bool { return sk.owner == p })
	switch sort {
	case sortStale:
		s.logStale(vm, kind, gen, number)
		return charge{}, nil
	case sortRefused:
		return charge{}, refuseNotice(check, kind, vm, gen, number)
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

// stopEnd marks vm's generation gen as stopped, so no socket of it
// follows, and returns the number the stop end to p names: the highest
// offered for the generation (S07-21-vm-end, "The end exchange"). The
// latest socket of the generation becomes ended. It returns errNoSocket
// when none of the kept sockets of the generation was given to p, so p
// gets no end for a socket it wasn't given (S07-21-vm-end, "When
// `wb-proxyd` exits"). The generation is stopped either way. A second
// stop end for the generation is refused.
func (s *State) stopEnd(p *Proxyd, vm string, gen uint64) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vs := s.sockets(vm)
	if vs.stopEnded >= gen {
		return 0, fmt.Errorf("egress: the stop end of %s generation %d was sent", vm, gen)
	}
	vs.stopEnded = gen
	var number uint64
	given := false
	for _, k := range vs.kept {
		if k.gen != gen {
			continue
		}
		number = k.number
		given = given || k.owner == p
		if !k.state.final() {
			k.move(sockEnded, checkVMStopped)
		}
	}
	if !given {
		return 0, errNoSocket
	}
	return number, nil
}
