// Command flood-netd is a wb-netd for netdproc's tests. It takes the
// start interface and the start message as wb-netd does, counts one
// refused frame in a run, and sends event records until its event
// channel refuses new work. At the stop it ends its VM's runs on the
// channel and closes it as cmd/wb-netd does, with the same timeout, so
// the open run reaches wb-hostd only when wb-hostd reads it. Built with
// -X main.mode=ignore-stop, it ignores the stop instead, keeps sending
// until it is killed, and logs once it has written past the stop
// allowance. Built with -X main.mode=stray-held, it sends a
// HandoffSocketHeld for a socket it was never given, after it
// acknowledged its first policy. Built with -X main.mode=close-control,
// it closes its control channel after it acknowledged its first policy,
// and runs until it is killed, so wb-hostd's next send on the channel
// fails. Built with -X main.mode=stray-build, it sends a
// BuildConnectFailed that answers no BuildConnect, after it
// acknowledged its first policy. Built with -X
// main.mode=accounting-in-flight, it first sends a copy of its end of
// the accounting channel over its packet transport, and then runs as
// without a mode.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"runtime/pprof"
	"sync"
	"syscall"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/hostlink"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
)

// closeTimeout is cmd/wb-netd's.
const closeTimeout = 3 * time.Second

const network = auditv1.EventClass_EVENT_CLASS_NETWORK_ACTIVITY

// pastAllowance is the records written, those before the stop included,
// after which wb-hostd's receiver has a record left past its stop
// allowance: the allowance (events.stopAllowance, 2 *
// eventchan.DefaultQueueCap), the slack of records it reads before its
// hold, which TestStopBoundsASenderThatIgnoresIt checks, and one.
const pastAllowance = 2*eventchan.DefaultQueueCap + 2 + 1

// mode is set by the linker: "ignore-stop", "stray-held",
// "stray-build", "close-control", "accounting-in-flight", or empty.
var mode string

// strayDelay is how long after the first policy a stray-held flood-netd
// sends its HandoffSocketHeld, so the PolicyAck that the start waits
// for goes first.
const strayDelay = 300 * time.Millisecond

func event() *auditv1.Event {
	return &auditv1.Event{
		Class: network, Decision: "allow", Rule: "egress-allow", DestinationHost: "github.com", DestinationPort: 443,
	}
}

// policies takes the policies. In the stray-held mode, the first one
// starts the send of a HandoffSocketHeld for socket 7 on control, and in
// the stray-build mode of a BuildConnectFailed. In
// the close-control mode, it starts the close of control.
type policies struct {
	control *fdchan.Channel
	log     *slog.Logger
	gen     *uint64
	once    sync.Once
}

func (p *policies) ApplyPolicy(*policy.Policy) {
	if mode == "close-control" {
		p.once.Do(func() { time.AfterFunc(strayDelay, p.closeControl) })
		return
	}
	stray := &egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_HandoffSocketHeld{
		HandoffSocketHeld: &egressv1.HandoffSocketHeld{Generation: *p.gen, Number: 7},
	}}
	switch mode {
	case "stray-held":
	case "stray-build":
		stray = &egressv1.NetdToHostd{Kind: &egressv1.NetdToHostd_BuildConnectFailed{
			BuildConnectFailed: &egressv1.BuildConnectFailed{Vm: "work", Generation: *p.gen, Rule: egressmsg.RuleBuildConnectTimeout},
		}}
	default:
		return
	}
	p.once.Do(func() {
		time.AfterFunc(strayDelay, func() {
			rec, err := egressmsg.Marshal(stray)
			if err == nil {
				_ = p.control.Send(rec, nil)
			}
		})
	})
}

func (p *policies) closeControl() {
	_ = p.control.Close()
	p.log.Info("flood-netd closed its control channel")
}

// periods takes the starts of new active periods. flood-netd keeps no
// wildcard debits, so it has none to clear.
type periods struct{}

func (periods) NewActivePeriod() {}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	dumpOnQuit()
	if err := run(log); err != nil {
		log.Error("flood-netd failed", "error", err.Error())
		os.Exit(1)
	}
}

// dumpOnQuit writes the goroutines, grouped by stack, to stderr at a
// SIGQUIT and exits with status 2. wb-hostd's log pipe keeps at most
// 100 lines a second, and the runtime's own SIGQUIT traceback, one
// stack per goroutine, runs past that and loses most of its lines
// (#874). The grouped dump fits.
func dumpOnQuit() {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGQUIT)
	go func() {
		<-quit
		_ = pprof.Lookup("goroutine").WriteTo(os.Stderr, 1)
		os.Exit(2)
	}()
}

func run(log *slog.Logger) error {
	control, err := fdchan.New(os.NewFile(3, "control"), egressmsg.MaxRecord)
	if err != nil {
		return err
	}
	// wb-hostd's accounting reader ends a wb-netd whose version record
	// doesn't come within hostversion.Timeout, as cmd/wb-netd sends it
	// (hostlink.NewAccounting). Without it, a run slower than that was
	// killed in silence (#874). The deferred close keeps the channel
	// from being collected and closed while flood-netd runs.
	if mode == "accounting-in-flight" {
		if err := sendAccountingAway(log); err != nil {
			return err
		}
	}
	accounting, err := fdchan.New(os.NewFile(5, "accounting"), egressmsg.MaxRecord)
	if err != nil {
		return err
	}
	defer func() { _ = accounting.Close() }()
	if err := accounting.Send(hostversion.Record(nt.Own), nil); err != nil {
		return err
	}
	events, err := fdchan.New(os.NewFile(6, "events"), eventchan.MaxRecord)
	if err != nil {
		return err
	}
	var gen uint64
	ctl, err := hostlink.NewControl(hostlink.ControlConfig{
		Conn: control, Own: nt.Own, Log: log,
		Handoff: handoff.New(handoff.Config{Own: nt.Own, Log: log}), Policy: &policies{control: control, log: log, gen: &gen},
		Period: periods{},
	})
	if err != nil {
		return err
	}
	kept, err := ctl.Start()
	if err != nil {
		return err
	}
	gen = kept.Generation
	vm := eventchan.VM{Slot: eventchan.SlotOf(kept.VM), Generation: kept.Generation}
	sender, err := eventchan.New(eventchan.Config{Conn: events, Logger: log, Own: &vm})
	if err != nil {
		return err
	}
	served := make(chan error, 1)
	go func() { served <- ctl.Serve(context.Background()) }()
	sender.CountRun(vm, network, "drop", "frame-ethertype")
	sent := 0
	for sender.Admit(vm, network) == "" {
		sender.Emit(vm, event())
		sent++
	}
	log.Info("flood-netd blocked", "records", sent, "queued", sender.Queued())
	err = <-served
	log.Info("flood-netd stopping", "reason", err.Error(), "mode", mode)
	if mode == "ignore-stop" {
		ignoreStop(log, sender, vm, sent)
	}
	for mode == "close-control" {
		time.Sleep(time.Hour)
	}
	sender.EndVM(vm)
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	return sender.Close(ctx)
}

// sendAccountingAway sends a copy of its end of the accounting channel,
// descriptor 5, as SCM_RIGHTS over the packet transport, descriptor 4,
// whose other end the test holds and doesn't read. The copy in flight
// keeps the channel connected after flood-netd exits (#968).
func sendAccountingAway(log *slog.Logger) error {
	if err := syscall.Sendmsg(4, []byte{0}, syscall.UnixRights(5), nil, 0); err != nil {
		return err
	}
	log.Info("flood-netd sent its accounting end away")
	return nil
}

// ignoreStop keeps the sender's queue full until the process is killed,
// so every write the receiver lets through is taken at once. sent is
// the records queued so far. It logs once the records written reach
// pastAllowance, so a test kills it only then. It also logs the counts
// once a second, so a log that ends early shows whether flood-netd
// still ran and whether its writes went through (#874).
func ignoreStop(log *slog.Logger, sender *eventchan.Sender, vm eventchan.VM, sent int) {
	logged := false
	progress := time.NewTicker(time.Second)
	defer progress.Stop()
	for {
		queued := sender.Queued()
		written := sent - queued
		if !logged && written >= pastAllowance {
			log.Info("flood-netd wrote past the allowance", "written", written)
			logged = true
		}
		select {
		case <-progress.C:
			log.Info("flood-netd still sending", "written", written, "queued", queued)
		default:
		}
		if queued < eventchan.DefaultQueueCap {
			sender.Emit(vm, event())
			sent++
			continue
		}
		time.Sleep(time.Millisecond)
	}
}
