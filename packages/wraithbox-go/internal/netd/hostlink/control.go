package hostlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"syscall"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	policyv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/policy/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/synth"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
)

// HandoffTarget takes each new hand-off socket: the handoff.Sender.
type HandoffTarget interface {
	Replace(conn handoff.Conn, generation, number uint64) error
}

// PolicyTarget takes each new effective policy of the VM. wb-netd's
// name and port policies read it.
type PolicyTarget interface {
	ApplyPolicy(p *policy.Policy)
}

// PeriodTarget takes each new active period of the VM: the DNS
// resolver, which clears its wildcard debits (S07-03-dns, "Wildcard
// budget").
type PeriodTarget interface {
	NewActivePeriod()
}

// ControlConfig is what a Control needs.
type ControlConfig struct {
	// Conn is the control channel wb-netd inherited.
	Conn Conn
	// Own is the build version the version record carries.
	Own string
	// Log takes the log records. Nil is slog.Default.
	Log *slog.Logger
	// Events takes each refused hand-off socket, with its rule, for the
	// VM's event channel (S07-20-handoff-sockets, "Audit",
	// SEC10-audit). Nil sends none, for tests.
	Events netd.Events
	// Handoff, Policy and Period take the hand-off sockets, the
	// policies and the new active periods.
	Handoff HandoffTarget
	Policy  PolicyTarget
	Period  PeriodTarget
	// SocketType reports a descriptor's family and type. Nil is
	// fdchan.SocketType.
	SocketType func(syscall.Conn) (family, sockType int, err error)
	// NewHandoffConn makes a hand-off socket of a descriptor, and closes
	// the descriptor. Nil is fdchan.New with egressmsg.MaxRecord.
	NewHandoffConn func(f *os.File) (handoff.Conn, error)
	// VersionTimeout bounds the wait for wb-hostd's version record.
	// Zero is hostversion.Timeout.
	VersionTimeout time.Duration
}

// Kept is what NetdStart gives a new wb-netd: its VM and generation, its
// link's addressing (S07-02-packet-path, "Addressing"), the kept name
// mapping and the wildcard budget's state (S04-07-supervision,
// "The kept name mapping"). The pool holds each kept address for its
// name until it is released (synth.New).
type Kept struct {
	VM         string
	Generation uint64
	Link       egressmsg.Link
	Entries    []synth.Entry
	Debited    []dnsname.Name
	DebitCount int
}

// Control serves wb-netd's control channel. Start reads the start
// message, then Serve takes the hand-off sockets, the policy changes
// and the starts of new active periods until the channel ends. A
// message of the wrong form or order, or a policy change wb-netd can't
// apply, ends the channel (control.proto).
// A hand-off socket that isn't wb-netd's is refused, and the channel
// goes on (S04-07-supervision, "New hand-off sockets").
type Control struct {
	cfg   ControlConfig
	rec   *netd.Recorder
	order egressmsg.StartOrder
	kept  Kept
	seq   uint64 // the last policy change's sequence
	held  uint64 // the number of the hand-off socket held, 0 for none
}

// NewControl returns a Control for cfg.
func NewControl(cfg ControlConfig) (*Control, error) {
	if cfg.Conn == nil || cfg.Handoff == nil || cfg.Policy == nil || cfg.Period == nil {
		return nil, errors.New("hostlink: a control channel needs Conn, Handoff, Policy and Period")
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.SocketType == nil {
		cfg.SocketType = fdchan.SocketType
	}
	if cfg.VersionTimeout == 0 {
		cfg.VersionTimeout = hostversion.Timeout
	}
	if cfg.NewHandoffConn == nil {
		cfg.NewHandoffConn = func(f *os.File) (handoff.Conn, error) {
			return fdchan.New(f, egressmsg.MaxRecord)
		}
	}
	return &Control{cfg: cfg, rec: netd.NewRecorder(cfg.Log, cfg.Events)}, nil
}

// Recorder returns the control channel's recorder, for its counts.
func (c *Control) Recorder() *netd.Recorder { return c.rec }

// Start exchanges version records, wb-hostd's within the version
// timeout, then reads NetdStart and its payload and returns what it
// kept. An error ends the channel.
func (c *Control) Start() (Kept, error) {
	if err := c.cfg.Conn.Send(hostversion.Record(c.cfg.Own), nil); err != nil {
		return Kept{}, c.fail("send-version-record", err)
	}
	check, err := versionRecord(c.cfg.Conn, c.cfg.Log, c.cfg.Own, c.cfg.VersionTimeout)
	if errors.Is(err, io.EOF) {
		return Kept{}, c.ended(context.Background(), err)
	}
	if err != nil {
		return Kept{}, c.fail(check, err)
	}
	msg, file, err := c.next(context.Background())
	if err != nil {
		return Kept{}, err
	}
	defer func() { _ = file.Close() }()
	start := msg.GetNetdStart()
	if start == nil {
		// StartOrder refuses any other first message, so this isn't
		// reached. It fails closed if it ever is.
		return Kept{}, c.fail("message-form", errors.New("the first message isn't netd_start"))
	}
	return c.start(start, file)
}

// start reads the NetdStartPayload of a NetdStart.
func (c *Control) start(m *egressv1.NetdStart, file *os.File) (Kept, error) {
	p := &egressv1.NetdStartPayload{}
	if ref := egressmsg.ReadPayload(file, p); ref != nil {
		return Kept{}, c.fail(string(ref.Check), ref)
	}
	if ref := egressmsg.CheckNetdStart(p); ref != nil {
		return Kept{}, c.fail(string(ref.Check), ref)
	}
	// DecodeHostdToNetd checked the addressing (egressmsg.CheckAddressing).
	link, _ := egressmsg.LinkOf(m)
	k := Kept{VM: m.GetVm(), Generation: m.GetGeneration(), Link: link, DebitCount: int(p.GetDebitCount())}
	for _, e := range p.GetEntries() {
		// CheckNetdStart checked each name and address.
		name, _ := egressmsg.Name("entries.name", e.GetName())
		k.Entries = append(k.Entries, synth.Entry{Name: name, Addr: egressmsg.AddrFromWire(e.GetAddress())})
	}
	for _, s := range p.GetDebited() {
		name, _ := egressmsg.Name("debited", s)
		k.Debited = append(k.Debited, name)
	}
	c.kept = k
	c.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "netd start",
		slog.String("vm", k.VM), slog.Uint64("generation", k.Generation),
		slog.Int("entries", len(k.Entries)), slog.Int("debited", len(k.Debited)), slog.Int("debit_count", k.DebitCount))
	return k, nil
}

// Serve takes hand-off sockets, policy changes and starts of new active
// periods until the channel ends, or ctx does, and returns why. It
// closes the channel.
func (c *Control) Serve(ctx context.Context) error {
	stop := context.AfterFunc(ctx, func() { _ = c.cfg.Conn.Close() })
	defer stop()
	defer func() { _ = c.cfg.Conn.Close() }()
	for {
		msg, file, err := c.next(ctx)
		if err != nil {
			return err
		}
		switch k := msg.GetKind().(type) {
		case *egressv1.HostdToNetd_HandoffSocket:
			err = c.handoffSocket(k.HandoffSocket, file)
		case *egressv1.HostdToNetd_PolicyChange:
			err = c.policyChange(ctx, k.PolicyChange, file)
		case *egressv1.HostdToNetd_ActivePeriodStart:
			err = c.activePeriodStart(k.ActivePeriodStart)
		}
		if file != nil {
			_ = file.Close()
		}
		if err != nil {
			return err
		}
	}
}

// next reads and checks the next control message. The caller closes
// its descriptor, nil for an ActivePeriodStart, which takes none. A
// read that fails because wb-hostd closed the channel, or ctx ended,
// isn't a refusal.
func (c *Control) next(ctx context.Context) (*egressv1.HostdToNetd, *os.File, error) {
	m, err := c.cfg.Conn.Recv()
	if refusal, ok := errors.AsType[*fdchan.Refusal](err); ok {
		// fdchan logged it and closed its descriptors.
		return nil, nil, c.fail(string(refusal.Rule), err)
	}
	if err != nil {
		return nil, nil, c.ended(ctx, err)
	}
	msg, ref := egressmsg.DecodeHostdToNetd(m.Record, m.File != nil)
	if ref == nil {
		ref = c.order.NextNetd(msg)
	}
	if ref != nil {
		_ = m.Close()
		return nil, nil, c.fail(string(ref.Check), ref)
	}
	return msg, m.File, nil
}

// handoffSocket takes a new hand-off socket and sends HandoffSocketHeld
// for it (S07-20-handoff-sockets, "`wb-netd`'s end"), or refuses it
// when its VM or generation isn't wb-netd's own, its number isn't above
// the one held, or its descriptor isn't an AF_UNIX SOCK_DGRAM socket
// (S04-07-supervision, "New hand-off sockets"). A refusal closes the
// descriptor and is recorded with handoff-socket-refused, on the event
// channel too, and the channel goes on. A socket the Sender ended
// because its version record couldn't be sent gets no
// HandoffSocketHeld. A HandoffSocketHeld that can't be sent ends the
// channel.
func (c *Control) handoffSocket(m *egressv1.HandoffSocket, file *os.File) error {
	attrs := []slog.Attr{
		slog.String("vm", m.GetVm()), slog.Uint64("generation", m.GetGeneration()),
		slog.Uint64("number", m.GetNumber()),
	}
	refuse := func(check string, err error) {
		// Recorded, and queued on the event channel, before the
		// descriptor is closed (S07-20-handoff-sockets, "Audit").
		c.rec.Record(netd.Refuse, netd.RuleHandoffSocketRefused, append(attrs,
			slog.String("check", check), slog.String("error", err.Error()))...)
		_ = file.Close()
	}
	switch {
	case m.GetVm() != c.kept.VM:
		refuse("vm", fmt.Errorf("another VM than %s", c.kept.VM))
		return nil
	case m.GetGeneration() != c.kept.Generation:
		refuse("generation", fmt.Errorf("another generation than %d", c.kept.Generation))
		return nil
	case m.GetNumber() <= c.held:
		// A socket at or below the one held is an old one, or a repeat
		// (S04-07-supervision, "New hand-off sockets").
		refuse("number", fmt.Errorf("number %d isn't above %d, the one held", m.GetNumber(), c.held))
		return nil
	}
	family, sockType, err := c.cfg.SocketType(file)
	if err == nil && (family != syscall.AF_UNIX || sockType != syscall.SOCK_DGRAM) {
		err = fmt.Errorf("family %d, type %d, want AF_UNIX SOCK_DGRAM", family, sockType)
	}
	if err != nil {
		refuse("socket-type", err)
		return nil
	}
	conn, err := c.cfg.NewHandoffConn(file)
	if err != nil {
		refuse("socket", err)
		return nil
	}
	c.held = m.GetNumber()
	if err := c.cfg.Handoff.Replace(conn, m.GetGeneration(), m.GetNumber()); err != nil {
		// The Sender ended the socket and recorded handoff-socket-ended.
		// No HandoffSocketHeld goes for a socket wb-netd ended
		// (S07-20-handoff-sockets, "`wb-netd`'s end").
		c.cfg.Log.LogAttrs(context.Background(), slog.LevelWarn, "netd hand-off socket ended before it was held",
			append(attrs, slog.String("rule", string(netd.RuleHandoffSocketEnded)), slog.String("decision", "withhold-held"),
				slog.String("check", "version-record"), slog.String("error", err.Error()))...)
		return nil
	}
	c.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "netd hand-off socket accepted",
		append(attrs, slog.String("decision", "accept"))...)
	held, err := egressmsg.Marshal(&egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_HandoffSocketHeld{
		HandoffSocketHeld: &egressv1.HandoffSocketHeld{Generation: m.GetGeneration(), Number: m.GetNumber()},
	}})
	if err == nil {
		err = c.cfg.Conn.Send(held, nil)
	}
	if err != nil {
		return c.fail("send-handoff-held", err)
	}
	return nil
}

// policyChange reads a new effective policy, applies it, and sends the
// PolicyAck (S07-05-stream-hand-off, "Policy order"). A change for
// another VM, with a sequence that doesn't increase, or with a payload
// or policy that is refused ends the channel.
func (c *Control) policyChange(ctx context.Context, m *egressv1.PolicyChange, file *os.File) error {
	switch {
	case m.GetVm() != c.kept.VM:
		return c.fail("vm", fmt.Errorf("a policy change for %q, not %s", m.GetVm(), c.kept.VM))
	case m.GetSequence() <= c.seq:
		return c.fail("sequence", fmt.Errorf("sequence %d after %d", m.GetSequence(), c.seq))
	}
	ep := &policyv1.EffectivePolicy{}
	if ref := egressmsg.ReadPayload(file, ep); ref != nil {
		return c.fail(string(ref.Check), ref)
	}
	p, pref := policy.FromProto(ctx, ep)
	if pref != nil {
		return c.fail(pref.Rule, pref)
	}
	c.seq = m.GetSequence()
	c.cfg.Policy.ApplyPolicy(p)
	ack, err := egressmsg.Marshal(&egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_PolicyAck{
		PolicyAck: &egressv1.PolicyAck{Vm: c.kept.VM, Sequence: m.GetSequence()},
	}})
	if err == nil {
		err = c.cfg.Conn.Send(ack, nil)
	}
	if err != nil {
		return c.fail("send-policy-ack", err)
	}
	return nil
}

// activePeriodStart clears the wildcard budget's debits for the VM's
// new active period (S07-03-dns, "Wildcard budget"), and logs it with
// active-period-start. One for another VM than wb-netd's own ends the
// channel, as a policy change for another VM does. It has no
// acknowledgment (control.proto): wb-netd decides its control messages
// in order.
func (c *Control) activePeriodStart(m *egressv1.ActivePeriodStart) error {
	if m.GetVm() != c.kept.VM {
		return c.fail("vm", fmt.Errorf("an active period start for %q, not %s", m.GetVm(), c.kept.VM))
	}
	c.cfg.Period.NewActivePeriod()
	c.cfg.Log.LogAttrs(context.Background(), slog.LevelInfo, "netd new active period",
		slog.String("rule", string(netd.RuleActivePeriodStart)), slog.String("decision", "clear"),
		slog.String("vm", m.GetVm()))
	return nil
}

// ended logs a control channel that ended without a refused message:
// wb-hostd closed it, ctx ended and Serve closed it, or the read failed.
// It closes the channel and returns the error.
func (c *Control) ended(ctx context.Context, err error) error {
	reason := "read failed"
	switch {
	case ctx.Err() != nil:
		reason = "stopped"
		err = context.Cause(ctx)
	case errors.Is(err, io.EOF):
		reason = "wb-hostd closed the control channel"
	}
	_ = c.cfg.Conn.Close()
	c.cfg.Log.LogAttrs(context.Background(), slog.LevelWarn, "netd control channel ended",
		slog.String("reason", reason), slog.String("error", err.Error()))
	return fmt.Errorf("hostlink: control channel: %s: %w", reason, err)
}

// fail logs why the control channel ends, with the rule
// control-message-refused and the check, closes it, and returns the
// error.
func (c *Control) fail(check string, err error) error {
	c.rec.Note(netd.RuleControlMessageRefused, slog.String("check", check),
		slog.String("decision", "end-channel"), slog.String("error", err.Error()))
	_ = c.cfg.Conn.Close()
	return fmt.Errorf("hostlink: control channel: %s: %w", check, err)
}
