package handoff_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/handoff"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

const generation = 7

var (
	quiet = slog.New(slog.DiscardHandler)
	addr  = netip.MustParseAddr("198.18.0.9")
	flow  = netd.NamedFlow{
		Guest: netip.MustParseAddrPort("10.0.2.15:50000"), Dest: netip.AddrPortFrom(addr, 443),
		Name: nt.Name("example.com"),
	}
)

// setupWith returns a Sender of cfg, whose Own it sets and whose Log
// it sets when nil, with a hand-off socket of generation, and the fake
// wb-proxyd at its far end, which hasn't read or sent anything.
func setupWith(t *testing.T, cfg handoff.Config) (*handoff.Sender, *nt.Peer) {
	t.Helper()
	ours, theirs := nt.ChanPair(t)
	cfg.Own = nt.Own
	if cfg.Log == nil {
		cfg.Log = quiet
	}
	s := handoff.New(cfg)
	s.Replace(ours, generation, 1)
	t.Cleanup(s.Close)
	return s, nt.NewPeer(t, theirs)
}

// setupEvents is setupWith with an event channel fake in cfg, which it
// returns.
func setupEvents(t *testing.T, cfg handoff.Config) (*handoff.Sender, *nt.Peer, *nt.Events) {
	t.Helper()
	ev := &nt.Events{}
	cfg.Events = ev
	s, proxyd := setupWith(t, cfg)
	return s, proxyd, ev
}

// wantRecorded checks that rule was recorded n times, and that each
// record reached the event channel (S07-20-handoff-sockets, "Audit").
func wantRecorded(t *testing.T, s *handoff.Sender, ev *nt.Events, rule netd.Rule, n uint64) {
	t.Helper()
	if got := s.Recorder().Count(rule); got != n {
		t.Errorf("%s counted %d, want %d", rule, got, n)
	}
	if got := ev.Count(rule); got != n {
		t.Errorf("%s on the event channel %d times, want %d", rule, got, n)
	}
}

// wantLogOnly checks that rule was counted n times, and never reached
// the event channel: it goes to the daemon log only
// (S07-20-handoff-sockets, "Audit").
func wantLogOnly(t *testing.T, s *handoff.Sender, ev *nt.Events, rule netd.Rule, n uint64) {
	t.Helper()
	if got := s.Recorder().Count(rule); got != n {
		t.Errorf("%s counted %d, want %d", rule, got, n)
	}
	if got := ev.Count(rule); got != 0 {
		t.Errorf("%s on the event channel %d times, want the log only", rule, got)
	}
}

// handOff runs HandOffStream and closes the channel it returns when
// HandOffStream returns.
func handOff(s *handoff.Sender, conn netd.StreamConn) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.HandOffStream(conn, flow)
	}()
	return done
}

// takeStream reads the Stream message and returns its id and wb-proxyd's
// end of the stream.
func takeStream(t *testing.T, proxyd *nt.Peer) (uint64, net.Conn) {
	t.Helper()
	m := proxyd.Next(time.Second)
	msg, ref := egressmsg.DecodeNetdMessage(m.Record, m.File != nil)
	if ref != nil {
		_ = m.Close()
		t.Fatal(ref)
	}
	if msg.Kind != egressmsg.KindStream || msg.Generation != generation || msg.Addr != addr || msg.Port != 443 {
		_ = m.Close()
		t.Fatalf("got %+v, want a stream of generation %d to %v:443", msg, generation, addr)
	}
	conn, err := net.FileConn(m.File)
	_ = m.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return msg.StreamID, conn
}

func readExactly(t *testing.T, c net.Conn, want string) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, len(want))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != want {
		t.Fatalf("read %q, %v, want %q", buf, err, want)
	}
}

func write(t *testing.T, c net.Conn, s string) {
	t.Helper()
	if _, err := c.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

// guestEnd reads the guest's connection to its end and returns the
// error: io.EOF for a FIN, ECONNRESET for an RST.
func guestEnd(t *testing.T, guest net.Conn) error {
	t.Helper()
	_ = guest.SetReadDeadline(time.Now().Add(2 * time.Second))
	var buf [64]byte
	n, err := guest.Read(buf[:])
	if n > 0 {
		t.Fatalf("the guest read %q, want its end", buf[:n])
	}
	return err
}

func wait(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HandOffStream didn't return")
	}
}

func resetStream(proxyd *nt.Peer, id uint64) {
	proxyd.Send(&egressv1.ProxydMessage{Kind: &egressv1.ProxydMessage_StreamReset{
		StreamReset: &egressv1.StreamReset{StreamId: id},
	}}, nil)
}

// exchange sends bytes each way on a stream, with the guest's FIN in
// between: wb-proxyd reads the guest's bytes and then end of file, and
// still writes to the guest.
func exchange(t *testing.T, guest *net.TCPConn, conn net.Conn) {
	t.Helper()
	write(t, guest, "ping")
	readExactly(t, conn, "ping")
	if err := guest.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	var one [1]byte
	if _, err := conn.Read(one[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("wb-proxyd read %v after the guest's FIN, want EOF", err)
	}
	write(t, conn, "pong")
	readExactly(t, guest, "pong")
}

// TestStreamEnds checks the bytes and the end of a stream each way: a
// guest FIN gives wb-proxyd end of file, wb-proxyd's close gives the
// guest a FIN, and a StreamReset sent before the close gives the guest
// an RST, logged with stream-reset (S07-05-stream-hand-off, "Resets").
func TestStreamEnds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reset bool
		want  error
	}{
		{"clean close gives a FIN", false, io.EOF},
		{"StreamReset gives an RST", true, syscall.ECONNRESET},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{})
			proxyd.Hello()
			ours, guest := nt.TCPPair(t)
			done := handOff(s, ours)
			id, conn := takeStream(t, proxyd)

			exchange(t, guest, conn)
			if tc.reset {
				resetStream(proxyd, id)
			}
			_ = conn.Close()
			if err := guestEnd(t, guest); !errors.Is(err, tc.want) {
				t.Fatalf("the guest's end is %v, want %v", err, tc.want)
			}
			wait(t, done)
			var resets uint64
			if tc.reset {
				resets = 1
			}
			wantRecorded(t, s, ev, netd.RuleStreamReset, resets)
			// wb-proxyd's byte released wb-netd's copy of its end, so
			// its close reached the guest long before StreamHoldTimeout.
			wantLogOnly(t, s, ev, netd.RuleStreamHoldExpired, 0)
		})
	}
}

// TestStreamHold checks that wb-netd keeps its copy of the end it sent
// until wb-proxyd holds it, bounded by the hold deadline
// (S07-05-stream-hand-off, "Transport"; SEC13-bounded-resources). A
// wb-proxyd that closes the stream without a byte or a StreamReset
// gives the guest its FIN only once the deadline passed, logged with
// stream-hold-expired. A StreamReset releases the copy at once: with a
// deadline far beyond the test's wait, the guest still gets its RST.
func TestStreamHold(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hold    time.Duration
		reset   bool
		want    error
		expired uint64
	}{
		{"close without a byte waits for the deadline", 300 * time.Millisecond, false, io.EOF, 1},
		{"StreamReset releases the copy", time.Minute, true, syscall.ECONNRESET, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{StreamHold: tc.hold})
			proxyd.Hello()
			ours, guest := nt.TCPPair(t)
			start := time.Now() // before the send, which starts the deadline
			done := handOff(s, ours)
			id, conn := takeStream(t, proxyd)
			if tc.reset {
				resetStream(proxyd, id)
			}
			_ = conn.Close()
			if err := guestEnd(t, guest); !errors.Is(err, tc.want) {
				t.Fatalf("the guest's end is %v, want %v", err, tc.want)
			}
			if elapsed := time.Since(start); tc.expired == 1 && elapsed < tc.hold {
				t.Errorf("the guest's FIN came after %v, before the hold deadline %v", elapsed, tc.hold)
			}
			_ = guest.CloseWrite() // so the copy toward wb-proxyd ends too
			wait(t, done)
			wantLogOnly(t, s, ev, netd.RuleStreamHoldExpired, tc.expired)
		})
	}
}

// holdGate is a slog.Handler that blocks each stream-hold-expired
// record until release is closed, and says on entered that one came.
type holdGate struct {
	entered, release chan struct{}
}

func (g *holdGate) Enabled(context.Context, slog.Level) bool { return true }
func (g *holdGate) WithAttrs([]slog.Attr) slog.Handler       { return g }
func (g *holdGate) WithGroup(string) slog.Handler            { return g }

func (g *holdGate) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "netd "+string(netd.RuleStreamHoldExpired) {
		close(g.entered)
		<-g.release
	}
	return nil
}

// TestStreamHoldNoteFirst checks that the hold deadline logs
// stream-hold-expired before it releases the copy: while the log
// handler holds the record, the guest gets no FIN, and once the handler
// returns it does (S07-20-handoff-sockets, "Audit").
func TestStreamHoldNoteFirst(t *testing.T) {
	g := &holdGate{entered: make(chan struct{}), release: make(chan struct{})}
	s, proxyd := setupWith(t, handoff.Config{StreamHold: 100 * time.Millisecond, Log: slog.New(g)})
	proxyd.Hello()
	ours, guest := nt.TCPPair(t)
	done := handOff(s, ours)
	_, conn := takeStream(t, proxyd)
	_ = conn.Close()
	select {
	case <-g.entered:
	case <-time.After(2 * time.Second):
		close(g.release)
		t.Fatal("no stream-hold-expired record")
	}
	_ = guest.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	var one [1]byte
	_, err := guest.Read(one[:])
	close(g.release)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("while the note was logged, the guest's read got %v, want its deadline", err)
	}
	if err := guestEnd(t, guest); !errors.Is(err, io.EOF) {
		t.Fatalf("the guest's end is %v, want %v", err, io.EOF)
	}
	_ = guest.CloseWrite()
	wait(t, done)
}

// failWrite is a guest connection whose every write fails with err.
type failWrite struct {
	nt.TCPConn
	err error
}

func (c failWrite) Write([]byte) (int, error) { return 0, c.err }

// stackTimeout is an error of the shape gonet's timeoutError has: a
// net.Error whose Timeout is true, which isn't os.ErrDeadlineExceeded.
type stackTimeout struct{}

func (stackTimeout) Error() string   { return "i/o timeout" }
func (stackTimeout) Timeout() bool   { return true }
func (stackTimeout) Temporary() bool { return true }

// TestGuestWriteFails checks that a write of wb-proxyd's bytes to the
// guest that passes GuestWriteTimeout or fails resets the guest, and is
// recorded first with its rule (SEC13-bounded-resources).
func TestGuestWriteFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		rule netd.Rule
	}{
		{"deadline", os.ErrDeadlineExceeded, netd.RuleGuestWriteTimeout},
		// The stack's connection (gonet) reports its write deadline so.
		{"stack timeout", &net.OpError{Op: "write", Net: "tcp", Err: stackTimeout{}}, netd.RuleGuestWriteTimeout},
		{"failure", syscall.EPIPE, netd.RuleGuestWriteFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{})
			proxyd.Hello()
			ours, guest := nt.TCPPair(t)
			done := handOff(s, failWrite{TCPConn: ours, err: tc.err})
			_, conn := takeStream(t, proxyd)
			write(t, conn, "pong")
			if err := guestEnd(t, guest); !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("the guest's end is %v, want an RST", err)
			}
			wait(t, done)
			wantRecorded(t, s, ev, tc.rule, 1)
		})
	}
}

// tcpStreamPair is a StreamPair over a loopback TCP connection. Its
// ends are stream sockets as the socketpair's are, and an end closed
// with SO_LINGER 0 gives the other a read error other than end of file.
func tcpStreamPair(t *testing.T) func() (*os.File, *os.File, error) {
	return func() (*os.File, *os.File, error) {
		a, b := nt.TCPPair(t)
		fa, err := a.File()
		if err != nil {
			return nil, nil, err
		}
		fb, err := b.File()
		if err != nil {
			_ = fa.Close()
			return nil, nil, err
		}
		_ = a.Close()
		_ = b.Close()
		return fa, fb, nil
	}
}

// abort closes a TCP connection with an RST.
func abort(t *testing.T, c net.Conn) {
	t.Helper()
	tcp, ok := c.(*net.TCPConn)
	if !ok {
		t.Fatalf("the connection is a %T, not TCP", c)
	}
	_ = tcp.SetLinger(0)
	_ = tcp.Close()
}

// TestStreamReadFails checks that a read from wb-proxyd's end of a
// stream that fails, other than at end of file, resets the guest
// recorded with proxyd-stream-read-failed, and that a StreamReset read
// before it still makes the reset stream-reset
// (S07-05-stream-hand-off, "Resets").
func TestStreamReadFails(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reset bool
		rule  netd.Rule
		other netd.Rule
	}{
		{"read error", false, netd.RuleProxydStreamReadFailed, netd.RuleStreamReset},
		{"StreamReset first", true, netd.RuleStreamReset, netd.RuleProxydStreamReadFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{StreamPair: tcpStreamPair(t)})
			proxyd.Hello()
			ours, guest := nt.TCPPair(t)
			done := handOff(s, ours)
			id, conn := takeStream(t, proxyd)
			write(t, conn, "x") // releases wb-netd's copy, so the RST below reaches it
			readExactly(t, guest, "x")
			if tc.reset {
				resetStream(proxyd, id)
			}
			abort(t, conn)
			if err := guestEnd(t, guest); !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("the guest's end is %v, want an RST", err)
			}
			wait(t, done)
			wantRecorded(t, s, ev, tc.rule, 1)
			wantRecorded(t, s, ev, tc.other, 0)
		})
	}
}

// TestStreamSendFails checks that a stream whose Stream message can't
// go out within SendTimeout resets the guest, recorded with
// handoff-send-failed on the event channel too (I730), and is never sent
// later.
func TestStreamSendFails(t *testing.T) {
	s, proxyd, ev := setupEvents(t, handoff.Config{})
	proxyd.ReadVersion() // and never sends its own, so every send waits
	ours, guest := nt.TCPPair(t)
	start := time.Now()
	done := handOff(s, ours)
	if err := guestEnd(t, guest); !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("the guest's end is %v, want an RST", err)
	}
	wait(t, done)
	if d := time.Since(start); d < handoff.SendTimeout {
		t.Errorf("reset after %v, before SendTimeout", d)
	}
	wantRecorded(t, s, ev, netd.RuleHandoffSendFailed, 1)
	if got := ev.List(); len(got) != 1 || got[0].Decision != netd.Reset {
		t.Errorf("events %+v, want one reset", got)
	}
	proxyd.SendVersion()
	if err := report(s); err != nil {
		t.Fatal(err)
	}
	m := proxyd.Next(time.Second)
	defer func() { _ = m.Close() }()
	if msg, ref := egressmsg.DecodeNetdMessage(m.Record, m.File != nil); ref != nil || msg.Kind != egressmsg.KindNameReport {
		t.Fatalf("got %+v, %v after the failed stream, want only the report", msg, ref)
	}
}

// TestSocketEnds checks that every stream of a hand-off socket is reset
// when the socket ends: wb-proxyd closes it, sends a message that fails
// its check, or a new socket replaces it. A send after it fails.
func TestSocketEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, s *handoff.Sender, proxyd *nt.Peer)
		rule netd.Rule
	}{
		{"closed", func(_ *testing.T, _ *handoff.Sender, p *nt.Peer) { _ = p.Ch.Close() }, netd.RuleHandoffSocketEnded},
		{"malformed message", func(t *testing.T, _ *handoff.Sender, p *nt.Peer) {
			if err := p.Ch.Send([]byte{0xff}, nil); err != nil {
				t.Fatal(err)
			}
		}, netd.RuleProxydMessageRefused},
		{"message with a descriptor", func(t *testing.T, _ *handoff.Sender, p *nt.Peer) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close(); _ = w.Close() }()
			p.Send(&egressv1.ProxydMessage{Kind: &egressv1.ProxydMessage_StreamReset{
				StreamReset: &egressv1.StreamReset{StreamId: 1},
			}}, r)
		}, netd.RuleProxydMessageRefused},
		{"replaced", func(t *testing.T, s *handoff.Sender, _ *nt.Peer) {
			ours, _ := nt.ChanPair(t)
			s.Replace(ours, generation+1, 2)
		}, netd.RuleHandoffSocketEnded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{})
			proxyd.Hello()
			ours, guest := nt.TCPPair(t)
			done := handOff(s, ours)
			takeStream(t, proxyd)
			tc.end(t, s, proxyd)
			if err := guestEnd(t, guest); !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("the guest's end is %v, want an RST", err)
			}
			wait(t, done)
			wantRecorded(t, s, ev, tc.rule, 1)
			// Each end is recorded with handoff-socket-ended, a refused
			// message's too.
			wantRecorded(t, s, ev, netd.RuleHandoffSocketEnded, 1)
			if err := report(s); err == nil {
				t.Error("a report after the socket ended was sent")
			}
		})
	}
}

// TestStreamResetUnknown checks that a StreamReset for a stream wb-netd
// doesn't hold is logged and ignored, and the socket goes on.
func TestStreamResetUnknown(t *testing.T) {
	s, proxyd, ev := setupEvents(t, handoff.Config{})
	proxyd.Hello()
	resetStream(proxyd, 99)
	if n := nt.WaitCount(s.Recorder(), netd.RuleStreamResetUnknown); n != 1 {
		t.Fatalf("stream-reset-unknown counted %d, want 1", n)
	}
	wantLogOnly(t, s, ev, netd.RuleStreamResetUnknown, 1)
	if err := report(s); err != nil {
		t.Fatalf("a report after the unknown reset: %v", err)
	}
}

// TestVersionRecordRefused checks that a hand-off socket whose peer
// sends another build's version record, or one with a descriptor, ends
// at once, and every send on it fails.
func TestVersionRecordRefused(t *testing.T) {
	for name, send := range map[string]func(t *testing.T, p *nt.Peer){
		"another version": func(t *testing.T, p *nt.Peer) {
			if err := p.Ch.Send(hostversion.Record("9.9.9-dev+other"), nil); err != nil {
				t.Fatal(err)
			}
		},
		"with a descriptor": func(t *testing.T, p *nt.Peer) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close(); _ = w.Close() }()
			if err := p.Ch.Send(hostversion.Record(nt.Own), r); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, proxyd, ev := setupEvents(t, handoff.Config{})
			proxyd.ReadVersion()
			send(t, proxyd)
			err := report(s)
			if !errors.Is(err, handoff.ErrNoSocket) {
				t.Fatalf("report: %v, want ErrNoSocket", err)
			}
			wantRecorded(t, s, ev, netd.RuleProxydMessageRefused, 1)
		})
	}
}

// report sends a report of flow's name within SendTimeout, as the pool
// does.
func report(s *handoff.Sender) error {
	ctx, cancel := context.WithTimeout(context.Background(), handoff.SendTimeout)
	defer cancel()
	return s.Report(ctx, flow.Name, addr)
}

// release sends a release of addr within SendTimeout.
func release(s *handoff.Sender) error {
	ctx, cancel := context.WithTimeout(context.Background(), handoff.SendTimeout)
	defer cancel()
	return s.Release(ctx, addr)
}

// TestNoSocket checks that a Sender without a hand-off socket fails
// every send at once.
func TestNoSocket(t *testing.T) {
	s := handoff.New(handoff.Config{Own: nt.Own, Log: quiet})
	if err := report(s); !errors.Is(err, handoff.ErrNoSocket) {
		t.Errorf("report: %v, want ErrNoSocket", err)
	}
	if err := release(s); !errors.Is(err, handoff.ErrNoSocket) {
		t.Errorf("release: %v, want ErrNoSocket", err)
	}
}

// slowClose is a hand-off socket whose first Close waits for release,
// so a test acts while the socket is ending.
type slowClose struct {
	*fdchan.Channel
	entered, release chan struct{}
	once             sync.Once
}

func (c *slowClose) Close() error {
	c.once.Do(func() {
		close(c.entered)
		<-c.release
	})
	return c.Channel.Close()
}

// TestCloseOrder checks that wb-proxyd closing the hand-off socket and
// then a stream's socket gives the guest an RST, not a FIN, also when
// wb-netd reads the stream's end of file while the socket is ending
// (S07-05-stream-hand-off, "Resets"). wb-proxyd sends no byte, so
// wb-netd reads that end of file once a short hold deadline passed.
func TestCloseOrder(t *testing.T) {
	ch, theirs := nt.ChanPair(t)
	ours := &slowClose{Channel: ch, entered: make(chan struct{}), release: make(chan struct{})}
	s := handoff.New(handoff.Config{Own: nt.Own, Log: quiet, StreamHold: 100 * time.Millisecond})
	s.Replace(ours, generation, 1)
	t.Cleanup(s.Close)
	proxyd := nt.NewPeer(t, theirs)
	proxyd.Hello()
	conn, guest := nt.TCPPair(t)
	done := handOff(s, conn)
	_, stream := takeStream(t, proxyd)

	_ = proxyd.Ch.Close()
	select {
	case <-ours.entered: // the socket has ended, and its streams aren't reset yet
	case <-time.After(2 * time.Second):
		t.Fatal("the hand-off socket didn't end")
	}
	_ = stream.Close()
	err := guestEnd(t, guest)
	close(ours.release)
	if !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("the guest's end is %v, want an RST", err)
	}
	wait(t, done)
}

// TestNoVersionRecord checks that a hand-off socket whose wb-proxyd
// sends no version record within the version timeout ends, refused with
// peer-version-timeout, and every send on it fails (S04-architecture,
// "The version record").
func TestNoVersionRecord(t *testing.T) {
	ours, theirs := nt.ChanPair(t)
	ev := &nt.Events{}
	s := handoff.New(handoff.Config{Own: nt.Own, Log: quiet, VersionTimeout: 50 * time.Millisecond, Events: ev})
	s.Replace(ours, generation, 1)
	t.Cleanup(s.Close)
	nt.NewPeer(t, theirs).ReadVersion()
	if n := ev.WaitCount(netd.RuleProxydMessageRefused); n != 1 {
		t.Fatalf("proxyd-message-refused on the event channel %d times, want 1", n)
	}
	if err := report(s); !errors.Is(err, handoff.ErrNoSocket) {
		t.Fatalf("report: %v, want ErrNoSocket", err)
	}
}

// TestRecordedBeforeReset checks that a reset's record is on the event
// channel before the guest sees the RST (S07-20-handoff-sockets,
// "Audit", SEC10-audit). The event channel fake holds each event of the
// rule until the test has seen that the guest's connection is still
// open.
func TestRecordedBeforeReset(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rule  netd.Rule
		drive func(t *testing.T, s *handoff.Sender, proxyd *nt.Peer, ours netd.StreamConn) chan struct{}
	}{
		{"send failed", netd.RuleHandoffSendFailed, func(_ *testing.T, s *handoff.Sender, p *nt.Peer, ours netd.StreamConn) chan struct{} {
			p.ReadVersion() // and never sends its own, so the send fails
			return handOff(s, ours)
		}},
		{"socket ended", netd.RuleHandoffSocketEnded, func(t *testing.T, s *handoff.Sender, p *nt.Peer, ours netd.StreamConn) chan struct{} {
			p.Hello()
			done := handOff(s, ours)
			takeStream(t, p)
			_ = p.Ch.Close()
			return done
		}},
		{"stream reset", netd.RuleStreamReset, func(t *testing.T, s *handoff.Sender, p *nt.Peer, ours netd.StreamConn) chan struct{} {
			p.Hello()
			done := handOff(s, ours)
			id, conn := takeStream(t, p)
			resetStream(p, id)
			_ = conn.Close()
			return done
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			ev := &nt.Events{Hook: func(e nt.Event) {
				if e.Rule == tc.rule {
					once.Do(func() { close(seen) })
					<-release
				}
			}}
			s, proxyd := setupWith(t, handoff.Config{Events: ev})
			ours, guest := nt.TCPPair(t)
			done := tc.drive(t, s, proxyd, ours)
			select {
			case <-seen:
			case <-time.After(2 * time.Second):
				close(release)
				t.Fatalf("no %s on the event channel", tc.rule)
			}
			_ = guest.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			var buf [1]byte
			_, err := guest.Read(buf[:])
			close(release)
			if !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("while %s was being recorded, the guest's read returned %v, want no end yet", tc.rule, err)
			}
			if err := guestEnd(t, guest); !errors.Is(err, syscall.ECONNRESET) {
				t.Fatalf("the guest's end is %v, want an RST", err)
			}
			wait(t, done)
		})
	}
}
