package handoff

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/policy"
)

// Stream is a stream that passed the checks of S07-05-stream-hand-off,
// "Streams". Its VM and generation are its hand-off socket's, which
// wb-hostd labeled, and its name is the one the copy held for its
// address at hand-off (SEC08-proj-isolation). The fields don't change.
type Stream struct {
	VM         string
	Generation uint64
	// ID is wb-netd's id for the stream, which a StreamReset names.
	ID   uint64
	Name dnsname.Name
	Addr netip.Addr
	Port uint16
	// Conn is the stream's socket, from wb-netd. Each write to it is
	// bounded by StreamWriteTimeout, and a read ends with ErrPeerClosed
	// when wb-netd closed its end outright (S07-20-handoff-sockets,
	// "Stream bounds").
	Conn net.Conn
	// watched is the stream's socket as WatchHangUp returned it, inside
	// Conn, which WaitPeerClosed waits on.
	watched net.Conn
	// waits counts the WaitPeerClosed calls running, which end waits
	// for before the stream leaves its place.
	waits sync.WaitGroup

	sock *socket
	// endMu guards ended's change and closers. It is held only for those
	// steps, never across a write, so an end never waits on a write in
	// progress (S07-20-handoff-sockets, "`wb-proxyd`'s end").
	endMu sync.Mutex
	ended atomic.Bool
	// closers are closed when the stream ends, before done closes:
	// the upstream connection, so a write to it in progress ends at once
	// and none starts after the end.
	closers []io.Closer
	// done is closed when the stream ends. doneOnce makes it, so a
	// Stream built without it works.
	doneOnce sync.Once
	done     chan struct{}

	mu sync.Mutex
	// policy is the effective policy the stream was last checked
	// against: the one at hand-off, then each one a recompute applied.
	policy *policy.Policy
	checks []func(*policy.Policy) egressmsg.Check
}

// Policy returns the effective policy the stream was last checked
// against: the VM's policy at hand-off, or the latest one a recompute
// applied since. The handler reads the stream's protocol and mode from
// it (S07-15-non-http-streams, "One protocol per host and port").
func (s *Stream) Policy() *policy.Policy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.policy
}

// AddCheck registers a check that runs on the stream at each policy
// change, after the name and port check. The check returns "" when the
// new policy still allows the stream, and the check that fails
// otherwise; the stream is then reset with policy-recomputed
// (S07-01-per-vm-policy, "Open streams"). The handler adds one for what
// it learned after hand-off, such as the TLS mode of the host.
//
// AddCheck also runs the check at once against Policy, so a recompute
// applied between the hand-off and the call isn't missed: the policy is
// read under the same lock that registers the check, and a recompute
// sets the policy and copies the checks under that lock too. When the
// check fails, AddCheck itself resets the stream with policy-recomputed
// and logs it, as a recompute does, so no caller can let the stream go
// on (SEC05-default-deny). It returns the check, or "" when it passed.
func (s *Stream) AddCheck(check func(*policy.Policy) egressmsg.Check) egressmsg.Check {
	s.mu.Lock()
	s.checks = append(s.checks, check)
	p := s.policy
	s.mu.Unlock()
	failed := check(p)
	if failed != "" && s.end(true) {
		s.sock.r.refused(Event{VM: s.VM, Generation: s.Generation, Rule: RulePolicyRecomputed, Check: failed},
			streamAttrs(s)...)
	}
	return failed
}

// recheck checks the stream against a new effective policy: its name
// and port, then each registered check. It returns the first check that
// fails, or "".
func (s *Stream) recheck(p *policy.Policy) egressmsg.Check {
	s.mu.Lock()
	s.policy = p
	checks := append([]func(*policy.Policy) egressmsg.Check(nil), s.checks...)
	s.mu.Unlock()
	if check := streamAllowed(p, s.Name, s.Port); check != "" {
		return check
	}
	for _, c := range checks {
		if check := c(p); check != "" {
			return check
		}
	}
	return ""
}

// Reset ends the stream with a reset: it sends a StreamReset, so
// wb-netd resets the guest's connection, and then closes Conn
// (S07-05-stream-hand-off, "Resets"). It reports whether this call
// ended the stream. A later Reset or Close does nothing and returns
// false, so only the caller that ended a stream logs why.
func (s *Stream) Reset() bool { return s.end(true) }

// Close ends the stream: it closes Conn, which wb-netd answers with a
// FIN. It reports whether this call ended the stream, as Reset does.
func (s *Stream) Close() bool { return s.end(false) }

// Done returns a channel that is closed when the stream ends: by its
// handler, a recompute, an address conflict or the socket's end. The
// handler stops its work on the stream then.
func (s *Stream) Done() <-chan struct{} { return s.doneChan() }

func (s *Stream) doneChan() chan struct{} {
	s.doneOnce.Do(func() { s.done = make(chan struct{}) })
	return s.done
}

// WaitPeerClosed blocks until wb-netd closes its end of the stream's
// socket outright, and then returns ErrPeerClosed, or until the stream
// ends, and then returns nil (the package function WaitPeerClosed). A
// failed wait returns ErrHangUpWaitFailed. A relay runs it once, beside
// its two directions, so a close that no read sees still ends the
// stream and frees its place under the cap (S07-20-handoff-sockets,
// "Stream bounds"; SEC13-bounded-resources). The stream's end waits for
// it to return before the stream leaves its place, so the duplicate
// descriptor it holds never outlives the place (DescriptorsPerStream).
// It returns nil at once on a stream that has ended.
func (s *Stream) WaitPeerClosed() error {
	s.endMu.Lock()
	if s.ended.Load() {
		s.endMu.Unlock()
		return nil
	}
	// Add under endMu, before the end is marked, so end's Wait never
	// runs beside an Add.
	s.waits.Add(1)
	s.endMu.Unlock()
	defer s.waits.Done()
	return WaitPeerClosed(s.watched, s.Done())
}

// ErrEnded is SendWhileOpen's error when the stream had ended.
var ErrEnded = errors.New("handoff: the stream has ended")

// CloseOnEnd registers c, the stream's upstream connection, to be
// closed when the stream ends, before Done closes
// (S07-20-handoff-sockets, "Stream bounds": when a stream's socket
// ends, wb-proxyd closes the upstream connection). A write to c in
// progress at the end then fails at once, and a write after it fails
// too, so the end never waits on it. c's Close must not block: register
// the dialed connection, not a TLS connection over it, whose Close
// writes an alert. When the stream has ended already, CloseOnEnd
// closes c at once and returns false. Each call keeps c until the
// stream ends, so a handler registers one connection per stream, not
// one per request.
func (s *Stream) CloseOnEnd(c io.Closer) bool {
	s.endMu.Lock()
	if !s.ended.Load() {
		s.closers = append(s.closers, c)
		s.endMu.Unlock()
		return true
	}
	s.endMu.Unlock()
	_ = c.Close()
	return false
}

// SendWhileOpen runs record and then send when the stream hasn't ended,
// and returns ErrEnded and runs neither when it has. It checks the end
// and runs record in one step under endMu, so an end comes either before
// the check, and nothing is recorded, or after record: an allowed record
// never follows the record of the stream's reset (S07-15-non-http-streams,
// "Logging a reset"). record only logs, with no I/O to a peer, as an end
// waits for it. It must not wait on the event channel or for room in its
// queue either (S07-21-vm-end), and it must not end the stream itself:
// endMu isn't reentrant, so a Reset or Close in it would never return.
// record may be nil.
//
// send runs after that step, with no lock, and writes to a connection
// registered with CloseOnEnd. An end that comes while send runs doesn't
// wait for it (S07-20-handoff-sockets, "`wb-proxyd`'s end"): it closes
// that connection before Done closes, so send's write fails at once and
// no byte goes upstream through send once Done is closed.
func (s *Stream) SendWhileOpen(record func(), send func() error) error {
	s.endMu.Lock()
	if s.ended.Load() {
		s.endMu.Unlock()
		return ErrEnded
	}
	if record != nil {
		record()
	}
	s.endMu.Unlock()
	return send()
}

// end ends the stream once, and reports whether this call did. It
// closes the registered upstream connections before Done closes, and
// sends the StreamReset before Conn closes. It holds endMu only to mark
// the end and take the closers, so it never waits on a write: closing
// a connection ends the write in progress on it with an error at once
// (S07-20-handoff-sockets, "`wb-proxyd`'s end"). After Done closes, it
// waits for a running WaitPeerClosed, which Done ends, and then frees
// the stream's place.
func (s *Stream) end(reset bool) bool {
	s.endMu.Lock()
	did := s.ended.CompareAndSwap(false, true)
	closers := s.closers
	s.closers = nil
	s.endMu.Unlock()
	if !did {
		return false
	}
	for _, c := range closers {
		_ = c.Close()
	}
	close(s.doneChan())
	// A WaitPeerClosed returns once done closes, with no peer's help.
	// Its duplicate of the socket is closed before the place is freed
	// (DescriptorsPerStream; SEC13-bounded-resources).
	s.waits.Wait()
	s.sock.remove(s)
	if reset {
		s.sock.sendReset(s.ID)
	}
	_ = s.Conn.Close()
	return true
}

// writeTimedOut ends the stream on whose socket a write didn't finish
// within the bound, with a reset, and records it with
// stream-write-timeout (S07-20-handoff-sockets, "Stream bounds" and
// "Audit"; SEC13-bounded-resources). The end closes the upstream
// connection. Only the call that ended the stream records it.
func (s *Stream) writeTimedOut(bound time.Duration) {
	if s.end(true) {
		s.sock.r.refused(Event{VM: s.VM, Generation: s.Generation, Rule: RuleStreamWriteTimeout, Check: CheckWriteDeadline},
			append(streamAttrs(s), slog.Duration("bound", bound))...)
	}
}

// streamAttrs are a stream's log attributes. The name is escaped and
// cut, as a guest string.
func streamAttrs(s *Stream) []slog.Attr {
	return []slog.Attr{
		slog.Uint64("stream_id", s.ID),
		slog.String("name", guesttext.LogField(s.Name.String(), logCut)),
		slog.String("address", s.Addr.String()),
		slog.Int("port", int(s.Port)),
	}
}
