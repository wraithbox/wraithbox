package handoff

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	policyv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/policy/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/ratelog"
)

// Conn is one end of a channel: an *fdchan.Channel, or a fake in tests.
type Conn interface {
	Send(record []byte, fd syscall.Conn) error
	Recv() (*fdchan.Message, error)
	Close() error
}

// Receiver is wb-proxyd's end of the control channel from wb-hostd and
// of every VM's hand-off socket. Its methods are safe for concurrent
// use.
type Receiver struct {
	cfg Config
	log *slog.Logger

	mu     sync.Mutex
	ctl    Conn
	vms    map[string]*vmState
	closed bool
	// cause is why a socket step ended the control channel, or nil.
	cause error
	// wg counts the goroutines of the hand-off sockets and the VMs'
	// workers.
	wg sync.WaitGroup
}

// vmState is what the receiver holds for one VM slot. The receiver's
// lock guards it.
//
// The control loop checks each message from wb-hostd and keeps
// generation, number and sequence, the values those checks compare. The
// VM's worker then runs the message's steps, in the order the messages
// came, apart from the control loop and from every other VM's worker
// (S07-21-vm-end, "One VM doesn't wait on another").
type vmState struct {
	slot string
	// generation and number are those of the newest hand-off socket
	// accepted for the VM, 0 before the first (S07-20-handoff-sockets,
	// "Identity").
	generation uint64
	number     uint64
	// policy is the VM's effective policy, nil before the first
	// PolicyChange. A nil policy allows no name, so every report and
	// stream is refused until one arrives (SEC05-default-deny).
	policy *policy.Policy
	// sequence is the sequence of the last PolicyChange accepted.
	sequence uint64
	// jobs are the steps of the messages checked and not yet run, and
	// working says a worker runs them. Only wb-hostd's messages add to
	// the list, and wb-hostd is the trusted core. Each job holds at most
	// one message's descriptor.
	jobs    []job
	working bool
	copy    *mapping
	// period counts the clears of the VM's wildcard names, by an
	// ActivePeriodStart or a fresh HandoffSocket. A report whose
	// ProxydWildcardName write was in flight across a clear writes the
	// name again before it counts it (S07-06-name-mapping, "Wildcard
	// budget, second layer").
	period uint64
	// sock is the current hand-off socket, or nil.
	sock *socket
	// held says the VM's placeholder draw failed, so its streams are
	// refused with RulePlaceholderHeld until it has one again.
	held bool
}

// NewReceiver checks cfg and makes a receiver. Serve runs it.
func NewReceiver(cfg Config) (*Receiver, error) {
	c, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	window := c.LogWindow
	if window == 0 {
		window = ratelog.Window
	}
	return &Receiver{
		cfg: c,
		log: ratelog.NewAt(c.Log, window, time.Now),
		vms: map[string]*vmState{},
	}, nil
}

// Serve runs the control channel from wb-hostd until it ends: the
// version record each way, then ProxydStart, then HandoffSocket,
// PolicyChange, ActivePeriodStart and HandoffSocketEnd messages. It
// checks each message as it arrives, and the VM's worker runs its steps
// in the order the VM's messages arrived. It refuses a message as
// control.proto says and then ends the channel. A notice a socket step
// can't send ends it too (S07-20-handoff-sockets, "`wb-proxyd`'s end").
// When it returns it closes every hand-off socket and every stream:
// with no control channel a narrowing policy can't arrive, so nothing
// may carry on under the old one (SEC05-default-deny). It returns nil
// when wb-hostd closed the channel.
func (r *Receiver) Serve(ctx context.Context, ctl Conn) error {
	defer r.Close()
	defer func() { _ = ctl.Close() }()
	r.mu.Lock()
	if r.ctl != nil || r.closed {
		r.mu.Unlock()
		return errors.New("handoff: Serve called twice, or after Close")
	}
	r.ctl = ctl
	r.mu.Unlock()
	if err := r.exchangeVersions(ctl); err != nil {
		return err
	}
	var order egressmsg.StartOrder
	for {
		m, err := ctl.Recv()
		if cause := r.controlCause(); err != nil && cause != nil {
			return cause
		}
		if ref, ok := errors.AsType[*fdchan.Refusal](err); ok {
			// Such as a datagram with two descriptors. fdchan closed
			// them, and its refusal can't say which kind the record was.
			r.refused(Event{Rule: RuleControlRefused, Check: egressmsg.CheckMessageForm},
				slog.String("fdchan_rule", string(ref.Rule)))
			return fmt.Errorf("handoff: control channel: %w", err)
		}
		if err != nil {
			return ended(err)
		}
		if err := r.control(ctx, &order, m); err != nil {
			return err
		}
	}
}

// ended returns nil for end of file and err otherwise.
func ended(err error) error {
	if errors.Is(err, os.ErrClosed) || isEOF(err) {
		return nil
	}
	return fmt.Errorf("handoff: control channel: %w", err)
}

// exchangeVersions sends wb-proxyd's version record and checks that
// wb-hostd's is the first record it reads (S04-architecture, "The
// version record").
func (r *Receiver) exchangeVersions(ctl Conn) error {
	if err := ctl.Send(hostversion.Record(r.cfg.Version), nil); err != nil {
		return fmt.Errorf("handoff: send the version record: %w", err)
	}
	m, err := ctl.Recv()
	if err != nil {
		return fmt.Errorf("handoff: read the version record: %w", err)
	}
	if m.File != nil {
		_ = m.Close()
		r.refused(Event{Rule: RuleControlRefused, Check: CheckVersion},
			slog.String("reason", "the version record carries a descriptor"))
		return errors.New("handoff: the version record carries a descriptor")
	}
	if _, err := hostversion.CheckRecord(r.cfg.Log, r.cfg.Version, m.Record); err != nil {
		r.refused(Event{Rule: RuleControlRefused, Check: CheckVersion})
		return fmt.Errorf("handoff: control channel: %w", err)
	}
	return nil
}

// control decides one message of the control channel.
func (r *Receiver) control(ctx context.Context, order *egressmsg.StartOrder, m *fdchan.Message) error {
	msg, ref := egressmsg.DecodeHostdToProxyd(m.Record, m.File != nil)
	if ref == nil {
		ref = order.NextProxyd(msg)
	}
	if ref != nil {
		_ = m.Close()
		rule := RuleControlRefused
		if controlKindIsHandoffSocket(m.Record) {
			rule = RuleHandoffSocketRefused
		}
		r.refused(Event{Rule: rule, Check: ref.Check}, refusalAttrs(ref)...)
		return ref
	}
	switch k := msg.GetKind().(type) {
	case *egressv1.HostdToProxyd_ProxydStart:
		return r.start(m.File)
	case *egressv1.HostdToProxyd_HandoffSocket:
		return r.addSocket(k.HandoffSocket, m.File)
	case *egressv1.HostdToProxyd_PolicyChange:
		return r.checkPolicy(ctx, k.PolicyChange.GetVm(), k.PolicyChange.GetSequence(), m.File)
	case *egressv1.HostdToProxyd_ActivePeriodStart:
		slot := k.ActivePeriodStart.GetVm()
		r.enqueue(slot, job{run: func() { r.newActivePeriod(slot) }})
		return nil
	case *egressv1.HostdToProxyd_HandoffSocketEnd:
		end := k.HandoffSocketEnd
		r.enqueue(end.GetVm(), job{run: func() { r.endSockets(end) }})
		return nil
	case *egressv1.HostdToProxyd_PlaceholderRequest:
		return r.placeholderRequest(ctx, k.PlaceholderRequest)
	case *egressv1.HostdToProxyd_PlaceholderSet:
		return r.placeholderSet(ctx, k.PlaceholderSet)
	}
	// DecodeHostdToProxyd refuses a record with no kind, so this is a
	// kind the receiver has no handler for yet: a CA message
	// (internal/proxyd/ca).
	_ = m.Close()
	return r.noHandler()
}

// noHandler refuses a message the receiver has no handler for, and
// ends the channel, so no stream is served without the CA or the
// placeholder it needs (SEC05-default-deny).
func (r *Receiver) noHandler() error {
	r.refused(Event{Rule: RuleControlRefused, Check: egressmsg.CheckMessageForm},
		slog.String("reason", "a message kind the receiver has no handler for"))
	return errors.New("handoff: a message kind the receiver has no handler for")
}

// controlKindIsHandoffSocket reports whether a refused control record
// decodes far enough to say it is a HandoffSocket, so its refusal is
// logged with handoff-socket-refused (S07-05-stream-hand-off, "From
// `wb-hostd`"). It only picks the log rule.
func controlKindIsHandoffSocket(record []byte) bool {
	var m egressv1.HostdToProxyd
	_ = proto.Unmarshal(record, &m)
	return m.GetHandoffSocket() != nil
}

// refusalAttrs are an egressmsg refusal's log attributes without the
// check, which refused adds.
func refusalAttrs(ref *egressmsg.Refusal) []slog.Attr {
	return []slog.Attr{slog.String("field", ref.Field), slog.String("reason", ref.Error())}
}

// start applies ProxydStart: the names each VM's second wildcard count
// already holds for its active period (S07-06-name-mapping, "Wildcard
// budget, second layer").
func (r *Receiver) start(f *os.File) error {
	defer func() { _ = f.Close() }()
	var p egressv1.ProxydStartPayload
	ref := egressmsg.ReadPayload(f, &p)
	if ref == nil {
		ref = egressmsg.CheckProxydStart(&p)
	}
	if ref != nil {
		r.refused(Event{Rule: RuleControlRefused, Check: ref.Check}, refusalAttrs(ref)...)
		return ref
	}
	sets := make(map[string][]dnsname.Name, len(p.GetWildcardNames()))
	for _, set := range p.GetWildcardNames() {
		names, ref := canonicalNames(set.GetNames())
		if ref != nil {
			r.refused(Event{VM: set.GetVm(), Rule: RuleControlRefused, Check: ref.Check}, refusalAttrs(ref)...)
			return ref
		}
		sets[set.GetVm()] = append(sets[set.GetVm()], names...)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for slot, names := range sets {
		r.vm(slot).copy.countWildcard(names)
	}
	return nil
}

// vm returns the state of a slot that egressmsg checked, making it
// on first use. The caller holds the lock.
func (r *Receiver) vm(slot string) *vmState {
	st, ok := r.vms[slot]
	if !ok {
		st = &vmState{slot: slot, copy: newMapping()}
		r.vms[slot] = st
	}
	return st
}

// addSocket checks a HandoffSocket (S07-05-stream-hand-off, "From
// `wb-hostd`", SEC08-proj-isolation) and queues takeSocket on the VM's
// worker. The form and the VM slot are checked. This checks the
// descriptor's type, the generation, and the number, which must be
// above the one held for the VM (S07-20-handoff-sockets, "Identity"). A
// refusal ends the control channel, as control.proto says. A fresh
// socket lets the next PolicyChange's sequence start at 1 again.
func (r *Receiver) addSocket(m *egressv1.HandoffSocket, f *os.File) error {
	slot, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	ch, err := fdchan.New(f, egressmsg.MaxRecord)
	if err != nil {
		r.refused(Event{VM: slot, Generation: gen, Rule: RuleHandoffSocketRefused, Check: CheckSocketType},
			slog.Uint64("number", number), slog.String("reason", err.Error()))
		return fmt.Errorf("handoff: HandoffSocket: %w", err)
	}
	r.mu.Lock()
	st := r.vm(slot)
	heldGen, heldNumber := st.generation, st.number
	ok := gen >= heldGen && number > heldNumber
	if ok {
		st.generation, st.number = gen, number
		if m.GetFresh() {
			st.sequence = 0
		}
	}
	r.mu.Unlock()
	switch {
	case gen < heldGen:
		_ = ch.Close()
		r.refused(Event{VM: slot, Generation: gen, Rule: RuleHandoffSocketRefused, Check: CheckGenerationOlder},
			slog.Uint64("number", number), slog.Uint64("held_generation", heldGen))
		return fmt.Errorf("handoff: HandoffSocket for %s: generation %d is older than %d", slot, gen, heldGen)
	case !ok:
		_ = ch.Close()
		r.refused(Event{VM: slot, Generation: gen, Rule: RuleHandoffSocketRefused, Check: CheckNumber},
			slog.Uint64("number", number), slog.Uint64("held_number", heldNumber))
		return fmt.Errorf("handoff: HandoffSocket for %s: number %d isn't above %d", slot, number, heldNumber)
	}
	r.enqueue(slot, job{
		run:  func() { r.takeSocket(m, ch) },
		drop: func() { _ = ch.Close() },
	})
	return nil
}

// takeSocket holds a checked HandoffSocket's socket as the VM's, in the
// order of S07-20-handoff-sockets, "`wb-proxyd`'s end": it closes the
// old socket and its streams, clears what the VM's previous run left
// when the socket is fresh (S07-06-name-mapping, "Lifetime"), sends
// wb-proxyd's version record on the new socket, sends the
// HandoffSocketAck to wb-hostd, and only then starts the socket's
// reader. A version record that can't be sent closes the socket, which
// is reported with handoff-socket-ended and version-record in place of
// the ack. An ack that can't be sent ends the control channel.
func (r *Receiver) takeSocket(m *egressv1.HandoffSocket, ch Conn) {
	slot, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = ch.Close()
		return
	}
	st := r.vm(slot)
	old := st.sock
	// The old socket is marked closed under the same lock that holds the
	// new one, so no message of it changes the VM's state after this, and
	// it sends no HandoffSocketClosed.
	var finishOld func()
	if old != nil {
		finishOld = old.markClosed()
	}
	if m.GetFresh() {
		st.clear()
	}
	s := newSocket(r, st, gen, number, ch)
	st.sock = s
	r.mu.Unlock()
	if old != nil {
		r.log.LogAttrs(context.Background(), slog.LevelInfo, "hand-off socket replaced",
			slog.String("vm", slot), slog.Uint64("old_generation", old.gen), slog.Uint64("old_number", old.number),
			slog.Uint64("generation", gen), slog.Uint64("number", number))
	}
	if m.GetFresh() {
		r.log.LogAttrs(context.Background(), slog.LevelInfo, "VM state cleared at a fresh start",
			slog.String("rule", RuleFreshStart), slog.String("decision", "clear"),
			slog.String("vm", slot), slog.Uint64("generation", gen), slog.Uint64("number", number))
	}
	if finishOld != nil {
		finishOld()
	}
	if err := ch.Send(hostversion.Record(r.cfg.Version), nil); err != nil {
		s.closeReported(closing{
			rule: RuleHandoffSocketEnded, check: egressmsg.CheckVersionRecord, reported: egressmsg.CheckVersionRecord,
		}, slog.String("error", err.Error()))
		return
	}
	// The ack goes before the socket's reader starts, so no
	// HandoffSocketClosed for this socket can reach wb-hostd before it
	// (S07-20-handoff-sockets, "`wb-proxyd`'s end"). wb-hostd keeps its
	// copy of this socket's other end until the ack, and wb-netd sends
	// nothing on it before then.
	if err := r.sendHostd(&egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketAck{
		HandoffSocketAck: &egressv1.HandoffSocketAck{Vm: slot, Generation: gen, Number: number},
	}}); err != nil {
		s.close()
		r.endControl(err)
		return
	}
	s.run()
}

// endSockets runs a HandoffSocketEnd (S07-21-vm-end, "The end
// exchange"): it closes the VM's socket of the generation when its
// number is at or below the one named, with every stream that came on
// it and with no HandoffSocketClosed, and answers HandoffSocketEnded
// with the same four values, also when it held no such socket. Earlier
// sockets of the VM closed when they were replaced. An answer that
// can't be sent ends the control channel.
func (r *Receiver) endSockets(m *egressv1.HandoffSocketEnd) {
	slot, gen, number := m.GetVm(), m.GetGeneration(), m.GetNumber()
	r.mu.Lock()
	var finish func()
	var closed uint64
	if s := r.vm(slot).sock; s != nil && s.gen == gen && s.number <= number {
		finish, closed = s.markClosed(), s.number
	}
	r.mu.Unlock()
	if finish != nil {
		finish()
	}
	r.log.LogAttrs(context.Background(), slog.LevelInfo, "hand-off sockets ended",
		slog.String("rule", RuleHandoffSocketEnd), slog.String("decision", "close"),
		slog.String("vm", slot), slog.Uint64("generation", gen), slog.Uint64("number", number),
		slog.Bool("stop", m.GetStop()), slog.Uint64("closed_number", closed))
	// A stop end's steps 2 and 3 and the sequence of the VM's last event
	// record are I512's (S07-21-vm-end, "Order at a VM stop"). Until it
	// builds them, every answer names the sequence 0, which a socket end's
	// answer must.
	err := r.sendHostd(&egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketEnded{
		HandoffSocketEnded: &egressv1.HandoffSocketEnded{
			Vm: slot, Generation: gen, Number: number, Stop: m.GetStop(),
		},
	}})
	if err != nil {
		r.endControl(err)
	}
	// After the answer, as S07-21-vm-end's order puts the stop's own steps
	// after the sockets close: wb-proxyd keeps no placeholder state of a
	// stopped VM (S09-05-credentials, "Made by `wb-proxyd`").
	if m.GetStop() {
		r.forgetPlaceholders(slot)
	}
}

// clear drops what a VM's previous run left at a start that cleared its
// state (S07-06-name-mapping, "Lifetime"): the copy of the name mapping,
// the wildcard names and the effective policy. With no policy every
// report and stream is refused until the run's first PolicyChange
// (SEC05-default-deny). addSocket reset the sequence, so that change's
// may start at 1 again. The generation and number stay: wb-hostd only
// increases them. The caller holds the lock and has closed the VM's
// socket.
func (st *vmState) clear() {
	st.copy = newMapping()
	st.period++
	st.policy = nil
}

// job is one message's steps on a VM's worker. drop, when set, closes
// what run would have taken when the receiver closes before it runs.
type job struct {
	run  func()
	drop func()
}

// enqueue queues a job on the VM's worker, and starts the worker when
// none runs. A job queued after the receiver closed is dropped.
func (r *Receiver) enqueue(slot string, j job) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		j.dropped()
		return
	}
	st := r.vm(slot)
	st.jobs = append(st.jobs, j)
	if st.working {
		r.mu.Unlock()
		return
	}
	st.working = true
	r.wg.Add(1)
	r.mu.Unlock()
	go r.work(st)
}

// work runs the VM's jobs in order until none is left. Once the
// receiver closed it drops the rest.
func (r *Receiver) work(st *vmState) {
	defer r.wg.Done()
	for {
		r.mu.Lock()
		if len(st.jobs) == 0 {
			st.working = false
			r.mu.Unlock()
			return
		}
		j := st.jobs[0]
		st.jobs[0] = job{}
		st.jobs = st.jobs[1:]
		closed := r.closed
		r.mu.Unlock()
		if closed {
			j.dropped()
			continue
		}
		j.run()
	}
}

func (j job) dropped() {
	if j.drop != nil {
		j.drop()
	}
}

// endControl ends the control channel for a notice a socket step
// couldn't send, and keeps the cause for Serve to return
// (S07-20-handoff-sockets, "`wb-proxyd`'s end").
func (r *Receiver) endControl(cause error) {
	r.mu.Lock()
	if r.cause == nil {
		r.cause = cause
	}
	ctl := r.ctl
	r.mu.Unlock()
	r.log.LogAttrs(context.Background(), slog.LevelError, "control channel ended: a notice to wb-hostd wasn't sent",
		slog.String("error", cause.Error()))
	if ctl != nil {
		_ = ctl.Close()
	}
}

// controlCause returns why a socket step ended the control channel, or
// nil.
func (r *Receiver) controlCause() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cause
}

// newActivePeriod applies an ActivePeriodStart: it clears the VM's
// wildcard names, the second count of S07-06-name-mapping, "Wildcard
// budget, second layer". The copy of the name mapping stays, as
// wb-netd's mapping does.
func (r *Receiver) newActivePeriod(slot string) {
	r.mu.Lock()
	st := r.vm(slot)
	st.copy.newPeriod()
	st.period++
	r.mu.Unlock()
	r.log.LogAttrs(context.Background(), slog.LevelInfo, "wildcard names cleared for a new active period",
		slog.String("rule", RuleActivePeriodStart), slog.String("decision", "clear"), slog.String("vm", slot))
}

// checkPolicy checks a PolicyChange (S07-05-stream-hand-off, "Policy
// order"): it reads and checks the policy and its sequence, and queues
// applyPolicy on the VM's worker.
func (r *Receiver) checkPolicy(ctx context.Context, slot string, seq uint64, f *os.File) error {
	p, err := r.readPolicy(ctx, slot, f)
	if err != nil {
		return err
	}
	r.mu.Lock()
	st := r.vm(slot)
	held := st.sequence
	if seq > held {
		st.sequence = seq
	}
	r.mu.Unlock()
	if seq <= held {
		r.refused(Event{VM: slot, Rule: RuleControlRefused, Check: CheckSequence},
			slog.Uint64("sequence", seq), slog.Uint64("held_sequence", held))
		return fmt.Errorf("handoff: PolicyChange for %s: sequence %d isn't above %d", slot, seq, held)
	}
	r.enqueue(slot, job{run: func() { r.applyPolicy(slot, seq, p) }})
	return nil
}

// applyPolicy applies a checked PolicyChange: it rechecks each open
// stream of the VM and resets those the policy no longer allows
// (S07-01-per-vm-policy, "Open streams"), and then acknowledges. An
// acknowledgment that can't be sent ends the control channel.
func (r *Receiver) applyPolicy(slot string, seq uint64, p *policy.Policy) {
	r.mu.Lock()
	st := r.vm(slot)
	st.policy = p
	var open []*Stream
	if st.sock != nil {
		open = st.sock.openStreams()
	}
	r.mu.Unlock()
	for _, s := range open {
		// A stream that something else ended first isn't logged again.
		if check := s.recheck(p); check != "" && s.Reset() {
			r.refused(Event{VM: slot, Generation: s.Generation, Rule: RulePolicyRecomputed, Check: check},
				streamAttrs(s)...)
		}
	}
	err := r.sendHostd(&egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PolicyAck{
		PolicyAck: &egressv1.PolicyAck{Vm: slot, Sequence: seq},
	}})
	if err != nil {
		r.endControl(err)
	}
}

// readPolicy reads a PolicyChange's payload and checks it with
// policy.FromProto.
func (r *Receiver) readPolicy(ctx context.Context, slot string, f *os.File) (*policy.Policy, error) {
	defer func() { _ = f.Close() }()
	var m policyv1.EffectivePolicy
	if ref := egressmsg.ReadPayload(f, &m); ref != nil {
		r.refused(Event{VM: slot, Rule: RuleControlRefused, Check: ref.Check}, refusalAttrs(ref)...)
		return nil, ref
	}
	p, pref := policy.FromProto(ctx, &m)
	if pref != nil {
		r.refused(Event{VM: slot, Rule: RuleControlRefused, Check: CheckPolicy},
			slog.String("policy_rule", pref.Rule), slog.String("field", pref.Field))
		return nil, pref
	}
	return p, nil
}

// sendHostd sends a message to wb-hostd on the control channel, in one
// attempt.
func (r *Receiver) sendHostd(m *egressv1.ProxydToHostd) error {
	b, err := egressmsg.Marshal(m)
	if err != nil {
		return fmt.Errorf("handoff: encode a message to wb-hostd: %w", err)
	}
	r.mu.Lock()
	ctl := r.ctl
	r.mu.Unlock()
	if ctl == nil {
		return errors.New("handoff: no control channel")
	}
	if err := ctl.Send(b, nil); err != nil {
		return fmt.Errorf("handoff: send to wb-hostd: %w", err)
	}
	return nil
}

// refused logs a refusal with its rule and check, through ratelog, and
// gives it to the audit hook.
func (r *Receiver) refused(e Event, attrs ...slog.Attr) {
	r.decided("egress hand-off refused", "refuse", e, attrs...)
}

// decided logs a decision with its rule and check, through ratelog, and
// gives it to the audit hook.
func (r *Receiver) decided(msg, decision string, e Event, attrs ...slog.Attr) {
	all := make([]slog.Attr, 0, len(attrs)+5)
	all = append(all, slog.String("rule", e.Rule), slog.String("decision", decision))
	if e.Check != "" {
		all = append(all, slog.String("check", string(e.Check)))
	}
	if e.VM != "" {
		all = append(all, slog.String("vm", e.VM))
	}
	if e.Generation != 0 {
		all = append(all, slog.Uint64("generation", e.Generation))
	}
	all = append(all, attrs...)
	r.log.LogAttrs(context.Background(), slog.LevelWarn, msg, all...)
	if r.cfg.Audit != nil {
		r.cfg.Audit.Refused(e)
	}
}

// Close closes every hand-off socket and every stream that came on one,
// and waits for the sockets' goroutines. Serve calls it when the control
// channel ends.
func (r *Receiver) Close() {
	r.mu.Lock()
	r.closed = true
	var socks []*socket
	for _, st := range r.vms {
		if st.sock != nil {
			socks = append(socks, st.sock)
		}
	}
	r.mu.Unlock()
	for _, s := range socks {
		s.close()
	}
	r.wg.Wait()
}
