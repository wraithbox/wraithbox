package handoff

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// failConn is a Conn whose sends fail with err, or with ENOBUFS, as a
// full socket buffer does, when err is nil.
type failConn struct {
	mu     sync.Mutex
	closed bool
	sends  int
	err    error
}

func (c *failConn) Send([]byte, syscall.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sends++
	if c.err != nil {
		return c.err
	}
	return syscall.ENOBUFS
}

// ctlConn is a control channel that keeps what wb-proxyd sends, or
// fails each send with err.
type ctlConn struct {
	mu     sync.Mutex
	sent   [][]byte
	err    error
	closed bool
}

func (c *ctlConn) Send(b []byte, _ syscall.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.sent = append(c.sent, append([]byte(nil), b...))
	return nil
}

func (c *ctlConn) Recv() (*fdchan.Message, error) { return nil, io.EOF }

func (c *ctlConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

// messages decodes what wb-proxyd sent, as wb-hostd does.
func (c *ctlConn) messages(t *testing.T) []*egressv1.ProxydToHostd {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*egressv1.ProxydToHostd, 0, len(c.sent))
	for _, b := range c.sent {
		m, ref := egressmsg.DecodeProxydToHostd(b, false)
		if ref != nil {
			t.Fatalf("wb-proxyd sent a message wb-hostd refuses: %v", ref)
		}
		out = append(out, m)
	}
	return out
}

func (c *failConn) Recv() (*fdchan.Message, error) { return nil, io.EOF }

func (c *failConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

type nopHandler struct{}

func (nopHandler) HandleStream(*Stream) {}

type nopWildcard struct{}

func (nopWildcard) RecordWildcardName(context.Context, string, dnsname.Name) error { return nil }

// TestResetSendFails resets a stream whose StreamReset can't be sent.
// The hand-off socket closes, with every other stream on it, and the
// failure is logged and reported to wb-hostd in one HandoffSocketClosed
// with the rule and check its error sorts into (S07-05-stream-hand-off,
// "Resets"; S07-20-handoff-sockets, "Closing a socket").
func TestResetSendFails(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		rule  string
		check egressmsg.Check
	}{
		{"no buffer space", syscall.ENOBUFS, RuleStreamResetUnsent, egressmsg.CheckBufferFull},
		{"would block", syscall.EAGAIN, RuleStreamResetUnsent, egressmsg.CheckBufferFull},
		{"another error", errors.New("an error"), RuleHandoffSocketEnded, egressmsg.CheckPeerClosed},
		{"peer shut its read side", syscall.EINVAL, RuleHandoffSocketEnded, egressmsg.CheckPeerClosed},
		{"peer closed after the reset", syscall.EDESTADDRREQ, RuleHandoffSocketEnded, egressmsg.CheckPeerClosed},
		{"bad descriptor", syscall.EBADF, RuleHandoffSocketEnded, egressmsg.CheckSendFailed},
		{"no memory", syscall.ENOMEM, RuleHandoffSocketEnded, egressmsg.CheckSendFailed},
		{"not a socket", syscall.ENOTSOCK, RuleHandoffSocketEnded, egressmsg.CheckSendFailed},
		{"bad address", syscall.EFAULT, RuleHandoffSocketEnded, egressmsg.CheckSendFailed},
		{"deadline", os.ErrDeadlineExceeded, RuleStreamResetUnsent, egressmsg.CheckDeadline},
		{"broken pipe", syscall.EPIPE, RuleHandoffSocketEnded, egressmsg.CheckPeerClosed},
		{"connection reset", syscall.ECONNRESET, RuleHandoffSocketEnded, egressmsg.CheckPeerClosed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newResetFixture(t, tc.err)
			f.streams[0].Reset()
			f.expectClosed(t)
			f.expectNotice(t, tc.rule, tc.check)
			f.streams[1].Reset()
			if f.conn.sends != 1 || len(f.ctl.messages(t)) != 1 {
				t.Fatalf("a stream ended with its socket sent a StreamReset or a second notice")
			}
		})
	}
}

// resetFixture is a hand-off socket number 7 of the work VM with two
// streams, whose sends fail.
type resetFixture struct {
	logs    *bytes.Buffer
	ctl     *ctlConn
	conn    *failConn
	st      *vmState
	sock    *socket
	streams []*Stream
	peers   []net.Conn
}

func newResetFixture(t *testing.T, err error) *resetFixture {
	t.Helper()
	r, logs := logReceiver(t)
	f := &resetFixture{logs: logs, ctl: &ctlConn{}, conn: &failConn{err: err}}
	r.ctl = f.ctl
	f.st = &vmState{slot: "work", copy: newMapping()}
	f.sock = newSocket(r, f.st, 1, 7, f.conn)
	f.st.sock = f.sock
	for i := range 2 {
		c, peer := net.Pipe()
		s := &Stream{VM: "work", Generation: 1, ID: uint64(i + 1), Conn: c, sock: f.sock}
		f.sock.streams[s] = struct{}{}
		f.streams, f.peers = append(f.streams, s), append(f.peers, peer)
	}
	return f
}

// expectClosed checks that the socket closed after one send, with
// every stream on it.
func (f *resetFixture) expectClosed(t *testing.T) {
	t.Helper()
	if !f.conn.closed || f.conn.sends != 1 {
		t.Fatalf("hand-off socket closed %v after %d sends, want closed after 1", f.conn.closed, f.conn.sends)
	}
	for i, p := range f.peers {
		if _, err := p.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Fatalf("stream %d: read = %v, want EOF", i+1, err)
		}
	}
	if f.st.sock != nil || len(f.sock.streams) != 0 {
		t.Fatalf("socket still held: %v, %d streams", f.st.sock != nil, len(f.sock.streams))
	}
}

// expectNotice checks the log and the one HandoffSocketClosed sent.
func (f *resetFixture) expectNotice(t *testing.T, rule string, check egressmsg.Check) {
	t.Helper()
	for _, want := range []string{`"rule":"` + rule + `"`, `"check":"` + string(check) + `"`, `"stream_id":1`, `"vm":"work"`} {
		if !strings.Contains(f.logs.String(), want) {
			t.Fatalf("log lacks %s:\n%s", want, f.logs.String())
		}
	}
	msgs := f.ctl.messages(t)
	if len(msgs) != 1 {
		t.Fatalf("sent %v, want one HandoffSocketClosed", msgs)
	}
	closed := msgs[0].GetHandoffSocketClosed()
	if closed.GetVm() != "work" || closed.GetGeneration() != 1 || closed.GetNumber() != 7 ||
		closed.GetRule() != rule || closed.GetCheck() != string(check) {
		t.Fatalf("HandoffSocketClosed = %v, want %s %s for number 7", closed, rule, check)
	}
}

// logReceiver is a receiver with no control channel that logs to the
// buffer it returns.
func logReceiver(t *testing.T) (*Receiver, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	r, err := NewReceiver(Config{
		Handler: nopHandler{}, Wildcard: nopWildcard{},
		Log: slog.New(slog.NewJSONHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, &logs
}

// TestClosedUnsentEndsControl checks that a HandoffSocketClosed that
// can't be sent ends the control channel, with the cause Serve returns,
// so no socket wb-proxyd closed goes unreported
// (S07-20-handoff-sockets, "`wb-proxyd`'s end"). A socket that closed
// already sends no notice.
func TestClosedUnsentEndsControl(t *testing.T) {
	r, logs := logReceiver(t)
	ctl := &ctlConn{err: syscall.ENOBUFS}
	r.ctl = ctl
	st := &vmState{slot: "work", copy: newMapping()}
	sock := newSocket(r, st, 1, 3, &failConn{})
	st.sock = sock
	sock.ended(egressmsg.CheckPeerClosed, io.EOF)
	if !ctl.closed || r.controlCause() == nil {
		t.Fatalf("control channel closed %v, cause %v: want it ended", ctl.closed, r.controlCause())
	}
	if !strings.Contains(logs.String(), "control channel ended") {
		t.Fatalf("log lacks the end of the control channel:\n%s", logs.String())
	}

	ctl2 := &ctlConn{}
	r2, _ := logReceiver(t)
	r2.ctl = ctl2
	st2 := &vmState{slot: "work", copy: newMapping()}
	sock2 := newSocket(r2, st2, 1, 4, &failConn{})
	st2.sock = sock2
	sock2.close()
	sock2.ended(egressmsg.CheckPeerClosed, io.EOF)
	if n := len(ctl2.messages(t)); n != 0 {
		t.Fatalf("a socket that closed already sent %d notices", n)
	}
}

// TestEndedUnsentEndsControl checks that a HandoffSocketEnded that
// can't be sent ends the control channel, after the end closed the
// socket it covers (S07-20-handoff-sockets, "`wb-proxyd`'s end";
// S07-21-vm-end, "The end exchange").
func TestEndedUnsentEndsControl(t *testing.T) {
	r, _ := logReceiver(t)
	ctl := &ctlConn{err: syscall.ENOBUFS}
	r.ctl = ctl
	conn := &failConn{}
	st := r.vm("work")
	st.sock = newSocket(r, st, 2, 5, conn)
	r.endSockets(&egressv1.HandoffSocketEnd{Vm: "work", Generation: 2, Number: 5, Stop: true})
	if !conn.closed || st.sock != nil {
		t.Fatal("the end didn't close the socket it covers")
	}
	if !ctl.closed || r.controlCause() == nil {
		t.Fatalf("control channel closed %v, cause %v: want it ended", ctl.closed, r.controlCause())
	}
}

// TestNewReceiverConfig refuses a config without a handler, without a
// wildcard recorder, or with a cap below one.
func TestNewReceiverConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{"no handler", Config{Wildcard: nopWildcard{}}},
		{"no wildcard recorder", Config{Handler: nopHandler{}}},
		{"a stream cap below 0", Config{Handler: nopHandler{}, Wildcard: nopWildcard{}, Caps: Caps{Streams: -1, Pending: 1}}},
		{"a pending cap below 0", Config{Handler: nopHandler{}, Wildcard: nopWildcard{}, Caps: Caps{Streams: 1, Pending: -1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewReceiver(tc.cfg); err == nil {
				t.Fatal("NewReceiver accepted the config")
			}
		})
	}
}

// recordSender keeps the records it was sent.
type recordSender struct{ records [][]byte }

func (s *recordSender) Send(b []byte, fd syscall.Conn) error {
	if fd != nil {
		return errors.New("a descriptor")
	}
	s.records = append(s.records, b)
	return nil
}

// TestAccountingChannel sends a wildcard name, which wb-hostd's decoder
// takes from wb-proxyd.
func TestAccountingChannel(t *testing.T) {
	s := &recordSender{}
	if err := (AccountingChannel{Ch: s}).RecordWildcardName(t.Context(), "work", mustName(t, "x.wild.example.com")); err != nil {
		t.Fatal(err)
	}
	if len(s.records) != 1 {
		t.Fatalf("%d records sent", len(s.records))
	}
	rec, ref := egressmsg.DecodeAccountingRecord(s.records[0], false, egressmsg.SenderProxyd)
	if ref != nil || rec.Kind != egressmsg.KindProxydWildcardName || rec.VM != "work" || rec.Name.String() != "x.wild.example.com" {
		t.Fatalf("record = %+v, %v", rec, ref)
	}
}
