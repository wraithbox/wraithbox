package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	policyv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/policy/v1"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

const (
	testVM  = "work"
	testGen = 4
	// testAddr is the synthetic address the tests report a name for.
	testAddr = 198<<24 | 18<<16 | 1
)

// childWait bounds a wait for a record the child writes. Before its
// first record the child is exec'd, starts the Go runtime and confines
// itself, which took more than a second on a loaded CI runner (I953).
const childWait = 10 * time.Second

// lockedBuffer is the child's log, written by exec's copy and read by
// the test.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// bundledCopy returns the path of the copy of the test binary that
// TestMain made, or fails the test with the error TestMain got.
func bundledCopy(t *testing.T) string {
	t.Helper()
	if errBundle != nil {
		t.Fatal(errBundle)
	}
	return bundleExe
}

// child is a copy of the test binary running as wb-proxyd.
type child struct {
	t      *testing.T
	stderr *lockedBuffer
	done   chan error
}

// spawn starts exe as wb-proxyd with files as descriptors 3 on, stderr
// as its log and stdout as descriptor 1 when not nil, and env on top of
// the child markers. It closes files in the parent once the child holds
// them.
func spawn(t *testing.T, exe string, files []*os.File, stderr, stdout *os.File, env ...string) *child {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	// The start interface's environment is empty: only the markers.
	cmd.Env = append([]string{childEnv + "=1", childVersion + "=" + nt.Own}, env...)
	cmd.ExtraFiles = files
	c := &child{t: t, stderr: &lockedBuffer{}, done: make(chan error, 1)}
	cmd.Stderr = c.stderr
	if stderr != nil {
		cmd.Stderr = stderr
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	// The test process may have inherited a descriptor without
	// close-on-exec from its runner, and wb-proxyd refuses one above its
	// start interface. wb-hostd marks its own before each spawn, and the
	// harness does the same.
	if _, err := fdchan.CloseOnExecFrom(3); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f != nil {
			_ = f.Close()
		}
	}
	go func() { c.done <- cmd.Wait() }()
	return c
}

// wait returns the child's exit status and its log.
func (c *child) wait() (int, string) {
	c.t.Helper()
	select {
	case err := <-c.done:
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			return ee.ExitCode(), c.stderr.String()
		}
		if err != nil {
			c.t.Fatal(err)
		}
		return 0, c.stderr.String()
	case <-time.After(30 * time.Second):
		c.t.Fatalf("wb-proxyd didn't exit\n%s", c.stderr.String())
	}
	return 0, ""
}

// channelMaxRecord is the largest record of any of wb-proxyd's channels.
const channelMaxRecord = max(egressmsg.MaxRecord, eventchan.MaxRecord)

// channelEnds returns wb-hostd's end of a new channel whose records are
// at most channelMaxRecord bytes, as a peer and as a channel, and the
// child's end.
func channelEnds(t *testing.T) (*nt.Peer, *fdchan.Channel, *os.File) {
	t.Helper()
	ours, theirs, err := fdchan.Socketpair(channelMaxRecord)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := fdchan.New(ours, channelMaxRecord)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ch.Close() })
	return nt.NewPeer(t, ch), ch, theirs
}

// socketpair returns both ends of an AF_UNIX socketpair of typ, each
// closed on exec as fdchan's are: a child gets only its ExtraFiles.
func socketpair(t *testing.T, typ int) (a, b *os.File) {
	t.Helper()
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, typ, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	// Non-blocking, so os.NewFile polls them and reads take deadlines.
	for _, fd := range fds {
		if err := syscall.SetNonblock(fd, true); err != nil {
			t.Fatal(err)
		}
	}
	a, b = os.NewFile(uintptr(fds[0]), "a"), os.NewFile(uintptr(fds[1]), "b")
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	return a, b
}

// hostd is wb-hostd's end of a running wb-proxyd's channels.
type hostd struct {
	t          *testing.T
	c          *child
	control    *nt.Peer
	controlCh  *fdchan.Channel
	events     *fdchan.Channel
	accounting *nt.Peer
}

// startProxyd starts wb-proxyd from the fake bundle with the three
// channels of its start interface, and env on top of the markers.
func startProxyd(t *testing.T, env ...string) *hostd {
	t.Helper()
	h := &hostd{t: t}
	var control, events, accounting *os.File
	h.control, h.controlCh, control = channelEnds(t)
	_, h.events, events = channelEnds(t)
	h.accounting, _, accounting = channelEnds(t)
	h.c = spawn(t, bundledCopy(t), []*os.File{control, events, accounting}, nil, nil, env...)
	return h
}

// hello reads and checks wb-proxyd's version record on p, the channel
// named name, and sends wb-hostd's.
func (h *hostd) hello(p *nt.Peer, name string) {
	h.t.Helper()
	if err := p.ReadVersionWithin(childWait); err != nil {
		h.t.Fatalf("wb-proxyd's %s: %v\n%s", name, err, h.c.stderr.String())
	}
	p.SendVersion()
}

// withPayload sends m with the read end of a pipe that holds payload.
func withPayload(t *testing.T, p *nt.Peer, m proto.Message, payload proto.Message) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := egressmsg.WritePayload(w, payload); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	p.Send(m, r)
	_ = r.Close()
}

// recvHostd reads and checks one message from wb-proxyd on the control
// channel.
func (h *hostd) recvHostd() *egressv1.ProxydToHostd {
	h.t.Helper()
	m, err := h.control.Recv(childWait)
	if err != nil {
		h.t.Fatalf("no message from wb-proxyd: %v\n%s", err, h.c.stderr.String())
	}
	msg, ref := egressmsg.DecodeProxydToHostd(m.Record, m.File != nil)
	if ref != nil {
		h.t.Fatalf("wb-proxyd sent a message wb-hostd refuses: %v", ref)
	}
	return msg
}

// start exchanges the version records on the control and accounting
// channels and sends ProxydStart.
func (h *hostd) start() {
	h.t.Helper()
	h.hello(h.control, "control channel")
	h.hello(h.accounting, "accounting channel")
	withPayload(h.t, h.control, &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_ProxydStart{
		ProxydStart: &egressv1.ProxydStart{},
	}}, &egressv1.ProxydStartPayload{})
}

// policy sends the test VM a policy that allows api.example.com on 443
// and waits for its PolicyAck. A fresh HandoffSocket clears the VM's
// policy, so it comes after the hand-off socket, as at a VM's start.
func (h *hostd) policy() {
	h.t.Helper()
	withPayload(h.t, h.control, &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PolicyChange{
		PolicyChange: &egressv1.PolicyChange{Vm: testVM, Sequence: 1},
	}}, &policyv1.EffectivePolicy{Generation: 1, Endpoints: []*policyv1.Endpoint{{
		Source:   &policyv1.Source{Kind: policyv1.SourceKind_SOURCE_KIND_GLOBAL},
		RuleName: "api", Host: "api.example.com", Ports: []uint32{443},
		Protocol: policyv1.Protocol_PROTOCOL_L4, Enforcement: policyv1.Enforcement_ENFORCEMENT_ENFORCE,
	}}})
	if ack := h.recvHostd().GetPolicyAck(); ack.GetVm() != testVM || ack.GetSequence() != 1 {
		h.t.Fatalf("PolicyAck = %v, want %s 1\n%s", ack, testVM, h.c.stderr.String())
	}
}

// handoff gives wb-proxyd the test VM's hand-off socket with number 1,
// exchanges the version records on it, waits for the HandoffSocketAck,
// and returns wb-netd's end. Like wb-hostd, it keeps its copy of
// wb-proxyd's end until wb-proxyd's version record shows it holds it
// (S04-12-descriptor-passing, "Why a sender keeps its copy").
func (h *hostd) handoff() *nt.Peer {
	h.t.Helper()
	netd, _, theirs := channelEnds(h.t)
	h.control.Send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_HandoffSocket{
		HandoffSocket: &egressv1.HandoffSocket{Vm: testVM, Generation: testGen, Number: 1, Fresh: true},
	}}, theirs)
	h.hello(netd, "hand-off socket")
	_ = theirs.Close()
	ack := h.recvHostd().GetHandoffSocketAck()
	if ack.GetVm() != testVM || ack.GetGeneration() != testGen || ack.GetNumber() != 1 {
		h.t.Fatalf("HandoffSocketAck = %v, want %s %d number 1", ack, testVM, testGen)
	}
	return netd
}

// stream hands a stream over on the hand-off socket with a fresh
// AF_UNIX SOCK_STREAM socketpair, and returns wb-netd's end of it.
func stream(t *testing.T, netd *nt.Peer, gen uint64, addr, port uint32, id uint64) *os.File {
	t.Helper()
	ours, theirs := socketpair(t, syscall.SOCK_STREAM)
	netd.Send(&egressv1.NetdMessage{Kind: &egressv1.NetdMessage_Stream{
		Stream: &egressv1.Stream{Generation: gen, Address: addr, Port: port, StreamId: id},
	}}, theirs)
	_ = theirs.Close()
	return ours
}

// expectReset reads the next message on the hand-off socket and checks
// it is a StreamReset for id.
func expectReset(t *testing.T, netd *nt.Peer, id uint64) {
	t.Helper()
	m, err := netd.Recv(childWait)
	if err != nil {
		t.Fatalf("no StreamReset for %d: %v", id, err)
	}
	got, ref := egressmsg.DecodeProxydMessage(m.Record, m.File != nil)
	if ref != nil || got != id {
		t.Fatalf("got a StreamReset for %d (%v), want %d", got, ref, id)
	}
}

// expectEOF checks that the other end of f closed.
func expectEOF(t *testing.T, f *os.File, what string) {
	t.Helper()
	if err := f.SetReadDeadline(time.Now().Add(childWait)); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("%s: read %d, %v, want EOF", what, n, err)
	}
}

// expectChannelEOF checks that wb-proxyd closed its end of ch, after
// any records still in it.
func expectChannelEOF(t *testing.T, ch *fdchan.Channel, what string) {
	t.Helper()
	if err := ch.SetReadDeadline(time.Now().Add(childWait)); err != nil {
		t.Fatal(err)
	}
	for {
		m, err := ch.Recv()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("%s: %v, want EOF", what, err)
		}
		_ = m.Close()
	}
}

// TestChildServes is C02-streams-and-tls, "Stream hand-off", and
// C11-host-daemons, "`wb-proxyd`", for the wb-proxyd program: started
// as wb-hostd starts it, from a helper bundle, it confines itself with
// the shipped profile, takes a hand-off socket, refuses a stream of
// another generation with its descriptor closed, resets an allowed
// stream until the pipeline is built, and exits 0 when wb-hostd closes
// the control channel, with every socket and stream and the event
// channel closed. Confined, it can't read a file outside its bundle's
// metadata or listen, and it connects upstream.
func TestChildServes(t *testing.T) {
	upstream := upstreamServer(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := startProxyd(t, childUpstream+"="+upstream, childOutside+"="+outside)
	h.start()
	netd := h.handoff()
	h.policy()

	// A stream of another generation is reset before its name is looked
	// up, and its socket closed (S07-20-handoff-sockets, "Identity";
	// SEC08-proj-isolation).
	other := stream(t, netd, testGen+1, testAddr, 443, 1)
	expectReset(t, netd, 1)
	expectEOF(t, other, "the stream of another generation")

	// An allowed stream reaches the stub handler, which resets it.
	netd.Send(&egressv1.NetdMessage{Kind: &egressv1.NetdMessage_NameReport{
		NameReport: &egressv1.NameReport{Name: "api.example.com", Address: testAddr},
	}}, nil)
	allowed := stream(t, netd, testGen, testAddr, 443, 2)
	expectReset(t, netd, 2)
	expectEOF(t, allowed, "the allowed stream")

	// wb-hostd closes the control channel.
	_ = h.controlCh.Close()
	code, log := h.c.wait()
	if code != 0 {
		t.Fatalf("exit %d, want 0\n%s", code, log)
	}
	expectLog(t, log, `"rule":"`+ruleStopped+`"`)
	expectLog(t, log, `"rule":"stream-handoff-refused"`, `"check":"generation"`, `"vm":"work"`)
	expectLog(t, log, `"rule":"`+rulePipelineMissing+`"`, `"decision":"reset"`, `"name":"api.example.com"`)
	expectLog(t, log, `"rule":"`+ruleDescriptorLimit+`"`, `"decision":"allow"`)
	expectChannelEOF(t, netd.Ch, "the hand-off socket")
	expectChannelEOF(t, h.events, "the event channel")
	for _, probe := range []string{"outside-denied", "listen-denied", "upstream-allowed"} {
		if !strings.Contains(log, probeOK+probe+"\n") {
			t.Errorf("probe %s didn't pass:\n%s", probe, log)
		}
	}
}

// upstreamServer is a TCP server on the loopback that reads what each
// connection sends, and returns its address.
func upstreamServer(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, c)
			_ = c.Close()
		}
	}()
	return l.Addr().String()
}

// setup is a start of wb-proxyd: the program, descriptors 3 on, the log
// when not the test's pipe, descriptor 1 when not the null device, and
// the environment on top of the child markers.
type setup struct {
	exe    string
	files  []*os.File
	log    *os.File
	stdout *os.File
	env    []string
}

// run starts wb-proxyd as s says and returns its exit status and log.
// The program is the bundled copy unless s names another. A log s names
// that isn't a file has nothing to read back, and run returns no log.
func (s setup) run(t *testing.T) (int, string) {
	t.Helper()
	if s.exe == "" {
		s.exe = bundledCopy(t)
	}
	code, log := spawn(t, s.exe, s.files, s.log, s.stdout, s.env...).wait()
	if s.log == nil {
		return code, log
	}
	defer func() { _ = s.log.Close() }()
	if info, err := s.log.Stat(); err != nil || !info.Mode().IsRegular() {
		return code, ""
	}
	b, err := os.ReadFile(s.log.Name())
	if err != nil {
		t.Fatal(err)
	}
	return code, string(b)
}

// pipe returns a new pipe's ends.
func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	return r, w
}

// TestChildRefused starts wb-proxyd with a bad start interface, and sees
// each refused with its rule and exit status 1 (S04-13-proxyd-start,
// "Start interface"; C11-host-daemons, "`wb-proxyd`").
func TestChildRefused(t *testing.T) {
	// good returns the three channels of a good start, with wb-hostd's
	// ends kept open by the test.
	good := func(t *testing.T) []*os.File {
		_, _, control := channelEnds(t)
		_, _, events := channelEnds(t)
		_, _, accounting := channelEnds(t)
		return []*os.File{control, events, accounting}
	}
	for _, tc := range []struct {
		name string
		make func(t *testing.T) setup
		rule string
	}{
		{"an argument", func(t *testing.T) setup {
			return setup{files: good(t), env: []string{childArgs + "=--serve"}}
		}, ruleArguments},
		{"a program outside a helper bundle", func(t *testing.T) setup {
			return setup{exe: os.Args[0], files: good(t)}
		}, ruleBundleUnknown},
		{"no descriptors", func(*testing.T) setup { return setup{} }, ruleDescriptorInvalid},
		{"a log that isn't a pipe", func(t *testing.T) setup {
			log, err := os.Create(filepath.Join(t.TempDir(), "log"))
			if err != nil {
				t.Fatal(err)
			}
			return setup{files: good(t), log: log}
		}, ruleDescriptorInvalid},
		{"a stream socket as the control channel", func(t *testing.T) setup {
			files := good(t)
			_, files[0] = socketpair(t, syscall.SOCK_STREAM)
			return setup{files: files}
		}, ruleDescriptorInvalid},
		{"a pipe as descriptor 1", func(t *testing.T) setup {
			r, w := pipe(t)
			t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
			return setup{files: good(t), stdout: w}
		}, ruleDescriptorInvalid},
		{"no control channel", func(t *testing.T) setup {
			files := good(t)
			files[0] = nil
			return setup{files: files}
		}, ruleDescriptorInvalid},
		{"no accounting channel", func(t *testing.T) setup {
			files := good(t)
			files[2] = nil
			return setup{files: files}
		}, ruleDescriptorInvalid},
		// The child can't write its refusal to a read end, so only the
		// exit status is checked.
		{"the read end of a pipe as the log", func(t *testing.T) setup {
			r, w := pipe(t)
			t.Cleanup(func() { _ = w.Close() })
			return setup{files: good(t), log: r}
		}, ""},
		{"no event channel", func(t *testing.T) setup {
			files := good(t)
			files[1] = nil
			return setup{files: files}
		}, ruleDescriptorInvalid},
		{"a pipe as the accounting channel", func(t *testing.T) setup {
			files := good(t)
			r, w := pipe(t)
			t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
			files[2] = r
			return setup{files: files}
		}, ruleDescriptorInvalid},
		{"a descriptor above the start interface", func(t *testing.T) setup {
			_, extra := socketpair(t, syscall.SOCK_DGRAM)
			return setup{files: append(good(t), extra)}
		}, ruleDescriptorInvalid},
		{"a hard descriptor limit below the bound", func(t *testing.T) setup {
			return setup{files: good(t), env: []string{childHardLimit + "=1024"}}
		}, ruleDescriptorLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, log := tc.make(t).run(t)
			if code != 1 {
				t.Fatalf("exit %d, want 1\n%s", code, log)
			}
			if tc.rule == "" {
				return
			}
			expectLog(t, log, `"rule":"`+tc.rule+`"`, `"decision":"refuse"`)
		})
	}
}
