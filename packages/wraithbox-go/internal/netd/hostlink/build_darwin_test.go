package hostlink_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/hostlink"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
)

// fakeBuild is a BuildConnector whose tries take their results from
// results: an error fails the try, nil sends a stream socket. A try
// with no result waits for its ctx. Each try, once counted, sends on
// started, so a test can wait for a try that runs in its own goroutine.
// The send doesn't block: a signal past started's buffer is dropped.
type fakeBuild struct {
	results chan error
	started chan struct{}
	tries   atomic.Int32
}

func newFakeBuild() *fakeBuild {
	return &fakeBuild{results: make(chan error, 8), started: make(chan struct{}, 8)}
}

func (f *fakeBuild) ConnectBuild(ctx context.Context, send func(theirs *os.File) error) error {
	f.tries.Add(1)
	select {
	case f.started <- struct{}{}:
	default:
	}
	select {
	case err := <-f.results:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		return ctx.Err()
	}
	ours, theirs, err := fdchan.StreamPair()
	if err != nil {
		return err
	}
	defer func() { _ = ours.Close(); _ = theirs.Close() }()
	return send(theirs)
}

// buildCfg is the ControlConfig of the build tests: a short retry wait
// and try timeout, and a deadline far beyond the tests' waits.
func buildCfg(b hostlink.BuildConnector) hostlink.ControlConfig {
	return hostlink.ControlConfig{
		Build: b, BuildRetryWait: 10 * time.Millisecond, BuildTryTimeout: 50 * time.Millisecond,
		BuildConnectDeadline: time.Minute,
	}
}

// newControlWith returns a control of cfg, whose Conn, Own, Log and
// Events it sets.
func newControlWith(t *testing.T, cfg hostlink.ControlConfig) *control {
	t.Helper()
	hostd, ours, raw := rawPair(t)
	ev := &nt.Events{}
	cfg.Conn, cfg.Own, cfg.Log, cfg.Events = ours, nt.Own, slog.New(slog.DiscardHandler), ev
	c, err := hostlink.NewControl(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &control{c: c, hostd: nt.NewPeer(t, hostd), raw: raw, ev: ev}
}

// startWith runs Start on c with the start message m, and returns what
// it kept, or its error.
func (c *control) startWith(t *testing.T, m *egressv1.HostdToNetd) (hostlink.Kept, error) {
	t.Helper()
	type result struct {
		k   hostlink.Kept
		err error
	}
	done := make(chan result, 1)
	go func() {
		k, err := c.c.Start()
		done <- result{k, err}
	}()
	c.hostd.Hello()
	withPayload(t, c.hostd, m, &egressv1.NetdStartPayload{})
	r := <-done
	return r.k, r.err
}

// buildStarted returns a Control in build mode, serving, with b as its
// connector.
func buildStarted(t *testing.T, cfg hostlink.ControlConfig) (*control, chan error) {
	t.Helper()
	c := newControlWith(t, cfg)
	k, err := c.startWith(t, buildStart())
	if err != nil {
		t.Fatal(err)
	}
	if !k.Build || k.VM != egressmsg.BuildVM {
		t.Fatalf("kept %+v, want build mode", k)
	}
	return c, c.serve(t)
}

// answer reads wb-netd's next message on the control channel.
func (c *control) answer(t *testing.T) (*egressv1.NetdToHostd, *fdchan.Message) {
	t.Helper()
	m := c.hostd.Next(5 * time.Second)
	msg, ref := egressmsg.DecodeNetdToHostd(m.Record, m.File != nil)
	if ref != nil {
		t.Fatal(ref)
	}
	return msg, m
}

// wantFailed reads a BuildConnectFailed with rule.
func (c *control) wantFailed(t *testing.T, rule string) {
	t.Helper()
	msg, m := c.answer(t)
	_ = m.Close()
	if f := msg.GetBuildConnectFailed(); f == nil || f.GetRule() != rule {
		t.Fatalf("sent %v, want BuildConnectFailed %s", msg, rule)
	}
}

// TestBuildConnect checks the build connection (S07-18-build-network,
// "The connection"): wb-netd tries again after each failed try, and once
// one succeeds, sends wb-hostd one stream socket for its VM and
// generation, logged with build-connect. A second BuildConnect is
// refused with the check handed, and makes no try.
func TestBuildConnect(t *testing.T) {
	b := newFakeBuild()
	c, done := buildStarted(t, buildCfg(b))
	b.results <- errors.New("connection refused")
	b.results <- errors.New("connection refused")
	b.results <- nil
	c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
	msg, m := c.answer(t)
	defer func() { _ = m.Close() }()
	s := msg.GetBuildSocket()
	if s == nil || s.GetVm() != egressmsg.BuildVM || s.GetGeneration() != gen || m.File == nil {
		t.Fatalf("sent %v, want a BuildSocket with a descriptor", msg)
	}
	if family, sockType, err := fdchan.SocketType(m.File); err != nil || family != 1 || sockType != 1 {
		t.Fatalf("the socket is family %d type %d (%v), want AF_UNIX SOCK_STREAM", family, sockType, err)
	}
	if n := b.tries.Load(); n != 3 {
		t.Errorf("%d tries, want 3", n)
	}
	waitCount(t, c.c.Recorder(), netd.RuleBuildConnect, 1)
	c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
	c.wantFailed(t, egressmsg.RuleBuildConnectRefused)
	if n := b.tries.Load(); n != 3 {
		t.Errorf("%d tries after the refused connect, want 3", n)
	}
	select {
	case err := <-done:
		t.Fatalf("the channel ended: %v", err)
	default:
	}
}

// hookBuild is a BuildConnector whose one try runs the function it
// reads from before, then sends a stream socket.
type hookBuild struct{ before chan func() }

func (h *hookBuild) ConnectBuild(_ context.Context, send func(theirs *os.File) error) error {
	(<-h.before)()
	ours, theirs, err := fdchan.StreamPair()
	if err != nil {
		return err
	}
	defer func() { _ = ours.Close(); _ = theirs.Close() }()
	return send(theirs)
}

// TestBuildConnectRecordedBeforeSend: build-connect is recorded once
// the connection is established, before the socket goes to wb-hostd
// (S07-18-build-network, "The connection", step 3). When wb-hostd's end
// is gone and the send fails, the record is there, and the channel ends.
func TestBuildConnectRecordedBeforeSend(t *testing.T) {
	h := &hookBuild{before: make(chan func(), 1)}
	c, done := buildStarted(t, buildCfg(h))
	h.before <- func() {
		_ = c.hostd.Ch.Close()
		c.raw.Close()
	}
	c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the channel didn't end after the failed send")
	}
	if n := c.c.Recorder().Count(netd.RuleBuildConnect); n != 1 {
		t.Fatalf("build-connect counted %d, want 1 before the failed send", n)
	}
}

// TestBuildConnectTimeout: when the deadline passes before a try
// succeeds, wb-netd logs build-connect-timeout, sends a
// BuildConnectFailed with that rule, and no socket.
func TestBuildConnectTimeout(t *testing.T) {
	b := newFakeBuild()
	cfg := buildCfg(b)
	cfg.BuildConnectDeadline = 300 * time.Millisecond
	c, _ := buildStarted(t, cfg)
	start := time.Now()
	c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
	c.wantFailed(t, egressmsg.RuleBuildConnectTimeout)
	if elapsed := time.Since(start); elapsed < cfg.BuildConnectDeadline {
		t.Errorf("the timeout came after %v, before the deadline", elapsed)
	}
	if n := b.tries.Load(); n < 2 {
		t.Errorf("%d tries, want one per try timeout", n)
	}
	if n := c.c.Recorder().Count(netd.RuleBuildConnectTimeout); n != 1 {
		t.Errorf("build-connect-timeout counted %d, want 1", n)
	}
	if n := c.c.Recorder().Count(netd.RuleBuildConnect); n != 0 {
		t.Errorf("build-connect counted %d, want 0", n)
	}
}

// TestBuildConnectRefused checks each refused BuildConnect
// (S07-18-build-network, "The connection"): to a session VM's wb-netd,
// for another VM or generation, and while a connect runs. Each is
// recorded with build-connect-refused and its check, answered with a
// BuildConnectFailed, and makes no try (SEC08-proj-isolation).
func TestBuildConnectRefused(t *testing.T) {
	t.Run("session VM", func(t *testing.T) {
		b := newFakeBuild()
		b.results <- nil
		tg := &targets{replaced: make(chan socketID, 1), policies: make(chan *policy.Policy, 1), periods: make(chan struct{}, 1)}
		cfg := buildCfg(b)
		cfg.Handoff, cfg.Policy, cfg.Period = tg, tg, tg
		c := newControlWith(t, cfg)
		if _, err := c.startWith(t, netdStart()); err != nil {
			t.Fatal(err)
		}
		c.serve(t)
		c.hostd.Send(buildConnect(vm, gen), nil)
		c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
		c.wantFailed(t, egressmsg.RuleBuildConnectRefused)
		c.wantFailed(t, egressmsg.RuleBuildConnectRefused)
		wantRefused(t, c, b, 2)
	})
	for name, m := range map[string]*egressv1.HostdToNetd{
		"another VM":          buildConnect(vm, gen),
		"an older generation": buildConnect(egressmsg.BuildVM, gen-1),
		"a newer generation":  buildConnect(egressmsg.BuildVM, gen+1),
	} {
		t.Run(name, func(t *testing.T) {
			b := newFakeBuild()
			b.results <- nil
			c, _ := buildStarted(t, buildCfg(b))
			c.hostd.Send(m, nil)
			c.wantFailed(t, egressmsg.RuleBuildConnectRefused)
			wantRefused(t, c, b, 1)
		})
	}
	t.Run("a connect runs", func(t *testing.T) {
		b := newFakeBuild()
		cfg := buildCfg(b)
		cfg.BuildTryTimeout = time.Minute
		c, done := buildStarted(t, cfg)
		c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
		c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
		c.wantFailed(t, egressmsg.RuleBuildConnectRefused)
		// The first connect's try runs in its own goroutine, and the
		// refusal can come before it starts (#870). Wait for it, then
		// count: the refused connect makes no try of its own, and the
		// first try waits a minute for a result, so the count stays.
		select {
		case <-b.started:
		case <-time.After(5 * time.Second):
			t.Fatal("the first connect's try didn't start")
		}
		if n := b.tries.Load(); n != 1 {
			t.Errorf("%d tries, want 1", n)
		}
		// Closing the channel stops the running try, and Serve waits for
		// it.
		_ = c.hostd.Ch.Close()
		c.raw.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Serve didn't return")
		}
		// Serve has waited for every try, so a try the refused connect
		// started late is counted by now.
		if n := b.tries.Load(); n != 1 {
			t.Errorf("%d tries after Serve returned, want 1", n)
		}
	})
}

// wantRefused checks n refused connects that made no try.
func wantRefused(t *testing.T, c *control, b *fakeBuild, n uint64) {
	t.Helper()
	if got := c.c.Recorder().Count(netd.RuleBuildConnectRefused); got != n {
		t.Errorf("build-connect-refused counted %d, want %d", got, n)
	}
	if got := b.tries.Load(); got != 0 {
		t.Errorf("%d tries, want none", got)
	}
	for _, e := range c.ev.List() {
		if e.Rule != netd.RuleBuildConnectRefused || e.Decision != netd.Refuse {
			t.Errorf("event %+v", e)
		}
	}
}

// TestBuildModeRefuses: in build mode a hand-off socket, a policy
// change and an active period start are refused with build-mode-refused,
// and the channel goes on to take a BuildConnect (S07-18-build-network,
// "Build mode").
func TestBuildModeRefuses(t *testing.T) {
	b := newFakeBuild()
	c, _ := buildStarted(t, buildCfg(b))
	c.hostd.Send(handoffSocket(vm, gen, 1), datagramEnd(t))
	withPayload(t, c.hostd, policyChange(1), validPolicy())
	c.hostd.Send(activePeriodStart(vm), nil)
	b.results <- nil
	c.hostd.Send(buildConnect(egressmsg.BuildVM, gen), nil)
	msg, m := c.answer(t)
	_ = m.Close()
	if msg.GetBuildSocket() == nil {
		t.Fatalf("sent %v, want a BuildSocket", msg)
	}
	if n := c.c.Recorder().Count(netd.RuleBuildModeRefused); n != 3 {
		t.Errorf("build-mode-refused counted %d, want 3", n)
	}
}

// TestSecondStartMode: a second start that names a mode is recorded
// with build-mode-refused, and ends the channel as a second start does.
func TestSecondStartMode(t *testing.T) {
	c, _ := started(t, nil)
	done := c.serve(t)
	withPayload(t, c.hostd, buildStart(), &egressv1.NetdStartPayload{})
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Serve returned nil")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the channel goes on")
	}
	if n := c.c.Recorder().Count(netd.RuleBuildModeRefused); n != 1 {
		t.Errorf("build-mode-refused counted %d, want 1", n)
	}
	if n := c.c.Recorder().Count(netd.RuleControlMessageRefused); n != 1 {
		t.Errorf("control-message-refused counted %d, want 1", n)
	}
}

// TestStartModeTargets: a start whose mode has no targets ends the
// channel. Build mode needs the connector, and a session VM's start its
// hand-off, policy and period targets, so a wb-netd made for one mode
// never serves the other.
func TestStartModeTargets(t *testing.T) {
	t.Run("build mode without a connector", func(t *testing.T) {
		tg := &targets{}
		c := newControlWith(t, hostlink.ControlConfig{Handoff: tg, Policy: tg, Period: tg})
		if _, err := c.startWith(t, buildStart()); err == nil {
			t.Fatal("the build start was taken")
		}
	})
	t.Run("a session start with only a connector", func(t *testing.T) {
		c := newControlWith(t, buildCfg(newFakeBuild()))
		if _, err := c.startWith(t, netdStart()); err == nil {
			t.Fatal("the session start was taken")
		}
	})
	t.Run("no targets at all", func(t *testing.T) {
		_, ours, _ := rawPair(t)
		if _, err := hostlink.NewControl(hostlink.ControlConfig{Conn: ours}); err == nil {
			t.Fatal("NewControl took no targets")
		}
	})
}

// waitCount waits for rule's count to reach n.
func waitCount(t *testing.T, rec *netd.Recorder, rule netd.Rule, n uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for rec.Count(rule) != n {
		if time.Now().After(deadline) {
			t.Fatalf("%s counted %d, want %d", rule, rec.Count(rule), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
