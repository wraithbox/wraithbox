package handoff

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// wildcardWrites bounds the ProxydWildcardName writes of one report. A
// report writes its name again when a new active period started during
// the write, and is refused with wildcard-budget when a period start
// crossed each of these writes (S07-06-name-mapping, "Wildcard budget,
// second layer").
const wildcardWrites = 3

// logCut is how many bytes of a name from wb-netd a log record holds,
// the longest name of the name form (S07-03-dns, "Name form").
const logCut = 253

// socket is one hand-off socket of a VM and generation. One goroutine
// reads it and another decides its messages in the order they were read
// (S07-05-stream-hand-off, "Message form"). Between them a queue of
// Caps.Pending messages bounds what is read and not yet decided
// ("Caps"). Each socket has its own goroutines, so one VM's flood
// doesn't hold up another VM's streams.
type socket struct {
	r   *Receiver
	vm  *vmState
	gen uint64
	// number is the socket number wb-hostd gave it
	// (S07-20-handoff-sockets, "Identity").
	number uint64
	ch     Conn

	queue      chan item
	done       chan struct{}
	readerDone chan struct{}

	// closed and streams are guarded by the receiver's lock.
	closed  bool
	streams map[*Stream]struct{}
}

// item is one result of a read: a message or the error that ended the
// reads.
type item struct {
	msg *fdchan.Message
	err error
}

func newSocket(r *Receiver, st *vmState, gen, number uint64, ch Conn) *socket {
	return &socket{
		r: r, vm: st, gen: gen, number: number, ch: ch,
		queue:      make(chan item, r.cfg.Caps.Pending),
		done:       make(chan struct{}),
		readerDone: make(chan struct{}),
		streams:    map[*Stream]struct{}{},
	}
}

// run starts the socket's reader and decider. It counts them under the
// receiver's lock, so Close can't wait on the group while they are
// added, and it starts nothing on a socket or receiver that already
// closed. It returns false then.
func (s *socket) run() bool {
	s.r.mu.Lock()
	if s.r.closed || s.closed {
		s.r.mu.Unlock()
		return false
	}
	s.r.wg.Add(2)
	s.r.mu.Unlock()
	go s.read()
	go s.decide()
	return true
}

// read reads messages into the queue until a read fails or the socket
// closes. A full queue stops it, so further messages wait in the
// kernel's buffer and wb-netd's sends fail (S07-05-stream-hand-off,
// "Caps" and "Transport"; SEC13-bounded-resources).
func (s *socket) read() {
	defer s.r.wg.Done()
	defer close(s.readerDone)
	var dropped *fdchan.Refusal
	for {
		m, err := s.ch.Recv()
		if ref := s.droppedMessage(err, dropped); ref != nil {
			dropped = ref
			continue
		}
		select {
		case s.queue <- item{msg: m, err: err}:
		case <-s.done:
			if m != nil {
				_ = m.Close()
			}
			return
		}
		if err != nil {
			return
		}
	}
}

// decide decides the queued messages in order. The first must be
// wb-netd's version record.
func (s *socket) decide() {
	defer s.r.wg.Done()
	first := true
	for {
		it, ok := s.next()
		if !ok {
			break
		}
		if !s.handle(it, first) {
			// handle closed the socket and reported it.
			break
		}
		first = false
	}
	<-s.readerDone
	s.drain()
}

// next returns the next queued item, or false once the socket closed.
func (s *socket) next() (item, bool) {
	select {
	case <-s.done:
		return item{}, false
	case it := <-s.queue:
		return it, true
	}
}

// drain closes the descriptors of the messages left in the queue.
func (s *socket) drain() {
	for {
		select {
		case it := <-s.queue:
			if it.msg != nil {
				_ = it.msg.Close()
			}
		default:
			return
		}
	}
}

// droppedMessage returns the refusal when err is fdchan dropping one
// message because the descriptor table was full, and nil otherwise. fdchan closed what arrived
// with it, and it says nothing of wb-netd, so the socket carries on.
// When fdchan couldn't drop the message it ended the channel, and
// every later Recv returns the same refusal again. A refusal that comes
// twice is that end, and so is one after the socket closed: the read
// then ends, so the reader never spins.
func (s *socket) droppedMessage(err error, prev *fdchan.Refusal) *fdchan.Refusal {
	ref, ok := errors.AsType[*fdchan.Refusal](err)
	if !ok || ref.Rule != fdchan.RuleFDTableFull || ref == prev {
		return nil
	}
	select {
	case <-s.done:
		return nil
	default:
	}
	s.r.log.LogAttrs(context.Background(), slog.LevelWarn, "hand-off message dropped",
		slog.String("rule", string(ref.Rule)), slog.String("vm", s.vm.slot), slog.Uint64("generation", s.gen))
	return ref
}

// handle decides one item, and returns false when it closed the socket.
func (s *socket) handle(it item, first bool) bool {
	if it.err != nil {
		return s.readFailed(it.err)
	}
	m := it.msg
	if first {
		return s.versionRecord(m)
	}
	msg, ref := egressmsg.DecodeNetdMessage(m.Record, m.File != nil)
	if ref != nil {
		_ = m.Close()
		s.malformed(ref.Check, ref.Check, refusalAttrs(ref)...)
		return false
	}
	switch msg.Kind {
	case egressmsg.KindNameReport:
		s.report(msg.Name, msg.Addr)
	case egressmsg.KindRelease:
		s.release(msg.Addr)
	case egressmsg.KindStream:
		s.stream(msg, m.File)
	}
	return true
}

// readFailed closes the socket for the error that ended the reads, and
// reports it with the rule and check of S07-20-handoff-sockets,
// "Closing a socket". Control data that was cut is control-cut, and end
// of file is peer-closed, both charged to wb-netd. Another fdchan
// refusal is a malformed message (S07-05-stream-hand-off, "Message
// form"), except a full descriptor table, which is this process's: one
// that ends the reads is receive-failed, as is any other error. It
// returns false.
func (s *socket) readFailed(err error) bool {
	ref, isRefusal := errors.AsType[*fdchan.Refusal](err)
	switch {
	case isRefusal && ref.Rule == fdchan.RuleControlTruncated:
		s.ended(egressmsg.CheckControlCut, err)
	case isRefusal && ref.Rule != fdchan.RuleFDTableFull:
		s.malformed(egressmsg.CheckMessageForm, egressmsg.CheckMessageForm, slog.String("fdchan_rule", string(ref.Rule)))
	case isEOF(err):
		s.ended(egressmsg.CheckPeerClosed, err)
	default:
		s.ended(egressmsg.CheckReceiveFailed, err)
	}
	return false
}

// ended closes the socket with handoff-socket-ended and check, logs it
// with the error, and reports it to wb-hostd.
func (s *socket) ended(check egressmsg.Check, err error) {
	s.closeReported(closing{rule: RuleHandoffSocketEnded, check: check, reported: check},
		slog.String("error", err.Error()))
}

func isEOF(err error) bool { return errors.Is(err, io.EOF) }

// versionRecord checks that the first record is wb-netd's version
// record of this build, with no descriptor. A refusal is malformed,
// reported to wb-hostd as message-form.
func (s *socket) versionRecord(m *fdchan.Message) bool {
	if m.File != nil {
		_ = m.Close()
		s.malformed(CheckVersion, egressmsg.CheckMessageForm, slog.String("reason", "the version record carries a descriptor"))
		return false
	}
	if _, err := hostversion.CheckRecord(s.r.cfg.Log, s.r.cfg.Version, m.Record); err != nil {
		s.malformed(CheckVersion, egressmsg.CheckMessageForm, slog.String("reason", err.Error()))
		return false
	}
	return true
}

// malformed closes the socket for a malformed message from wb-netd,
// logged with name-report-malformed and the check, and reported to
// wb-hostd with the check HandoffSocketClosed takes
// (S07-06-name-mapping, "Malformed reports").
func (s *socket) malformed(check, reported egressmsg.Check, attrs ...slog.Attr) {
	if !closedCheck(reported) {
		reported = egressmsg.CheckMessageForm
	}
	s.closeReported(closing{rule: RuleNameReportMalformed, check: check, reported: reported}, attrs...)
}

// closing is why closeReported closes a socket.
type closing struct {
	rule string
	// check is the check logged and given to the audit hook, and
	// reported the one HandoffSocketClosed names.
	check, reported egressmsg.Check
}

// closeReported closes the socket and every stream that came on it, logs
// the rule and check, and sends wb-hostd one HandoffSocketClosed that
// names the VM, generation and number with the rule and the reported
// check (S07-20-handoff-sockets, "Closing a socket"). A socket that
// closed already, because it was replaced, a HandoffSocketEnd covered
// it or the receiver closed, sends no notice. A HandoffSocketClosed
// that can't be sent ends the control channel, so no socket wb-proxyd
// closed goes unreported (S07-20-handoff-sockets, "`wb-proxyd`'s end").
func (s *socket) closeReported(c closing, attrs ...slog.Attr) {
	s.r.mu.Lock()
	finish := s.markClosed()
	s.r.mu.Unlock()
	if finish == nil {
		return
	}
	finish()
	s.r.decided("hand-off socket closed", "close",
		Event{VM: s.vm.slot, Generation: s.gen, Rule: c.rule, Check: c.check},
		append(attrs, slog.Uint64("number", s.number), slog.String("reported_check", string(c.reported)))...)
	err := s.r.sendHostd(&egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_HandoffSocketClosed{
		HandoffSocketClosed: &egressv1.HandoffSocketClosed{
			Vm: s.vm.slot, Generation: s.gen, Number: s.number, Rule: c.rule, Check: string(c.reported),
		},
	}})
	if err != nil {
		s.r.endControl(fmt.Errorf("handoff: HandoffSocketClosed for %s, generation %d, number %d not sent: %w",
			s.vm.slot, s.gen, s.number, err))
	}
}

// closedCheck reports whether a HandoffSocketClosed may name c.
func closedCheck(c egressmsg.Check) bool {
	return c == egressmsg.CheckMessageForm || c == egressmsg.CheckNameForm || c == egressmsg.CheckSyntheticRange
}

// report decides a name report (S07-06-name-mapping, "Name reports").
// A name that adds to the second wildcard count goes through
// writeWildcardName first.
func (s *socket) report(name dnsname.Name, addr netip.Addr) {
	o := s.decideReport(name, addr, nil)
	if o.live && o.action == reportAddWildcard {
		o = s.writeWildcardName(name, addr, o)
	}
	if !o.live {
		return
	}
	if o.check != "" {
		attrs := []slog.Attr{slog.String("name", guesttext.LogField(name.String(), logCut)), slog.String("address", addr.String())}
		if o.reason != "" {
			attrs = append(attrs, slog.String("reason", o.reason))
		}
		s.r.refused(Event{VM: s.vm.slot, Generation: s.gen, Rule: RuleNameReportRefused, Check: o.check}, attrs...)
	}
	for _, st := range o.conflicted {
		if st.Reset() {
			s.r.refused(Event{VM: s.vm.slot, Generation: s.gen, Rule: RuleAddressConflict, Check: CheckAddressConflict},
				streamAttrs(st)...)
		}
	}
}

// writeWildcardName writes a name that adds to the second wildcard
// count to wb-hostd, outside the lock, and then decides the report
// again: the policy or the copy may have changed during the write
// (S07-06-name-mapping, "Wildcard budget, second layer"). So may the
// VM's active period. wb-hostd may then have counted the name in the
// period that ended, whose set it cleared, so the name is written again
// before it is counted in the new period. wb-hostd's set for a period
// thus holds every name wb-proxyd counts in it, and a ProxydStart after
// a wb-proxyd restart seeds a count no lower than wb-proxyd's. When a
// period start crossed each of wildcardWrites writes, the report is
// refused with wildcard-budget.
func (s *socket) writeWildcardName(name dnsname.Name, addr netip.Addr, o reportOutcome) reportOutcome {
	for writes := range wildcardWrites {
		if writes > 0 {
			s.r.log.LogAttrs(context.Background(), slog.LevelInfo, "wildcard name written again after a new active period",
				slog.String("rule", RuleWildcardNameRewritten), slog.String("decision", "rewrite"),
				slog.String("vm", s.vm.slot), slog.Uint64("generation", s.gen),
				slog.String("name", guesttext.LogField(name.String(), logCut)), slog.Int("write", writes+1))
		}
		period := o.period
		if check := s.writeWildcard(name); check != "" {
			return reportOutcome{action: reportRefuse, check: check, live: true}
		}
		o = s.decideReport(name, addr, &period)
		if !o.live || o.action != reportAddWildcard || o.applied {
			return o
		}
	}
	return reportOutcome{
		action: reportRefuse, check: CheckWildcardBudget, live: true,
		reason: "a new active period started during each wildcard name write",
	}
}

// reportOutcome is what decideReport did.
type reportOutcome struct {
	action reportAction
	check  egressmsg.Check
	// conflicted are the open streams to an address a conflict removed.
	conflicted []*Stream
	// live is false when the socket had closed, and the report was
	// dropped unread.
	live bool
	// period is the VM's period when decideReport ran.
	period uint64
	// applied is true for a reportAddWildcard that decideReport counted
	// and added.
	applied bool
	// reason says why a refusal that writeWildcardName made refused.
	reason string
}

// decideReport decides a report under the lock and applies it. A name
// that adds to the wildcard count is applied only when written holds
// the VM's period, the one the ProxydWildcardName write began in. A nil
// written means no write yet. A write that a period start crossed leaves
// the name unapplied, and the caller writes it again.
func (s *socket) decideReport(name dnsname.Name, addr netip.Addr, written *uint64) reportOutcome {
	s.r.mu.Lock()
	defer s.r.mu.Unlock()
	if s.closed {
		return reportOutcome{}
	}
	a, check := s.vm.copy.decideReport(s.vm.policy, name, addr)
	o := reportOutcome{action: a, check: check, live: true, period: s.vm.period}
	switch a {
	case reportAddWildcard:
		if written != nil && *written == s.vm.period {
			s.vm.copy.apply(a, name, addr)
			o.applied = true
		}
	case reportConflict:
		s.vm.copy.apply(a, name, addr)
		for st := range s.streams {
			if st.Addr == addr {
				o.conflicted = append(o.conflicted, st)
			}
		}
	case reportAdd, reportRepeat, reportRefuse:
		s.vm.copy.apply(a, name, addr)
	}
	return o
}

// writeWildcard writes the ProxydWildcardName record. A write that fails
// or takes longer than WildcardWriteTimeout fails the report with
// wildcard-budget (S07-06-name-mapping, "Wildcard budget, second
// layer").
func (s *socket) writeWildcard(name dnsname.Name) egressmsg.Check {
	ctx, cancel := context.WithTimeout(context.Background(), WildcardWriteTimeout)
	defer cancel()
	began := time.Now()
	err := s.r.cfg.Wildcard.RecordWildcardName(ctx, s.vm.slot, name)
	took := time.Since(began)
	if err == nil && took <= WildcardWriteTimeout {
		return ""
	}
	reason := "the write took longer than the timeout"
	if err != nil {
		reason = err.Error()
	}
	s.r.log.LogAttrs(context.Background(), slog.LevelWarn, "wildcard name write failed",
		slog.String("rule", RuleNameReportRefused), slog.String("check", string(CheckWildcardBudget)),
		slog.String("vm", s.vm.slot), slog.Duration("took", took), slog.String("reason", reason))
	return CheckWildcardBudget
}

// release removes an entry (S07-06-name-mapping, "Releases"). Open
// streams to the address keep the name they got. A release for an
// address the copy doesn't hold is logged and ignored.
func (s *socket) release(addr netip.Addr) {
	s.r.mu.Lock()
	if s.closed {
		s.r.mu.Unlock()
		return
	}
	held := s.vm.copy.release(addr)
	s.r.mu.Unlock()
	if !held {
		s.r.log.LogAttrs(context.Background(), slog.LevelInfo, "release ignored",
			slog.String("rule", RuleReleaseUnheld), slog.String("decision", "ignore"),
			slog.String("vm", s.vm.slot), slog.Uint64("generation", s.gen), slog.String("address", addr.String()))
	}
}

// stream checks a stream (S07-05-stream-hand-off, "Streams";
// SEC08-proj-isolation, SEC05-default-deny). Its VM is the socket's and
// its name the copy's. One that passes goes to the handler. One that
// doesn't is reset before anything resolves its name, connects upstream
// or fetches a binding.
func (s *socket) stream(msg egressmsg.NetdMessage, f *os.File) {
	conn, isStream := streamConn(f)
	s.r.mu.Lock()
	if s.closed {
		s.r.mu.Unlock()
		closeEither(conn, f)
		return
	}
	name, check := decideStream(s.vm.copy, s.vm.policy, msg, streamFacts{
		socketType: isStream, generation: s.gen, open: len(s.streams), maxStreams: s.r.cfg.Caps.Streams,
		held: s.vm.held,
	})
	if check != "" {
		s.r.mu.Unlock()
		s.r.refused(Event{VM: s.vm.slot, Generation: s.gen, Rule: RuleStreamHandoffRefused, Check: check},
			slog.Uint64("stream_id", msg.StreamID), slog.Uint64("stream_generation", msg.Generation),
			slog.String("address", msg.Addr.String()), slog.Int("port", int(msg.Port)))
		// Resets: the StreamReset goes before the descriptor closes.
		s.sendReset(msg.StreamID)
		closeEither(conn, f)
		return
	}
	st := &Stream{
		VM: s.vm.slot, Generation: s.gen, ID: msg.StreamID,
		Name: name, Addr: msg.Addr, Port: msg.Port, sock: s,
		policy: s.vm.policy,
	}
	bound := s.r.cfg.streamWriteTimeout
	// A read's end tells a close of wb-netd's end from its half-close
	// (S07-20-handoff-sockets, "Stream bounds"), and WaitPeerClosed sees
	// a close that comes while no read runs.
	st.watched = WatchHangUp(conn)
	st.Conn = BoundWrites(st.watched, bound, func() { st.writeTimedOut(bound) })
	s.streams[st] = struct{}{}
	s.r.mu.Unlock()
	s.r.cfg.Handler.HandleStream(st)
}

// streamConn returns the descriptor as a connection when it is an
// AF_UNIX SOCK_STREAM socket, and then closes f. Otherwise it returns
// false and leaves f open.
func streamConn(f *os.File) (net.Conn, bool) {
	family, sockType, err := fdchan.SocketType(f)
	if err != nil || family != syscall.AF_UNIX || sockType != syscall.SOCK_STREAM {
		return nil, false
	}
	c, err := net.FileConn(f)
	if err != nil {
		return nil, false
	}
	_ = f.Close()
	return c, true
}

// closeEither closes the connection when there is one, and f otherwise.
func closeEither(c net.Conn, f *os.File) {
	if c != nil {
		_ = c.Close()
		return
	}
	_ = f.Close()
}

// sendReset sends a StreamReset in one attempt. When it fails the
// hand-off socket closes, which wb-netd reads as a reset of every
// stream of the VM (S07-05-stream-hand-off, "Resets"), and the close is
// reported as resetUnsent sorts the error.
func (s *socket) sendReset(id uint64) {
	b, err := egressmsg.Marshal(&egressv1.ProxydMessage{Kind: &egressv1.ProxydMessage_StreamReset{
		StreamReset: &egressv1.StreamReset{StreamId: id},
	}})
	if err == nil {
		err = s.ch.Send(b, nil)
	}
	if err == nil {
		return
	}
	s.closeReported(resetUnsent(err), slog.Uint64("stream_id", id), slog.String("error", err.Error()))
}

// resetUnsent sorts the error of a StreamReset that couldn't be sent
// into a rule and check of S07-20-handoff-sockets, "Closing a socket".
// ENOBUFS and EAGAIN are buffer-full and a passed write deadline is
// deadline. EBADF, ENOMEM, ENOTSOCK and EFAULT are faults of wb-proxyd
// or the host: handoff-socket-ended with send-failed, charged to
// wb-proxyd. Any other error is handoff-socket-ended with peer-closed,
// charged to wb-netd, because wb-netd controls its end of the socket and
// can cause errors no list names, such as EINVAL after it shuts down
// its read side or EDESTADDRREQ after it closes (S07-20-handoff-sockets,
// "Who a failure is charged to"). Only the named faults of wb-proxyd
// charge wb-proxyd, so a compromised wb-netd can't end the wb-proxyd
// every VM shares (SEC08-proj-isolation).
func resetUnsent(err error) closing {
	rule, check := RuleHandoffSocketEnded, egressmsg.CheckPeerClosed
	switch {
	case errors.Is(err, syscall.ENOBUFS), errors.Is(err, syscall.EAGAIN):
		rule, check = RuleStreamResetUnsent, egressmsg.CheckBufferFull
	case errors.Is(err, os.ErrDeadlineExceeded):
		rule, check = RuleStreamResetUnsent, egressmsg.CheckDeadline
	case errors.Is(err, syscall.EBADF), errors.Is(err, syscall.ENOMEM), errors.Is(err, syscall.ENOTSOCK),
		errors.Is(err, syscall.EFAULT):
		check = egressmsg.CheckSendFailed
	}
	return closing{rule: rule, check: check, reported: check}
}

// openStreams returns the streams open from the socket. The caller
// holds the lock.
func (s *socket) openStreams() []*Stream {
	out := make([]*Stream, 0, len(s.streams))
	for st := range s.streams {
		out = append(out, st)
	}
	return out
}

// remove takes an ended stream out of the socket's count.
func (s *socket) remove(st *Stream) {
	s.r.mu.Lock()
	delete(s.streams, st)
	s.r.mu.Unlock()
}

// close closes the socket and every stream that came on it
// (S07-05-stream-hand-off, "One hand-off socket per VM"), with no
// notice to wb-hostd. It is safe to call more than once.
func (s *socket) close() {
	s.r.mu.Lock()
	finish := s.markClosed()
	s.r.mu.Unlock()
	if finish != nil {
		finish()
	}
}

// markClosed marks the socket closed, so its decider changes nothing of
// the VM's state from then on, and returns what closes the channel and
// the streams, which the caller runs after it releases the lock. The
// caller holds the lock. When the socket closed already it returns nil,
// so only the call that closed it reports the close.
func (s *socket) markClosed() (finish func()) {
	if s.closed {
		return nil
	}
	s.closed = true
	open := s.openStreams()
	if s.vm.sock == s {
		s.vm.sock = nil
	}
	return func() {
		close(s.done)
		_ = s.ch.Close()
		for _, st := range open {
			st.end(false)
		}
	}
}

// canonicalNames checks names as egressmsg does and returns them.
func canonicalNames(list []string) ([]dnsname.Name, *egressmsg.Refusal) {
	out := make([]dnsname.Name, 0, len(list))
	for _, n := range list {
		name, ref := egressmsg.Name("wildcard_names.names", n)
		if ref != nil {
			return nil, ref
		}
		out = append(out, name)
	}
	return out, nil
}
