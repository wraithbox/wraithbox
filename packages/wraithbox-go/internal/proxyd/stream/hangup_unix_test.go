//go:build darwin || linux

package stream

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/tlsparse/tlstest"
)

// unixPair returns wb-netd's end and wb-proxyd's end of an AF_UNIX
// SOCK_STREAM socketpair, as wb-netd makes for each stream
// (S07-05-stream-hand-off, "Streams").
func unixPair(t *testing.T) (netdEnd, proxydEnd *net.UnixConn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conns := make([]*net.UnixConn, 2)
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "stream")
		c, err := net.FileConn(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		uc, ok := c.(*net.UnixConn)
		if !ok {
			t.Fatalf("the socket is a %T", c)
		}
		conns[i] = uc
	}
	return conns[0], conns[1]
}

// startUnix serves one stream on a socketpair, read through
// handoff.WatchHangUp as the receiver reads it, with the relay's wait
// for wb-netd's close on it, and returns wb-netd's end.
func (x *harness) startUnix(p *policy.Policy, host string, port uint16) *net.UnixConn {
	x.t.Helper()
	netdEnd, proxydEnd := unixPair(x.t)
	watched := handoff.WatchHangUp(proxydEnd)
	x.watched = watched
	x.startOn(p, host, port, netdEnd, proxydEnd, watched)
	return netdEnd
}

// upstreamClosed reports whether the upstream server's connection c was
// closed by wb-proxyd, not only half-closed: a write to it gets a reset,
// which a later write or read reports. A half-closed connection takes
// the bytes and stays open until waitLong.
func upstreamClosed(c net.Conn) bool {
	for end := time.Now().Add(waitLong); time.Now().Before(end); {
		if _, err := c.Write([]byte("late")); err != nil {
			return true
		}
		_ = c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		_, err := c.Read(make([]byte, 16))
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) && !errors.Is(err, io.EOF) {
			return true
		}
	}
	return false
}

// TestC02NetdClosedRaw is I807: wb-netd closes its end of a raw relay's
// socket outright while upstream sends nothing. The stream closes, with
// stream-peer-closed in the relay's end record, and so does the
// upstream connection, rather than staying open half-closed
// (S07-20-handoff-sockets, "Stream bounds").
func TestC02NetdClosedRaw(t *testing.T) {
	closed := make(chan bool, 1)
	srv := newServer(t, func(s *server, c net.Conn) {
		s.read(c, len("hello"))
		s.readRest(c)
		closed <- upstreamClosed(c)
	})
	x := newHarness(t, srv.addr())
	netdEnd := x.startUnix(testPolicy(t), rawHost, rawPort)
	if _, err := netdEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got := srv.receivedBefore(t, len("hello")); got != "hello" {
		t.Fatalf("server got %q", got)
	}
	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	if how := x.ended(); how != "close" {
		t.Errorf("ended with %q, want close", how)
	}
	<-x.done
	x.wantAllowed(RuleRawAllowed, "end="+handoff.RulePeerClosed, "bytes_up=5", "error=")
	if !<-closed {
		t.Error("the upstream connection stayed open")
	}
}

// TestC02NetdHalfClosedRaw: the guest's FIN, wb-netd's half-close, still
// half-closes upstream and keeps the stream open, so the server's answer
// after it reaches the guest, and the stream closes once both ways are
// done (S07-15-non-http-streams, "Raw TCP entries").
func TestC02NetdHalfClosedRaw(t *testing.T) {
	srv := newServer(t, func(s *server, c net.Conn) {
		s.readRest(c)
		time.Sleep(50 * time.Millisecond)
		_, _ = c.Write([]byte("answer"))
	})
	x := newHarness(t, srv.addr())
	netdEnd := x.startUnix(testPolicy(t), rawHost, rawPort)
	if _, err := netdEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := netdEnd.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	_ = netdEnd.SetReadDeadline(time.Now().Add(waitLong))
	got, err := io.ReadAll(netdEnd)
	if err != nil || string(got) != "answer" {
		t.Errorf("guest got %q, %v", got, err)
	}
	if how := x.ended(); how != "close" {
		t.Errorf("ended with %q, want close", how)
	}
	<-x.done
	x.wantAllowed(RuleRawAllowed, "end=closed")
	if got := srv.received(t); string(got) != "hello" {
		t.Errorf("server got %q", got)
	}
}

// TestC02NetdClosedPass: wb-netd closes its end of a pass relay's socket
// before the ServerHello, while the checked copy waits for the guest's
// next record. The stream and upstream close with stream-peer-closed.
func TestC02NetdClosedPass(t *testing.T) {
	hello := tlstest.Hello{ServerName: passHost}.Records()
	closed := make(chan bool, 1)
	srv := newServer(t, func(s *server, c net.Conn) {
		s.read(c, len(hello))
		s.readRest(c)
		closed <- upstreamClosed(c)
	})
	x := newHarness(t, srv.addr())
	netdEnd := x.startUnix(testPolicy(t), passHost, 443)
	if _, err := netdEnd.Write(hello); err != nil {
		t.Fatal(err)
	}
	if got := srv.receivedBefore(t, len(hello)); got != string(hello) {
		t.Fatalf("server got %x", got)
	}
	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	if how := x.ended(); how != "close" {
		t.Errorf("ended with %q, want close", how)
	}
	<-x.done
	x.wantAllowed(RulePassAllowed, "end="+handoff.RulePeerClosed)
	if !<-closed {
		t.Error("the upstream connection stayed open")
	}
}

// receivedBefore waits until the server read n bytes, and returns them.
func (s *server) receivedBefore(t *testing.T, n int) string {
	t.Helper()
	for end := time.Now().Add(waitLong); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if got := s.got.String(); len(got) >= n {
			return got
		}
	}
	t.Fatalf("the server read %q, want %d bytes", s.got.String(), n)
	return ""
}

// TestC02NetdClosedAfterHalfCloseRaw is I962's first case: wb-netd
// half-closes a raw relay's socket for the guest's FIN, which reaches
// upstream as a half-close, and then closes it while upstream is silent.
// No read of the stream's socket runs then: the relay waits on
// upstream. The relay's wait for wb-netd's close still ends the stream,
// with stream-peer-closed, so its place under the cap is freed, and
// closes upstream (S07-20-handoff-sockets, "Stream bounds";
// SEC13-bounded-resources).
func TestC02NetdClosedAfterHalfCloseRaw(t *testing.T) {
	halfClosed := make(chan struct{})
	probe := make(chan struct{})
	closed := make(chan bool, 1)
	srv := newServer(t, func(s *server, c net.Conn) {
		s.readRest(c)
		close(halfClosed)
		<-probe
		closed <- upstreamClosed(c)
	})
	x := newHarness(t, srv.addr())
	netdEnd := x.startUnix(testPolicy(t), rawHost, rawPort)
	if _, err := netdEnd.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := netdEnd.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-halfClosed:
	case <-time.After(waitLong):
		t.Fatal("the half-close didn't reach upstream")
	}
	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	how := x.ended()
	close(probe)
	if how != "close" {
		t.Errorf("ended with %q, want close", how)
	}
	<-x.done
	x.wantAllowed(RuleRawAllowed, "end="+handoff.RulePeerClosed, "bytes_up=5")
	if !<-closed {
		t.Error("the upstream connection stayed open")
	}
}

// TestC02NetdClosedUpstreamNotReading is I962's second case: the guest
// fills a raw relay toward an upstream that doesn't read, so the relay
// blocks in its write upstream and reads the stream's socket no more,
// and then wb-netd closes the socket. The relay's wait sees the close,
// and the stream and its upstream connection close with
// stream-peer-closed.
func TestC02NetdClosedUpstreamNotReading(t *testing.T) {
	probe := make(chan struct{})
	closed := make(chan bool, 1)
	srv := newServer(t, func(_ *server, c net.Conn) {
		<-probe
		closed <- upstreamClosed(c)
	})
	x := newHarness(t, srv.addr())
	netdEnd := x.startUnix(testPolicy(t), rawHost, rawPort)
	fillUntilStalled(t, netdEnd)
	if err := netdEnd.Close(); err != nil {
		t.Fatal(err)
	}
	how := x.ended()
	close(probe)
	if how != "close" {
		t.Errorf("ended with %q, want close", how)
	}
	<-x.done
	x.wantAllowed(RuleRawAllowed, "end="+handoff.RulePeerClosed)
	if !<-closed {
		t.Error("the upstream connection stayed open")
	}
}

// fillUntilStalled writes to c until a write makes no progress for a
// while: every buffer between c and an upstream that doesn't read is
// full, and the relay's write upstream blocks. A write that fails
// because the relay already ended the stream, as a short write bound
// can on a loaded machine, counts as stalled too: the test then checks
// how the stream ended.
func fillUntilStalled(t *testing.T, c *net.UnixConn) {
	t.Helper()
	chunk := make([]byte, 64<<10)
	for end := time.Now().Add(waitLong); time.Now().Before(end); {
		if err := c.SetWriteDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(chunk); err != nil {
			_ = c.SetWriteDeadline(time.Time{})
			return
		}
	}
	t.Fatal("the writes to the stream's socket never stalled")
}

// TestC02HangUpWaitFailedRaw: a raw relay whose wait for wb-netd's
// close fails, here on a socket WatchHangUp didn't wrap, resets the
// stream rather than closing it as if wb-netd had, and records the
// refusal with stream-hangup-wait-failed (fail closed;
// S07-20-handoff-sockets, "Stream bounds" and "Audit").
func TestC02HangUpWaitFailedRaw(t *testing.T) {
	srv := newServer(t, func(s *server, c net.Conn) { s.readRest(c) })
	x := newHarness(t, srv.addr())
	netdEnd, proxydEnd := unixPair(t)
	x.watched = proxydEnd
	x.startOn(testPolicy(t), rawHost, rawPort, netdEnd, proxydEnd, handoff.WatchHangUp(proxydEnd))
	x.wantRefused("reset", handoff.RuleHangUpWaitFailed, handoff.CheckHangUpWait, "")
}

// TestC02UpstreamNotReadingRaw is I980: the guest fills a raw relay
// toward an upstream that ended its way first and doesn't read, so the
// relay half-closed the stream's socket, its wait for wb-netd's close
// has stopped, and it blocks in its write upstream. Then wb-netd closes
// the socket. The write's bound passes, the stream is reset and gives
// its place back, upstream is closed, and the refusal is logged with
// upstream-write-timeout (S07-20-handoff-sockets, "Stream bounds";
// SEC13-bounded-resources).
func TestC02UpstreamNotReadingRaw(t *testing.T) {
	upstreamNotReading(t, stallCase{host: rawHost, port: rawPort, upstreamEnds: true})
}

// TestC02UpstreamNotReadingNetdOpenRaw: the same with upstream still
// open and wb-netd's end of the socket open. Here the wait still runs,
// but nothing ends the stream but the write's bound.
func TestC02UpstreamNotReadingNetdOpenRaw(t *testing.T) {
	upstreamNotReading(t, stallCase{host: rawHost, port: rawPort})
}

// TestC02UpstreamNotReadingPass: a pass relay past its server's
// ServerHello, whose upstream stops reading while the guest sends, is
// reset with upstream-write-timeout the same way.
func TestC02UpstreamNotReadingPass(t *testing.T) {
	upstreamNotReading(t, stallCase{host: passHost, port: 443, hello: tlstest.Hello{ServerName: passHost}.Records()})
}

// stallCase is one relay that upstreamNotReading stalls.
type stallCase struct {
	host string
	port uint16
	// hello, when set, is a pass relay's ClientHello, which upstream
	// reads and answers with a ServerHello before it stops reading.
	hello []byte
	// upstreamEnds: upstream half-closes first, and wb-netd closes its
	// end once the relay blocks.
	upstreamEnds bool
}

// upstreamNotReading fills a relay toward an upstream that doesn't
// read, and sees the relay reset with upstream-write-timeout once the
// write's bound passes and upstream closed.
func upstreamNotReading(t *testing.T, sc stallCase) {
	t.Helper()
	probe := make(chan struct{})
	closed := make(chan bool, 1)
	srv := newServer(t, func(s *server, c net.Conn) {
		if sc.hello != nil {
			s.read(c, len(sc.hello))
			_, _ = c.Write(serverDone)
		}
		if tcp, ok := c.(*net.TCPConn); ok && sc.upstreamEnds {
			_ = tcp.CloseWrite()
		}
		<-probe
		closed <- upstreamClosed(c)
	})
	x := newHarness(t, srv.addr())
	x.h.relayWriteTimeout = time.Second
	netdEnd := x.startUnix(testPolicy(t), sc.host, sc.port)
	if sc.hello != nil {
		passHandshake(t, netdEnd, sc.hello)
	}
	if sc.upstreamEnds {
		waitHalfClosed(t, netdEnd)
	}
	fillUntilStalled(t, netdEnd)
	if sc.upstreamEnds {
		if err := netdEnd.Close(); err != nil {
			t.Fatal(err)
		}
	}
	x.wantRefused("reset", RuleUpstreamWriteTimeout, handoff.CheckWriteDeadline, "")
	close(probe)
	if logs := x.logs.String(); !strings.Contains(logs, "end="+RuleUpstreamWriteTimeout) {
		t.Errorf("the relay's end record lacks end=%s:\n%s", RuleUpstreamWriteTimeout, logs)
	}
	if !<-closed {
		t.Error("the upstream connection stayed open")
	}
}

// passHandshake sends a pass relay's ClientHello as wb-netd and reads
// the server's ServerHello, after which the relay only copies.
func passHandshake(t *testing.T, c *net.UnixConn, hello []byte) {
	t.Helper()
	if _, err := c.Write(hello); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(waitLong))
	if _, err := io.ReadFull(c, make([]byte, len(serverDone))); err != nil {
		t.Fatalf("reading the ServerHello: %v", err)
	}
	_ = c.SetReadDeadline(time.Time{})
}

// waitHalfClosed reads c, wb-netd's end of a stream's socket, until the
// relay's half-close for upstream's end reaches it.
func waitHalfClosed(t *testing.T, c *net.UnixConn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(waitLong))
	if b, err := io.ReadAll(c); err != nil || len(b) != 0 {
		t.Fatalf("read %q, %v before the half-close", b, err)
	}
	_ = c.SetReadDeadline(time.Time{})
}

// TestDescriptorsPerStream counts the descriptors a raw relay holds
// while it waits: its stream's socket, the wait's duplicate of it and
// its upstream connection, handoff.DescriptorsPerStream
// (S07-20-handoff-sockets, "Who a failure is charged to"). It counts
// only descriptors that refer to those two sockets, so a descriptor the
// runtime or another test opens or closes meanwhile doesn't move the
// count. wb-netd's end and the server's connection are the test's own,
// other sockets in the same process.
func TestDescriptorsPerStream(t *testing.T) {
	relayAddr := make(chan net.Addr, 1)
	srv := newServer(t, func(s *server, c net.Conn) {
		relayAddr <- c.RemoteAddr()
		s.readRest(c)
	})
	x := newHarness(t, srv.addr())
	netdEnd, proxydEnd := unixPair(t)
	watched := handoff.WatchHangUp(proxydEnd)
	x.watched = watched
	x.startOn(testPolicy(t), rawHost, rawPort, netdEnd, proxydEnd, watched)
	stream := socketIdentity(t, proxydEnd)
	if socketIdentity(t, netdEnd) == stream {
		t.Fatal("fstat doesn't tell the two ends of the socketpair apart")
	}
	upstream := (<-relayAddr).String()

	got := 0
	for end := time.Now().Add(waitLong); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if got = streamDescriptors(t, stream, upstream); got == handoff.DescriptorsPerStream {
			break
		}
	}
	time.Sleep(50 * time.Millisecond)
	if got = streamDescriptors(t, stream, upstream); got != handoff.DescriptorsPerStream {
		t.Errorf("%d descriptors refer to the stream's socket and upstream connection, want %d",
			got, handoff.DescriptorsPerStream)
	}
	_ = netdEnd.Close()
	_ = x.ended()
	<-x.done
}

// fileID is what fstat says a descriptor refers to: its device and
// inode, each of the type Stat_t has on this platform.
type fileID struct {
	dev, ino any
}

// socketIdentity returns the socket c refers to.
func socketIdentity(t *testing.T, c syscall.Conn) fileID {
	t.Helper()
	rc, err := c.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var id fileID
	var statErr error
	if err := rc.Control(func(fd uintptr) { id, statErr = fstatID(int(fd)) }); err != nil {
		t.Fatal(err)
	}
	if statErr != nil {
		t.Fatal(statErr)
	}
	return id
}

// fstatID returns the device and inode fd refers to.
func fstatID(fd int) (fileID, error) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return fileID{}, err
	}
	return fileID{dev: st.Dev, ino: st.Ino}, nil
}

// streamDescriptors counts the process's descriptors that refer to the
// socket stream, or to a TCP socket whose own address is upstream. A
// descriptor that closes while it counts isn't counted.
func streamDescriptors(t *testing.T, stream fileID, upstream string) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		fd, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if id, err := fstatID(fd); err == nil && id == stream {
			n++
			continue
		}
		if sa, err := syscall.Getsockname(fd); err == nil && sockaddrString(sa) == upstream {
			n++
		}
	}
	return n
}

// sockaddrString writes an IPv4 or IPv6 socket address as net.Addr's
// String does, and returns "" for any other.
func sockaddrString(sa syscall.Sockaddr) string {
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return net.JoinHostPort(netip.AddrFrom4(a.Addr).String(), strconv.Itoa(a.Port))
	case *syscall.SockaddrInet6:
		return net.JoinHostPort(netip.AddrFrom16(a.Addr).Unmap().String(), strconv.Itoa(a.Port))
	}
	return ""
}
