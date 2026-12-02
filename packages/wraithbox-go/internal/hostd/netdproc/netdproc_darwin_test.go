package netdproc_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/egress"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/events"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/netdproc"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy/match"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// syncBuffer is a log written by several goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// transport is a packet transport that hands its descriptor to a
// child, as *vmhandoff.Transport does.
type transport struct{ f *os.File }

func (t transport) StartWith(cmd *exec.Cmd, index int) error {
	cmd.ExtraFiles[index] = t.f
	defer func() { cmd.ExtraFiles[index] = nil }()
	return cmd.Start()
}

func (t transport) Close() error { return t.f.Close() }

// closeOnly is a packet transport that can't hand its descriptor on.
type closeOnly struct{}

func (closeOnly) Close() error { return nil }

var guestMAC = []byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}

// buildDir holds the wb-netd buildNetd builds. TestMain removes it.
var buildDir string

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		_ = os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

// makeBuildDir makes buildDir, once per test binary.
var makeBuildDir = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "netdproc")
	buildDir = dir
	return dir, err
})

// build builds the command in pkg as name, stamped with nt.Own, and with
// each of set as a -X flag of the linker.
func build(pkg, name string, set ...string) (string, error) {
	dir, err := makeBuildDir()
	if err != nil {
		return "", err
	}
	out := filepath.Join(dir, name)
	ldflags := "-X " + version.StampVar + "=" + nt.Own
	for _, v := range set {
		ldflags += " -X " + v
	}
	cmd := exec.CommandContext(context.Background(), "go", "build", "-ldflags="+ldflags, "-o", out, pkg)
	if b, err := cmd.CombinedOutput(); err != nil {
		return "", errors.New(string(b))
	}
	return out, nil
}

// buildNetd builds wb-netd, buildFlood testdata/flood-netd,
// buildIgnoreStop flood-netd in the mode that ignores the stop,
// buildStrayHeld flood-netd in the mode that sends a stray
// HandoffSocketHeld, buildStrayBuild in the mode that sends a stray
// BuildConnectFailed, buildCloseControl flood-netd in the mode that
// closes its control channel, and buildInFlight in the mode that sends
// its accounting end away, once per test binary.
var (
	buildNetd       = sync.OnceValues(func() (string, error) { return build("../../../cmd/wb-netd", "wb-netd") })
	buildFlood      = sync.OnceValues(func() (string, error) { return build("./testdata/flood-netd", "flood-netd") })
	buildIgnoreStop = sync.OnceValues(func() (string, error) {
		return build("./testdata/flood-netd", "flood-netd-ignore-stop", "main.mode=ignore-stop")
	})
	buildStrayHeld = sync.OnceValues(func() (string, error) {
		return build("./testdata/flood-netd", "flood-netd-stray-held", "main.mode=stray-held")
	})
	buildStrayBuild = sync.OnceValues(func() (string, error) {
		return build("./testdata/flood-netd", "flood-netd-stray-build", "main.mode=stray-build")
	})
	buildCloseControl = sync.OnceValues(func() (string, error) {
		return build("./testdata/flood-netd", "flood-netd-close-control", "main.mode=close-control")
	})
	buildInFlight = sync.OnceValues(func() (string, error) {
		return build("./testdata/flood-netd", "flood-netd-accounting-in-flight", "main.mode=accounting-in-flight")
	})
)

type setup struct {
	starter *netdproc.Starter
	state   *egress.State
	log     *syncBuffer
	netdLog *syncBuffer
	guest   *os.File
	t       transport
}

// newSetup starts a Starter of program. Each edit changes its Config.
func newSetup(t *testing.T, program string, edits ...func(*netdproc.Config)) *setup {
	t.Helper()
	s := &setup{log: &syncBuffer{}, netdLog: &syncBuffer{}}
	logger := slog.New(slog.NewJSONHandler(s.log, nil))
	s.state = egress.NewState(egress.StateConfig{Log: logger})
	pol := &policy.Policy{Generation: 1, WildcardBudget: 10, Endpoints: []policy.Endpoint{{
		Source: policy.Source{Kind: policy.SourceGlobal}, RuleName: "api", Protocol: policy.ProtocolL4,
		Host: match.ExactHost(nt.Name("api.example.com")), Ports: []uint16{443},
	}}}
	cfg := netdproc.Config{
		Program: program, Own: nt.Own, Log: logger,
		Logs:       func(string) io.Writer { return s.netdLog },
		Accounting: s.state,
		Events:     events.NewHub(&audittest.Recorder{}, logger),
		Policy:     func(context.Context) (*policy.Policy, error) { return pol, nil },
		AckTimeout: 10 * time.Second,
	}
	for _, edit := range edits {
		edit(&cfg)
	}
	var err error
	s.starter, err = netdproc.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Closed on exec, as the hand-off receiver's transport is: wb-netd
	// refuses a descriptor beyond its start interface.
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	s.t = transport{os.NewFile(uintptr(fds[0]), "host")}
	s.guest = os.NewFile(uintptr(fds[1]), "guest")
	t.Cleanup(func() {
		_ = s.t.Close()
		_ = s.guest.Close()
	})
	return s
}

func netd(t *testing.T) string {
	t.Helper()
	p, err := buildNetd()
	if err != nil {
		t.Fatalf("build wb-netd: %v", err)
	}
	return p
}

// TestC11NetdStartAndStop is C11-host-daemons, "`wb-netd`": wb-hostd
// starts a confined wb-netd with the start interface, which takes the
// start message and acknowledges the policy, and at the stop closes its
// control channel, after which it exits 0 with netd-stopped.
func TestC11NetdStartAndStop(t *testing.T) {
	s := newSetup(t, netd(t))
	run, err := s.start(t.Context(), vm.SlotWork, 3, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	select {
	case <-run.Exited():
		t.Fatalf("wb-netd exited\n%s", s.netdLog)
	default:
	}
	_ = run.Stop()
	<-run.Exited()
	if !strings.Contains(s.log.String(), `"state":"exit status 0"`) {
		t.Errorf("wb-netd didn't exit 0\n%s", s.log)
	}
	waitFor(t, s.netdLog, `netd-stopped`)
}

// A descriptor wb-hostd inherited without close-on-exec doesn't reach
// wb-netd, which would refuse it: the spawn marks it, with
// inherited-descriptor, and wb-netd starts.
func TestInheritedDescriptorNotPassed(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, w.Fd(), syscall.F_SETFD, 0); errno != 0 {
		t.Fatal(errno)
	}
	s := newSetup(t, netd(t))
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	_ = run.Stop()
	if !strings.Contains(s.log.String(), `"rule":"inherited-descriptor","decision":"close-on-exec"`) {
		t.Errorf("the mark isn't logged\n%s", s.log)
	}
}

// A wb-netd that a reader ends exits, and Exited says so: the VM
// manager then stops the VM (vm.RuleNetdExited).
func TestNetdEndedExits(t *testing.T) {
	s := newSetup(t, netd(t))
	run, err := s.start(t.Context(), vm.SlotIsolated, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, s.netdLog)
	}
	ender, ok := run.(interface{ End(rule string) })
	if !ok {
		t.Fatalf("%T has no End", run)
	}
	ender.End(netdproc.RuleEnded)
	select {
	case <-run.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("wb-netd didn't exit")
	}
	_ = run.Stop()
	if !strings.Contains(s.log.String(), `"rule":"netd-ended","decision":"end-netd"`) {
		t.Errorf("the end isn't logged\n%s", s.log)
	}
}

// TestStrayHeldEndsNetd: a HandoffSocketHeld for a socket wb-hostd
// never gave the wb-netd is refused, logged with its rule, decision and
// check, and ends that wb-netd (S07-20-handoff-sockets, "Notices for
// another socket").
func TestStrayHeldEndsNetd(t *testing.T) {
	program, err := buildStrayHeld()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	s := newSetup(t, program)
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	select {
	case <-run.Exited():
	case <-time.After(10 * time.Second):
		t.Fatalf("wb-netd didn't exit\n%s", s.log)
	}
	_ = run.Stop()
	for _, want := range []string{
		`"msg":"wb-netd HandoffSocketHeld refused","rule":"control-message-refused","decision":"end-sender","check":"socket-not-offered"`,
		`"rule":"netd-ended","decision":"end-netd"`,
	} {
		if !strings.Contains(s.log.String(), want) {
			t.Errorf("no log line with %s\n%s", want, s.log)
		}
	}
}

// TestStrayBuildAnswerEndsNetd: a BuildConnectFailed from a session
// VM's wb-netd, which wb-hostd sent no BuildConnect, is refused, logged
// with its rule, decision and check, and ends that wb-netd
// (S07-18-build-network).
func TestStrayBuildAnswerEndsNetd(t *testing.T) {
	program, err := buildStrayBuild()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	s := newSetup(t, program)
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	select {
	case <-run.Exited():
	case <-time.After(10 * time.Second):
		t.Fatalf("wb-netd didn't exit\n%s", s.log)
	}
	_ = run.Stop()
	for _, want := range []string{
		`"msg":"wb-netd build answer refused","rule":"control-message-refused","decision":"end-sender","check":"build-not-asked"`,
		`"rule":"netd-ended","decision":"end-netd"`,
	} {
		if !strings.Contains(s.log.String(), want) {
			t.Errorf("no log line with %s\n%s", want, s.log)
		}
	}
}

// Each start refused before or after the spawn fails closed with
// netd-start-failed: no NetworkRun is returned.
func TestStartRefused(t *testing.T) {
	cases := []struct {
		name    string
		program func(t *testing.T) string
		mac     []byte
		noFile  bool
	}{
		{"no descriptor", netd, guestMAC, true},
		{"multicast MAC", netd, []byte{1, 2, 3, 4, 5, 6}, false},
		{"short MAC", netd, []byte{2, 2, 3}, false},
		// A program that exits at once sends no version record.
		{"not wb-netd", func(*testing.T) string { return "/usr/bin/true" }, guestMAC, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSetup(t, c.program(t))
			var tr vm.PacketTransport = s.t
			if c.noFile {
				tr = closeOnly{}
			}
			run, err := s.start(t.Context(), vm.SlotWork, 1, c.mac, tr)
			if err == nil || run != nil {
				t.Fatalf("start = %v, %v; want a refusal", run, err)
			}
			if !strings.Contains(s.log.String(), `"rule":"netd-start-failed","decision":"refuse"`) {
				t.Errorf("the refusal isn't logged\n%s", s.log)
			}
		})
	}
}

func TestLink(t *testing.T) {
	l, err := netdproc.Link(guestMAC)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(l.GuestMAC, l.GatewayMAC) || l.GatewayMAC[0]&1 != 0 || !l.Subnet.Contains(l.Leased) {
		t.Fatalf("link %+v", l)
	}
}

func waitFor(t *testing.T, b *syncBuffer, s string) {
	t.Helper()
	waitWithin(t, b, s, 5*time.Second)
}

// waitWithin waits until b holds s, and fails the test after d.
func waitWithin(t *testing.T, b *syncBuffer, s string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !strings.Contains(b.String(), s) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in\n%s", s, b)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// start prepares and starts a wb-netd, as the VM manager does.
func (s *setup) start(ctx context.Context, slot vm.Slot, generation uint64, mac []byte, t vm.PacketTransport) (vm.NetworkRun, error) {
	prep, err := s.starter.Prepare(ctx, slot, generation, mac)
	if err != nil {
		return nil, err
	}
	return prep.Start(ctx, t)
}

// pid is the process ID of the wb-netd that started, from the log.
func (s *setup) pid(t *testing.T) int {
	t.Helper()
	m := regexp.MustCompile(`"msg":"wb-netd started".*"pid":(\d+)`).FindStringSubmatch(s.log.String())
	if m == nil {
		t.Fatalf("no pid logged\n%s", s.log)
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// A wb-netd that doesn't exit once its control channel closed, here a
// stopped one, is killed after StopTimeout with netd-stop-timeout.
func TestNetdStopTimeoutKills(t *testing.T) {
	s := newSetup(t, netd(t), func(c *netdproc.Config) { c.StopTimeout = 100 * time.Millisecond })
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, s.netdLog)
	}
	if err := syscall.Kill(s.pid(t), syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	_ = run.Stop()
	<-run.Exited()
	if !strings.Contains(s.log.String(), `"rule":"netd-stop-timeout","decision":"kill"`) {
		t.Errorf("the kill isn't logged\n%s", s.log)
	}
}

// fullLog is an audit writer that holds its cap of records for good, as
// one whose disk is slow or whose writes fail.
type fullLog struct{ *audittest.Recorder }

func (fullLog) Room() <-chan struct{} { return make(chan struct{}) }

// TestStopReadsPastAFullQueue is S04-08-records-and-bounds, "Host work
// the guest can cause": a wb-netd whose event channel is full while the
// audit writer holds its cap still hands its open runs to the stop. The
// stop lets the receiver read past its hold, so wb-netd's close drops no
// record, and wb-netd exits on its own, with status 0, before the stop
// would kill it at StopTimeout.
//
// The test checks what the stop leaves, not how long it takes. Without
// the read past the hold, flood-netd's close waits out its own
// closeTimeout, drops what it queued with the open run among it, logs
// the drop, and exits with status 1, so the checks below fail. The
// stop's wall-clock time is left unchecked (#853): on darwin each end
// of a channel sees the other's close only at fdchan's next peer check,
// up to 500 ms later, and a stop waits for two of them in a row,
// flood-netd's read of the control channel and wb-hostd's of the
// accounting channel. With the race detector on a loaded machine, that
// took a stop past the 2 s StopTimeout this test once set, and the kill
// lost the open run. The test now runs with DefaultStopTimeout, which
// outlasts flood-netd's closeTimeout as it does wb-netd's.
func TestStopReadsPastAFullQueue(t *testing.T) {
	flood, err := buildFlood()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	s := newSetup(t, flood, func(c *netdproc.Config) {
		c.Events = events.NewHub(fullLog{&audittest.Recorder{}}, c.Log)
	})
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	waitFor(t, s.netdLog, "flood-netd blocked")
	runs := run.Stop()
	if log := s.log.String(); strings.Contains(log, "netd-stop-timeout") || !strings.Contains(log, `"state":"exit status 0"`) {
		t.Errorf("flood-netd didn't exit on its own with status 0\n%s", log)
	}
	if !slices.ContainsFunc(runs, func(r audit.OpenRun) bool { return r.Rule == "frame-ethertype" }) {
		t.Errorf("open runs %+v, want frame-ethertype", runs)
	}
	if strings.Contains(s.netdLog.String(), "event records not written at close") {
		t.Errorf("flood-netd dropped records\n%s", s.netdLog)
	}
}

// TestStopBoundsASenderThatIgnoresIt is S09-13-event-senders, "At a
// VM's stop": a wb-netd that keeps sending after its control channel
// closed gets no more than the stop allowance read past the hold. Once
// it has written past the allowance it is killed, the receiver logs the
// records past the allowance with event-stop-allowance, and the stop
// returns. The test kills it, not the stop at StopTimeout, so the
// outcome doesn't depend on how fast it writes: TestNetdStopTimeoutKills
// covers the stop's kill.
func TestStopBoundsASenderThatIgnoresIt(t *testing.T) {
	// No kill but the test's may come first. The wait for the sender
	// fails the test before the stop's own kill at StopTimeout, and
	// flood-netd sends its version record on the accounting channel, so
	// the accounting reader doesn't end it with peer-version-timeout
	// (#874).
	const stopTimeout, waitSender = 2 * time.Minute, time.Minute
	// The allowance is events.stopAllowance. The slack is the records
	// read before the hold began, as flood-netd's pastAllowance counts.
	const allowance, slack = 2 * eventchan.DefaultQueueCap, 2
	program, err := buildIgnoreStop()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	rec := &audittest.Recorder{}
	s := newSetup(t, program, func(c *netdproc.Config) {
		c.Events = events.NewHub(fullLog{rec}, c.Log)
		c.StopTimeout = stopTimeout
	})
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	waitFor(t, s.netdLog, "flood-netd blocked")
	pid := s.pid(t)
	// A failed wait leaves the stand-in running until the backstop, so
	// the cleanup kills it. Once it has exited it is reaped and its pid
	// may belong to another process, so the cleanup leaves it alone, and
	// a kill that finds it dead is ignored.
	t.Cleanup(func() {
		select {
		case <-run.Exited():
		default:
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	if n := len(rec.Records()); n > slack {
		t.Fatalf("%d records read before the stop, more than the slack of %d", n, slack)
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		run.Stop()
	}()
	// What it wrote and the receiver didn't read stays in the socket
	// after the kill, so the drain finds a record past the allowance.
	s.waitPastAllowance(t, run, pid, waitSender)
	// Once it has exited it is reaped, and its pid may belong to another
	// process, so only a running one is killed.
	select {
	case <-run.Exited():
		s.dumpAndFail(t, pid, run, "flood-netd exited before the test killed it")
	default:
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatalf("the stop didn't return\n%s", s.log)
	}
	if logged, want := s.log.String(), `"rule":"event-stop-allowance","decision":"drop"`; !strings.Contains(logged, want) {
		t.Errorf("no %s in the log\n%s", want, logged)
	}
	if n := len(rec.Records()); n > allowance+slack {
		t.Errorf("%d records read, more than the allowance of %d", n, allowance)
	}
}

// waitPastAllowance waits until flood-netd logs that it wrote past the
// stop allowance. It fails the test with both sides' state when
// flood-netd exits first, as it does when wb-hostd ends it, or when d
// passes first (#874). Nothing but the test may end flood-netd, so an
// exit fails the test even after the line.
func (s *setup) waitPastAllowance(t *testing.T, run vm.NetworkRun, pid int, d time.Duration) {
	t.Helper()
	const want = "flood-netd wrote past the allowance"
	deadline := time.After(d)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for !strings.Contains(s.netdLog.String(), want) {
		select {
		case <-run.Exited():
			s.dumpAndFail(t, pid, run, "flood-netd exited before the test killed it")
		case <-deadline:
			s.dumpAndFail(t, pid, run, fmt.Sprintf("no %q within %s", want, d))
		case <-tick.C:
		}
	}
}

// dumpAndFail fails the test with why and what each side was doing:
// wb-hostd's goroutines, which run in this test binary, flood-netd's,
// which SIGQUIT writes to its log as it exits, and both logs. A
// flood-netd that has exited gets no signal: it is reaped, and its pid
// may belong to another process. Its exit doesn't wait for the copy of
// its log, so the log is printed once it has settled.
func (s *setup) dumpAndFail(t *testing.T, pid int, run vm.NetworkRun, why string) {
	t.Helper()
	var hostd bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&hostd, 2)
	select {
	case <-run.Exited():
	default:
		if err := syscall.Kill(pid, syscall.SIGQUIT); err == nil {
			select {
			case <-run.Exited():
			case <-time.After(10 * time.Second):
			}
		}
	}
	settle(s.netdLog)
	t.Fatalf("%s\n--- wb-hostd log\n%s\n--- wb-hostd goroutines\n%s\n--- flood-netd log\n%s", why, s.log, hostd.String(), s.netdLog)
}

// settle waits until b has not grown for 200 ms, or for 2 s at most.
func settle(b *syncBuffer) {
	const quiet, most = 200 * time.Millisecond, 2 * time.Second
	n, since := len(b.String()), time.Now()
	for deadline := time.Now().Add(most); time.Now().Before(deadline) && time.Since(since) < quiet; {
		time.Sleep(10 * time.Millisecond)
		if m := len(b.String()); m != n {
			n, since = m, time.Now()
		}
	}
}

// TestStopWithAccountingEndInFlight: a wb-netd that sent a copy of its
// end of the accounting channel over a socket whose other end stays
// open and unread, here its packet transport, and then exited, doesn't
// hold the stop: Stop returns within its bound while the copy is still
// in flight, and the reader logs its stop with accounting-sender-gone
// (#968; S04-08-records-and-bounds, "Accounting records";
// SEC13-bounded-resources).
func TestStopWithAccountingEndInFlight(t *testing.T) {
	program, err := buildInFlight()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	s := newSetup(t, program)
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	pid := s.pid(t)
	waitFor(t, s.netdLog, "flood-netd sent its accounting end away")
	stopped := make(chan struct{})
	go func() {
		_ = run.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(netdproc.DefaultStopTimeout + 5*time.Second):
		s.dumpAndFail(t, pid, run, "Stop didn't return with the accounting end in flight")
	}
	if !strings.Contains(s.log.String(), `"rule":"accounting-sender-gone","decision":"stop"`) {
		t.Errorf("the reader's stop isn't logged\n%s", s.log)
	}
	// The copy was still in flight: it is queued at the end the test
	// holds.
	oob := make([]byte, syscall.CmsgSpace(4))
	_, oobn, _, _, err := syscall.Recvmsg(int(s.guest.Fd()), make([]byte, 1), oob, syscall.MSG_DONTWAIT)
	if err != nil {
		t.Fatalf("read the end in flight: %v", err)
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil || len(msgs) != 1 {
		t.Fatalf("no descriptor in flight: %v", err)
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) != 1 {
		t.Fatalf("no descriptor in flight: %v", err)
	}
	// wb-hostd closed its end after the drain, so a record written on
	// the copy now is refused unread.
	err = syscall.Sendmsg(fds[0], []byte("a record"), nil, nil, 0)
	_ = syscall.Close(fds[0])
	if err == nil {
		t.Fatal("a write on wb-netd's accounting end went through after the stop")
	}
}

// TestNewActivePeriodReachesNetd: wb-hostd's new active period reaches
// the running wb-netd, which clears its wildcard debits and logs it with
// active-period-start (S07-03-dns, "Wildcard budget"), and goes on
// running. After the stop, the call fails, ends nothing, and leaves the
// debits wb-hostd keeps for the slot's next run as they are.
func TestNewActivePeriodReachesNetd(t *testing.T) {
	s := newSetup(t, netd(t))
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	if err := run.NewActivePeriod(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s.log, `"rule":"active-period-start","decision":"clear"`)
	waitFor(t, s.netdLog, `active-period-start`)
	select {
	case <-run.Exited():
		t.Fatalf("wb-netd exited\n%s", s.netdLog)
	default:
	}
	_ = run.Stop()
	// The slot's next run restores the kept state, and its wb-netd
	// debits a name.
	s.state.Start(string(vm.SlotWork), true)
	debit, err := egressmsg.Marshal(&egressv1.AccountingRecord{Kind: &egressv1.AccountingRecord_WildcardDebit{
		WildcardDebit: &egressv1.WildcardDebit{Name: "a.example.com"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ref := s.state.Record(egress.NetdSource(string(vm.SlotWork)), debit, false); ref != nil {
		t.Fatalf("debit refused: %+v", ref)
	}
	if err := run.NewActivePeriod(); err == nil {
		t.Fatal("a new active period after the stop was sent")
	}
	if strings.Contains(s.log.String(), `"rule":"netd-ended"`) {
		t.Errorf("a call after the stop ended wb-netd\n%s", s.log)
	}
	if _, debited, _ := s.state.Kept(string(vm.SlotWork)); len(debited) != 1 {
		t.Errorf("a call after the stop cleared the next run's debits: %d kept, want 1", len(debited))
	}
}

// TestNewActivePeriodSendFails: a new active period whose send fails
// while the VM runs fails closed. It ends wb-netd with netd-ended, and
// the VM manager sees wb-netd exit (S07-03-dns, "Wildcard budget").
func TestNewActivePeriodSendFails(t *testing.T) {
	program, err := buildCloseControl()
	if err != nil {
		t.Fatalf("build flood-netd: %v", err)
	}
	s := newSetup(t, program)
	run, err := s.start(t.Context(), vm.SlotWork, 1, guestMAC, s.t)
	if err != nil {
		t.Fatalf("start: %v\n%s\n%s", err, s.log, s.netdLog)
	}
	waitFor(t, s.netdLog, "flood-netd closed its control channel")
	if err := run.NewActivePeriod(); err == nil {
		t.Fatal("a new active period to a closed control channel was sent")
	}
	select {
	case <-run.Exited():
	case <-time.After(10 * time.Second):
		t.Fatalf("wb-netd didn't exit\n%s", s.log)
	}
	_ = run.Stop()
	want := `"rule":"netd-ended","decision":"end-netd","check":"send"`
	if !strings.Contains(s.log.String(), want) {
		t.Errorf("no log line with %s\n%s", want, s.log)
	}
}
