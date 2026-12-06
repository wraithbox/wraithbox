package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/dns"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/hostlink"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/stack"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/synth"
)

// closeTimeout bounds the flush of the event channel at the end. It
// outlasts eventchan.BlockAfter, so a record whose first write found the
// channel full is still written.
const closeTimeout = 3 * time.Second

// The rules of wb-netd's end (S04-09-netd-start, "Start interface").
const (
	// ruleStopped: wb-hostd closed the control channel, and wb-netd
	// exits 0.
	ruleStopped = "netd-stopped"
	// ruleFailed: the start, the control channel or the packet transport
	// failed or ended, and wb-netd exits 1.
	ruleFailed = "netd-failed"
)

// buildPort is the guest port of the build connection: its sshd
// (S07-18-build-network, "The connection").
const buildPort = 22

// daemon is one VM's wb-netd once its start message is read. The build
// VM's has no event channel, pool or DNS server, and a session VM's no
// build connection.
type daemon struct {
	log     *slog.Logger
	ch      *channels
	link    *gate
	sender  *handoff.Sender
	late    *lateEvents
	control *hostlink.Control
	acct    *hostlink.Accounting
	events  *eventchan.Sender
	vm      eventchan.VM
	pool    *synth.Pool
	dns     *dns.Resolver
	stack   *stack.Stack
	conn    *handoff.Build
}

// serve starts the drain, reads the start message, builds the stack and
// serves until the control channel or the transport ends. It returns
// the exit status.
func serve(ctx context.Context, log *slog.Logger, ch *channels, own string) int {
	d := &daemon{log: log, ch: ch}
	defer d.close()
	d.link = newGate(ch.transport, netd.DefaultMTU, netd.NewRecorder(log, nil))
	pol := &policies{}
	kept, err := d.start(own, pol)
	if err != nil {
		d.fail(ctx, "start", err)
		return 1
	}
	if err := d.build(own, kept, pol); err != nil {
		d.fail(ctx, "start", err)
		return 1
	}
	return d.run(ctx)
}

// start reads the start message. The hand-off sockets and the policies
// that come later on the control channel go to the Sender and to pol.
// The Sender and the control channel record their refusals through
// d.late, which build points at the VM's event channel once the start
// message named the VM.
func (d *daemon) start(own string, pol *policies) (hostlink.Kept, error) {
	d.late = newLateEvents(d.log)
	d.sender = handoff.New(handoff.Config{Own: own, Log: d.log, Events: d.late})
	var err error
	d.control, err = hostlink.NewControl(hostlink.ControlConfig{
		Conn: d.ch.control, Own: own, Log: d.log, Handoff: d.sender, Policy: pol, Period: d, Events: d.late,
		Build: d,
	})
	if err != nil {
		return hostlink.Kept{}, err
	}
	return d.control.Start()
}

// NewActivePeriod clears the DNS resolver's wildcard debits at wb-hostd's
// ActivePeriodStart (S07-03-dns, "Wildcard budget";
// hostlink.PeriodTarget). Only Serve calls it, which runs after build
// made the resolver.
func (d *daemon) NewActivePeriod() { d.dns.NewActivePeriod() }

// ConnectBuild makes one try at the build connection
// (hostlink.BuildConnector). Only Serve calls it, after build made the
// connection's relay, and only in build mode: a session VM's control
// channel refuses every BuildConnect first (SEC08-proj-isolation).
func (d *daemon) ConnectBuild(ctx context.Context, send func(theirs *os.File) error) error {
	if d.conn == nil {
		return errors.New("wb-netd: not the build VM's")
	}
	return d.conn.ConnectBuild(ctx, send)
}

// build makes the accounting writer, the event channel, the pool, the
// DNS server and the stack of the VM the start message named, or, for
// the build VM, the accounting writer, the stack and the build
// connection.
func (d *daemon) build(own string, kept hostlink.Kept, pol *policies) error {
	var err error
	d.acct, err = hostlink.NewAccounting(hostlink.AccountingConfig{Conn: d.ch.accounting, Own: own, Log: d.log})
	if err != nil {
		return err
	}
	if kept.Build {
		return d.buildVM(kept)
	}
	d.vm = eventchan.VM{Slot: eventchan.SlotOf(kept.VM), Generation: kept.Generation}
	d.events, err = eventchan.New(eventchan.Config{Conn: d.ch.events, Logger: d.log, Own: &d.vm})
	if err != nil {
		return err
	}
	// From here on the hand-off refusals reach the event channel
	// (S07-20-handoff-sockets, "Audit", SEC10-audit). The pool, the DNS
	// server and the stack record through d.late too, so close can stop
	// all their events before the VM's runs end.
	d.late.set(runEvents{s: d.events, vm: d.vm})
	host := hostState{s: d.events, vm: d.vm}
	d.pool, err = synth.New(netd.DefaultSynthetic, kept.Entries, synth.Deps{
		Accounting: d.acct, Reports: demoNoReports{}, Ports: pol, HandOff: demoPass{log: d.log}, Log: d.log, Events: d.late,
	})
	if err != nil {
		return err
	}
	d.dns, err = dns.New(dns.Config{
		Addresses: d.pool, Accounting: d.acct, Names: pol, Host: host,
		Debited: kept.Debited, DebitCount: kept.DebitCount, Log: d.log, Events: d.late,
	})
	if err != nil {
		return err
	}
	// No DNS over TCP (S07-03-dns): a nil hook resets it with
	// gateway-port-refused.
	d.stack, err = stack.New(stackConfig(kept, false), d.link, netd.Hooks{
		Stream: netd.HostStateStreams{Policy: d.pool, Host: host}, DNSOverUDP: d.dns, Events: d.late, Log: d.log,
	})
	return err
}

// buildVM makes the build VM's stack, in build mode with no hook, so it
// refuses all egress (S07-18-build-network, SEC05-default-deny), and the
// relay of its one connection to the guest's port 22. It has no event
// channel: its events are logged only.
func (d *daemon) buildVM(kept hostlink.Kept) error {
	d.late.none()
	var err error
	d.stack, err = stack.New(stackConfig(kept, true), d.link, netd.Hooks{Events: d.late, Log: d.log})
	if err != nil {
		return err
	}
	d.conn, err = handoff.NewBuild(handoff.BuildConfig{
		Dial: func(ctx context.Context) (netd.StreamConn, netd.Flow, error) {
			return d.stack.DialGuest(ctx, buildPort)
		},
		Log: d.log, Events: d.late,
	})
	return err
}

// stackConfig is the stack's configuration for the link kept names.
func stackConfig(kept hostlink.Kept, build bool) netd.Config {
	return netd.Config{
		GuestMAC: kept.Link.GuestMAC, GatewayMAC: kept.Link.GatewayMAC,
		Gateway: kept.Link.Gateway, Leased: kept.Link.Leased, Subnet: kept.Link.Subnet,
		Synthetic: netd.DefaultSynthetic, MTU: netd.DefaultMTU, Caps: netd.DefaultCaps(), Build: build,
	}
}

// run opens the link to the stack and serves until wb-hostd closes the
// control channel, the channel fails, or the transport does. It returns
// 0 only when wb-hostd closed the control channel.
func (d *daemon) run(ctx context.Context) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.link.open()
	stackDone := make(chan error, 1)
	controlDone := make(chan error, 1)
	poolDone := make(chan struct{})
	go func() {
		defer close(poolDone)
		if d.pool != nil {
			d.pool.Run(ctx)
		}
	}()
	go func() { stackDone <- d.stack.Run(ctx) }()
	go func() { controlDone <- d.control.Serve(ctx) }()
	var end, after error
	stopped := false
	select {
	case end = <-controlDone:
		// Only wb-hostd closing the control channel is a stop
		// (S04-09-netd-start, "Start interface").
		stopped = errors.Is(end, io.EOF)
		cancel()
		after = <-stackDone
	case err := <-stackDone:
		// The transport's end, an EOF included, is a failure: the VM
		// lost its network while wb-hostd still runs it.
		end = fmt.Errorf("the packet transport ended: %w", err)
		cancel()
		after = <-controlDone
	}
	<-poolDone
	if after != nil {
		// The other half's end after the cancel, kept for the log only.
		d.log.LogAttrs(ctx, slog.LevelDebug, "wb-netd half stopped", slog.String("reason", after.Error()))
	}
	if stopped {
		d.log.LogAttrs(ctx, slog.LevelInfo, "wb-netd stopped",
			slog.String("rule", ruleStopped), slog.String("decision", "stop"),
			slog.String("reason", end.Error()))
		return 0
	}
	d.fail(ctx, "serve", end)
	return 1
}

// fail logs why wb-netd ends early.
func (d *daemon) fail(ctx context.Context, step string, err error) {
	d.log.LogAttrs(ctx, slog.LevelError, "wb-netd failed",
		slog.String("rule", ruleFailed), slog.String("decision", "exit"),
		slog.String("step", step), slog.String("reason", err.Error()))
}

// close ends the hand-off socket, ends the VM's runs on the event
// channel and flushes it, then closes every channel. The hand-off
// socket ends first, so its handoff-socket-ended is counted before the
// runs end (S07-20-handoff-sockets, "Audit"). Its descriptor closes
// only after the flush: wb-proxyd reports a peer close with
// HandoffSocketClosed, and on a running VM wb-hostd ends this wb-netd
// for it (S07-20-handoff-sockets, "Who a failure is charged to"), which
// would cut the flush short. An event raised after the end, by a stream
// still closing, is logged as not sent with its rule (lateEvents.end).
// Each part may be missing after an early failure.
func (d *daemon) close() {
	if d.dns != nil {
		d.dns.Close()
	}
	if d.sender != nil {
		d.sender.End()
	}
	if d.late != nil {
		d.late.end()
	}
	if d.events != nil {
		// The open runs go to wb-hostd for the VM's stop record
		// (S09-11-audit, "Runs with a count").
		d.events.EndVM(d.vm)
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		_ = d.events.Close(ctx)
		cancel()
	}
	if d.sender != nil {
		d.sender.Close()
	}
	if d.acct != nil {
		_ = d.acct.Close()
	}
	// The stack closes the transport when its Run returns. A stack that
	// never ran left it open, and so did a start that failed.
	_ = d.link.Close()
	d.ch.close()
}
