package egress

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// DrainMax is the most records a reader reads once its sender is gone
// (SenderGone). fdchan sizes a channel's receive buffer for 16 records
// of egressmsg.MaxRecord bytes and their slack, 81,920 bytes, and each
// queued datagram takes at least one byte of it. So DrainMax is more
// than an exited sender can have left, and it bounds a drain that
// whoever holds a copy of the sender's end keeps filling.
const DrainMax = 1 << 17

// Reader reads one sender's accounting channel into a State.
type Reader struct {
	s    *State
	conn AccountingConn
	src  Source
	end  Ender
	own  string
	read uint64
	done chan struct{}
	// gone is closed once the sender exited, see SenderGone. goneMu
	// orders it against the reader's own deadlines, so none of them
	// replaces the one SenderGone sets.
	gone   chan struct{}
	goneMu sync.Mutex
	// drainedN is the records the drain read. The loop's own.
	drainedN int
}

// Read sends wb-hostd's version record on conn, the accounting channel
// of src, and reads it until the sender closes it, a record ends the
// sender through end, or SenderGone says the sender exited. own is
// wb-hostd's build version.
//
// wb-hostd reads what is left in the channel after the sender exits,
// before it starts a new one (S04-08-records-and-bounds, "Accounting
// records"): call SenderGone, then wait for Done.
func (s *State) Read(conn AccountingConn, src Source, end Ender, own string) *Reader {
	r := &Reader{
		s: s, conn: conn, src: src, end: end, own: own,
		done: make(chan struct{}), gone: make(chan struct{}),
	}
	go r.loop()
	return r
}

// Done is closed once the reader stops.
func (r *Reader) Done() <-chan struct{} { return r.done }

// SenderGone tells the reader that its sender has exited. The reader
// reads what is queued, at most DrainMax records, and stops. So a
// caller that waits for Done doesn't wait for every copy of the
// sender's end to close: a copy the sender sent as SCM_RIGHTS, unread
// in another socket, keeps the channel connected after the exit
// (S04-08-records-and-bounds, "Accounting records";
// SEC13-bounded-resources).
func (r *Reader) SenderGone() {
	r.goneMu.Lock()
	defer r.goneMu.Unlock()
	if r.isGone() {
		return
	}
	close(r.gone)
	// Wake a Recv that waits. An error is a closed channel, whose Recv
	// returns at once.
	_ = r.conn.SetReadDeadline(time.Now())
}

func (r *Reader) isGone() bool {
	select {
	case <-r.gone:
		return true
	default:
		return false
	}
}

// setReadDeadline sets the channel's read deadline to t, or to now once
// the sender is gone.
func (r *Reader) setReadDeadline(t time.Time) error {
	r.goneMu.Lock()
	defer r.goneMu.Unlock()
	if r.isGone() {
		t = time.Now()
	}
	return r.conn.SetReadDeadline(t)
}

func (r *Reader) loop() {
	defer close(r.done)
	defer func() { _ = r.conn.Close() }()
	if !r.versions() {
		return
	}
	for {
		if r.isGone() {
			r.drain()
			return
		}
		m, err := r.conn.Recv()
		if errors.Is(err, os.ErrDeadlineExceeded) && r.isGone() {
			r.drain()
			return
		}
		if err != nil {
			r.failed(err)
			return
		}
		if !r.take(m) {
			return
		}
	}
}

// take applies one record, and reports whether the reader reads on: a
// refused record ends the sender.
func (r *Reader) take(m *fdchan.Message) bool {
	ref := r.s.Record(r.src, m.Record, m.File != nil)
	_ = m.Close()
	if ref != nil {
		r.refused(ref)
		return false
	}
	r.read++
	return true
}

// drain reads what a gone sender left, until the channel is empty, a
// record ends the sender, or DrainMax records are read. It applies each
// record as the loop does, so the records it reads are accounted, and
// logs where it stopped with RuleSenderGone. The channel closes after
// it, so a write after the drain fails, and records past DrainMax are
// left unread.
func (r *Reader) drain() {
	for ; r.drainedN < DrainMax; r.drainedN++ {
		m, err := r.conn.TryRecv()
		if errors.Is(err, fdchan.ErrNoMessage) {
			r.drained(slog.LevelInfo, "accounting channel drained, its sender is gone", "stop")
			return
		}
		if err != nil {
			r.failed(err)
			return
		}
		if !r.take(m) {
			return
		}
	}
	r.drained(slog.LevelWarn, "accounting channel drained up to its bound, the rest left unread", "refuse")
}

// drained logs a stop of the read with RuleSenderGone: the drain's, or
// the sender's close of its end.
func (r *Reader) drained(level slog.Level, msg, decision string) {
	r.s.log.LogAttrs(context.Background(), level, msg,
		slog.String("rule", RuleSenderGone), slog.String("decision", decision),
		slog.String("sender", r.src.String()), slog.String("vm", r.src.VM),
		slog.Int("drained", r.drainedN), slog.Uint64("records", r.read), slog.Int("bound", DrainMax))
}

// versions sends wb-hostd's version record and checks that the sender's
// is the first record, within hostversion.Timeout (S04-architecture,
// "The version record"). hostversion logs its own refusals.
func (r *Reader) versions() bool {
	if err := r.conn.Send(hostversion.Record(r.own), nil); err != nil {
		r.endSender(RuleAccountingFailed, "send-version", err.Error())
		return false
	}
	if err := r.setReadDeadline(time.Now().Add(hostversion.Timeout)); err != nil {
		r.endSender(RuleAccountingFailed, "deadline", err.Error())
		return false
	}
	m, err := r.recvVersion()
	if errors.Is(err, fdchan.ErrNoMessage) {
		r.drained(slog.LevelInfo, "accounting channel drained, its sender is gone", "stop")
		return false
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		ref := hostversion.RecordTimeout(r.s.log, r.own, err)
		r.endSender(hostversion.RuleTimeout, "version-record", ref.Error())
		return false
	}
	if err != nil {
		r.failed(err)
		return false
	}
	hasFD := m.File != nil
	_ = m.Close()
	if hasFD {
		r.endSender(RuleRecordMalformed, CheckDescriptor, "the version record carries a descriptor")
		return false
	}
	if _, err := hostversion.CheckRecord(r.s.log, r.own, m.Record); err != nil {
		rule := hostversion.RuleMalformed
		if hr, ok := errors.AsType[*hostversion.Refusal](err); ok {
			rule = hr.Rule
		}
		r.endSender(rule, "version-record", err.Error())
		return false
	}
	if err := r.setReadDeadline(time.Time{}); err != nil {
		r.endSender(RuleAccountingFailed, "deadline", err.Error())
		return false
	}
	return true
}

// recvVersion receives the sender's first record. Once the sender is
// gone, it takes one that is queued without waiting, and returns
// fdchan.ErrNoMessage when none is.
func (r *Reader) recvVersion() (*fdchan.Message, error) {
	m, err := r.conn.Recv()
	if !errors.Is(err, os.ErrDeadlineExceeded) || !r.isGone() {
		return m, err
	}
	return r.conn.TryRecv()
}

// failed handles an error of Recv: the sender's exit, or a refusal of
// the channel, such as an oversized record or one received with
// MSG_TRUNC, which ends the sender (S04-08-records-and-bounds).
func (r *Reader) failed(err error) {
	if ref, ok := errors.AsType[*fdchan.Refusal](err); ok {
		r.endSender(RuleRecordMalformed, string(ref.Rule), err.Error())
		return
	}
	if errors.Is(err, io.EOF) {
		r.drained(slog.LevelInfo, "accounting channel closed by its sender", "stop")
		return
	}
	r.endSender(RuleAccountingFailed, "recv", err.Error())
}

// refused logs a refused record and ends its sender. A refused mapping
// entry's log record is rate-limited (S04-08-records-and-bounds,
// "Mapping entries are checked"). The sender is ended either way.
func (r *Reader) refused(ref *Refused) {
	log := r.s.log
	if ref.Rule == RuleEntryInvalid {
		log = r.s.rate
	}
	r.logEnd(log, ref.Rule, ref.Check, ref.Reason, slog.String("kind", ref.Kind.String()))
	r.end.End(ref.Rule)
}

func (r *Reader) endSender(rule, check, reason string) {
	r.logEnd(r.s.log, rule, check, reason)
	r.end.End(rule)
}

func (r *Reader) logEnd(log *slog.Logger, rule, check, reason string, extra ...slog.Attr) {
	attrs := append([]slog.Attr{
		slog.String("rule", rule), slog.String("decision", "end-sender"), slog.String("check", check),
		slog.String("sender", r.src.String()), slog.String("vm", r.src.VM),
		slog.Uint64("after_records", r.read), slog.String("reason", reason),
	}, extra...)
	log.LogAttrs(context.Background(), slog.LevelError, "accounting sender ended", attrs...)
}
