package hostlink_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	policyv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/policy/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/hostlink"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
)

// fakeConn is a channel that returns its messages, then end of file,
// and keeps what is sent on it. It runs on every OS, unlike fdchan.
type fakeConn struct {
	mu     sync.Mutex
	msgs   []*fdchan.Message
	sent   [][]byte
	fds    int
	closed chan struct{}
	once   sync.Once
}

func newFakeConn(msgs []*fdchan.Message) *fakeConn {
	return &fakeConn{msgs: msgs, closed: make(chan struct{})}
}

func (c *fakeConn) Send(record []byte, fd syscall.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, bytes.Clone(record))
	if fd != nil {
		c.fds++
	}
	return nil
}

func (c *fakeConn) Recv() (*fdchan.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.msgs) == 0 {
		return nil, io.EOF
	}
	m := c.msgs[0]
	c.msgs = c.msgs[1:]
	return m, nil
}

func (c *fakeConn) TryRecv() (*fdchan.Message, error) { return nil, fdchan.ErrNoMessage }

func (c *fakeConn) SetReadDeadline(time.Time) error { return nil }

func (c *fakeConn) Close() error {
	c.once.Do(func() {
		close(c.closed)
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, m := range c.msgs {
			_ = m.Close()
		}
		c.msgs = nil
	})
	return nil
}

func (c *fakeConn) sends() ([][]byte, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sent, c.fds
}

// countTargets counts what a control channel passes on.
type countTargets struct {
	mu       sync.Mutex
	replaced int
	applied  int
	periods  int
}

func (c *countTargets) Replace(conn handoff.Conn, _, _ uint64) error {
	_ = conn.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.replaced++
	return nil
}

func (c *countTargets) ApplyPolicy(*policy.Policy) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.applied++
}

func (c *countTargets) NewActivePeriod() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.periods++
}

// failBuild is a BuildConnector whose every try fails, and which
// counts its tries.
type failBuild struct{ tries atomic.Int32 }

func (b *failBuild) ConnectBuild(context.Context, func(*os.File) error) error {
	b.tries.Add(1)
	return errors.New("connection refused")
}

// frames splits fuzz bytes into messages. Each frame is a flags byte, a
// 2-byte record length and the record. With flag 1 a payload pipe
// follows: a 2-byte length and the bytes written to it.
func frames(t *testing.T, b []byte) []*fdchan.Message {
	t.Helper()
	var msgs []*fdchan.Message
	for len(b) >= 3 {
		flags, n := b[0], min(int(binary.BigEndian.Uint16(b[1:3])), len(b)-3)
		m := &fdchan.Message{Record: b[3 : 3+n]}
		b = b[3+n:]
		if flags&1 != 0 {
			var payload []byte
			if len(b) >= 2 {
				k := min(int(binary.BigEndian.Uint16(b[:2])), len(b)-2)
				payload, b = b[2:2+k], b[2+k:]
			}
			m.File = pipeWith(t, payload)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

// pipeWith returns the read end of a pipe that holds b and then ends.
func pipeWith(t *testing.T, b []byte) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = w.Write(b)
		_ = w.Close()
	}()
	return r
}

// FuzzNetdControl feeds arbitrary records to wb-netd's control channel,
// accounting channel and hand-off socket. Whatever they hold, wb-netd
// sends no name report, release, stream or accounting record: on each
// channel only its version record, and on the control channel one
// PolicyAck per policy it applied and a BuildConnectFailed per refused
// build connect. A session VM's wb-netd never tries the build
// connection, and the build VM's applies no policy and takes no
// hand-off socket (S07-18-build-network).
func FuzzNetdControl(f *testing.F) {
	frame := func(m proto.Message, payload proto.Message) []byte {
		rec, _ := egressmsg.Marshal(m)
		flags := byte(0)
		var tail []byte
		if payload != nil {
			flags = 1
			p, _ := proto.Marshal(payload)
			tail = binary.BigEndian.AppendUint32(nil, uint32(len(p)))
			tail = append(tail, p...)
			tail = append(binary.BigEndian.AppendUint16(nil, uint16(len(tail))), tail...)
		}
		out := append([]byte{flags}, binary.BigEndian.AppendUint16(nil, uint16(len(rec)))...)
		return append(append(out, rec...), tail...)
	}
	version := append([]byte{0}, binary.BigEndian.AppendUint16(nil, uint16(len(hostversion.Record(nt.Own))))...)
	version = append(version, hostversion.Record(nt.Own)...)
	start := frame(netdStart(), &egressv1.NetdStartPayload{
		Entries: []*egressv1.MappingEntry{{Name: "a.example.com", Address: 0xc6120001}}, DebitCount: 1,
	})
	change := frame(policyChange(1), validPolicy())
	sock := frame(handoffSocket(vm, gen, 1), &policyv1.EffectivePolicy{})
	period := frame(activePeriodStart(vm), nil)
	reset := frame(&egressv1.ProxydMessage{Kind: &egressv1.ProxydMessage_StreamReset{
		StreamReset: &egressv1.StreamReset{StreamId: 1},
	}}, nil)
	cat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	f.Add(cat(version, start, change, sock, change), cat(version, reset, reset))
	f.Add(cat(version, start, sock), cat(version, []byte{0, 0, 1, 0xff}))
	f.Add(cat(version, change), cat(reset))
	f.Add(cat(version, start, period, change, period), cat(version))
	f.Add(cat(version, start, frame(activePeriodStart("isolated"), nil), period), cat(version))
	connect := frame(buildConnect(egressmsg.BuildVM, gen), nil)
	f.Add(cat(version, start, connect, frame(buildConnect(vm, gen), nil), change), cat(version))
	bStart := frame(buildStart(), &egressv1.NetdStartPayload{})
	f.Add(cat(version, bStart, sock, change, period, connect, connect), cat(version))
	f.Add(cat(version, bStart, frame(buildConnect(egressmsg.BuildVM, gen+1), nil), bStart), cat(version))
	f.Fuzz(func(t *testing.T, control, proxyd []byte) {
		log := slog.New(slog.DiscardHandler)

		msgs := frames(t, control)
		periods := periodFrames(msgs)
		conn := newFakeConn(msgs)
		tg := &countTargets{}
		cev := &nt.Events{}
		build := &failBuild{}
		c, err := hostlink.NewControl(hostlink.ControlConfig{
			Conn: conn, Own: nt.Own, Log: log, Handoff: tg, Policy: tg, Period: tg, Events: cev, Build: build,
			BuildRetryWait: time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		k, startErr := c.Start()
		if startErr == nil {
			_ = c.Serve(context.Background())
		} else {
			periods = 0
		}
		if k.Build {
			periods = 0
		}
		checkControlSends(t, conn, tg)
		checkPeriods(t, tg, periods)
		checkControlEvents(t, c, cev)
		if n := build.tries.Load(); n != 0 && !k.Build {
			t.Fatalf("control: a session VM's wb-netd made %d build tries", n)
		}

		hs := newFakeConn(frames(t, proxyd))
		sev := &nt.Events{}
		s := handoff.New(handoff.Config{Own: nt.Own, Log: log, Events: sev})
		s.Replace(hs, 1, 1)
		<-hs.closed
		onlyVersion(t, "hand-off socket", hs)
		checkSocketEnded(t, sev)

		ac := newFakeConn(frames(t, control))
		a, err := hostlink.NewAccounting(hostlink.AccountingConfig{Conn: ac, Own: nt.Own, Log: log})
		if err != nil {
			t.Fatal(err)
		}
		<-ac.closed
		_ = a.Close()
		onlyVersion(t, "accounting channel", ac)
	})
}

// periodFrames counts the frames without a descriptor that decode to an
// ActivePeriodStart naming vm: the most new active periods the control
// channel may pass on.
func periodFrames(msgs []*fdchan.Message) int {
	n := 0
	for _, m := range msgs {
		if m.File != nil {
			continue
		}
		k, ref := egressmsg.DecodeHostdToNetd(m.Record, false)
		if ref == nil && k.GetActivePeriodStart().GetVm() == vm {
			n++
		}
	}
	return n
}

// checkPeriods checks that the control channel passed on at most maxPeriods
// new active periods: none when the start failed, and none for a frame
// with a descriptor or for another VM (S07-03-dns, "Wildcard budget").
func checkPeriods(t *testing.T, tg *countTargets, maxPeriods int) {
	t.Helper()
	tg.mu.Lock()
	defer tg.mu.Unlock()
	if tg.periods > maxPeriods {
		t.Fatalf("control: %d new active periods passed on, at most %d allowed", tg.periods, maxPeriods)
	}
}

// onlyVersion checks that the version record is all that was sent on c.
func onlyVersion(t *testing.T, what string, c *fakeConn) {
	t.Helper()
	sent, fds := c.sends()
	if len(sent) != 1 || !bytes.Equal(sent[0], hostversion.Record(nt.Own)) || fds != 0 {
		t.Fatalf("%s: sent %d records and %d descriptors beside the version record", what, len(sent), fds)
	}
}

// checkControlEvents checks that the control channel's only events are
// refusals: of hand-off sockets, of build connects, and of messages
// build mode doesn't take, each rule counted in order. No pipe is taken
// as a hand-off socket, so each one it read is refused on the event
// channel (S07-20-handoff-sockets, "Audit"). Every refusal the
// control's recorder counted reached the event channel.
func checkControlEvents(t *testing.T, c *hostlink.Control, ev *nt.Events) {
	t.Helper()
	rules := []netd.Rule{netd.RuleHandoffSocketRefused, netd.RuleBuildConnectRefused, netd.RuleBuildModeRefused}
	counts := map[netd.Rule]uint64{}
	for i, e := range ev.List() {
		if !slices.Contains(rules, e.Rule) {
			t.Fatalf("control: event %d is %+v, not a refusal", i, e)
		}
		counts[e.Rule]++
		if e.Decision != netd.Refuse || e.Count != counts[e.Rule] {
			t.Fatalf("control: event %d is %+v, want refuse with count %d", i, e, counts[e.Rule])
		}
	}
	for _, rule := range rules {
		if n := c.Recorder().Count(rule); counts[rule] != n {
			t.Fatalf("control: %d events of %s, but the recorder counted %d", counts[rule], rule, n)
		}
	}
}

// checkSocketEnded checks that the closed hand-off socket recorded its
// end once, with close-socket, by the time it closed: a socket records
// handoff-socket-ended before it closes its descriptor
// (S07-20-handoff-sockets, "Audit").
func checkSocketEnded(t *testing.T, ev *nt.Events) {
	t.Helper()
	var ended int
	for _, e := range ev.List() {
		if e.Rule != netd.RuleHandoffSocketEnded {
			continue
		}
		ended++
		if e.Decision != netd.CloseSocket {
			t.Fatalf("hand-off socket: %+v, want close-socket", e)
		}
	}
	if ended != 1 {
		t.Fatalf("hand-off socket: %d handoff-socket-ended events, want 1: %+v", ended, ev.List())
	}
}

// checkControlSends checks that the control channel sent its version
// record, then one PolicyAck per applied policy and BuildConnectFailed
// with build-connect-refused for refused build connects, and no
// descriptor: no try succeeds. No hand-off socket was taken: a pipe is
// never a datagram socket.
func checkControlSends(t *testing.T, c *fakeConn, tg *countTargets) {
	t.Helper()
	sent, fds := c.sends()
	if len(sent) == 0 || !bytes.Equal(sent[0], hostversion.Record(nt.Own)) || fds != 0 {
		t.Fatalf("control: sent %d records and %d descriptors", len(sent), fds)
	}
	acks := 0
	for _, rec := range sent[1:] {
		m, ref := egressmsg.DecodeNetdToHostd(rec, false)
		switch {
		case ref != nil:
			t.Fatalf("control: sent %x, refused: %v", rec, ref)
		case m.GetPolicyAck() != nil:
			acks++
		case m.GetBuildConnectFailed().GetRule() == egressmsg.RuleBuildConnectRefused:
		default:
			t.Fatalf("control: sent %v, not a PolicyAck or a refused build connect", m)
		}
	}
	tg.mu.Lock()
	defer tg.mu.Unlock()
	if tg.applied != acks || tg.replaced != 0 {
		t.Fatalf("control: %d policies applied, %d acknowledgments, %d sockets taken", tg.applied, acks, tg.replaced)
	}
}
