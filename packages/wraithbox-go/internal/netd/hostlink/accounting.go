// Package hostlink is wb-netd's side of its two channels to wb-hostd:
// the accounting channel (S04-08-records-and-bounds, "Accounting
// records") and the control channel (control.proto, S04-07-supervision).
package hostlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// ErrChannelEnded is the error of a write after the accounting channel
// ended.
var ErrChannelEnded = errors.New("hostlink: the accounting channel ended")

// Conn is a channel to wb-hostd: an *fdchan.Channel, or a fake in
// tests.
type Conn interface {
	Send(record []byte, fd syscall.Conn) error
	Recv() (*fdchan.Message, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

// versionRecord reads and checks the peer's version record, the first
// record on a channel from wb-hostd, within timeout (S04-architecture,
// "The version record"). The check names what failed. hostversion logs
// its own refusals with their rules.
func versionRecord(conn Conn, log *slog.Logger, own string, timeout time.Duration) (check string, err error) {
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "deadline", err
	}
	m, err := conn.Recv()
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return hostversion.RuleTimeout, hostversion.RecordTimeout(log, own, err)
	case err != nil:
		return "recv", err
	}
	hasFD := m.File != nil
	_ = m.Close()
	if hasFD {
		return "version-record", errors.New("the version record carries a descriptor")
	}
	if _, err := hostversion.CheckRecord(log, own, m.Record); err != nil {
		return "version-record", err
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return "deadline", err
	}
	return "", nil
}

// Accounting writes wb-netd's accounting records to wb-hostd
// (netd.Accounting): a WildcardDebit for each debit, a MappingEntry for
// each new or renewed entry, and a MappingRelease for each release. A
// write is bounded by its caller's context, 100 ms in the pool and the
// DNS server, and one that fails or returns after it failed. Nothing
// rate-limits or drops a record. It is safe for concurrent use.
type Accounting struct {
	conn Conn
	own  string
	rec  *netd.Recorder
	log  *slog.Logger
	now  func() time.Time

	lock  chan struct{} // held across each write, so records keep their order
	ready chan struct{} // closed when wb-hostd's version record passed
	done  chan struct{} // closed when the channel ended

	once sync.Once
	mu   sync.Mutex
	err  error // why the channel ended
}

// AccountingConfig is what an Accounting writer needs.
type AccountingConfig struct {
	// Conn is the accounting channel wb-netd inherited.
	Conn Conn
	// Own is the build version the version record carries.
	Own string
	// Log takes the log records. Nil is slog.Default.
	Log *slog.Logger
	// VersionTimeout bounds the wait for wb-hostd's version record.
	// Zero is hostversion.Timeout.
	VersionTimeout time.Duration
	// Now is the clock writes are timed on (netd.Within). Nil is
	// time.Now. Outside tests it must be time.Now, or a monotonic clock
	// in step with it.
	Now func() time.Time
}

// NewAccounting sends the version record on the channel and starts
// reading wb-hostd's version record from it. Writes wait for that
// record, within their deadline.
func NewAccounting(cfg AccountingConfig) (*Accounting, error) {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	timeout := cfg.VersionTimeout
	if timeout == 0 {
		timeout = hostversion.Timeout
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	a := &Accounting{
		conn: cfg.Conn, own: cfg.Own, log: log, rec: netd.NewRecorder(log, nil), now: now,
		lock: make(chan struct{}, 1), ready: make(chan struct{}), done: make(chan struct{}),
	}
	if err := cfg.Conn.Send(hostversion.Record(cfg.Own), nil); err != nil {
		_ = cfg.Conn.Close()
		return nil, fmt.Errorf("hostlink: send the version record: %w", err)
	}
	go a.read(timeout)
	return a, nil
}

// Recorder returns the writer's recorder, for its counts.
func (a *Accounting) Recorder() *netd.Recorder { return a.rec }

// Entry writes a MappingEntry record.
func (a *Accounting) Entry(ctx context.Context, name dnsname.Name, addr netip.Addr) error {
	wire, ok := egressmsg.AddrToWire(addr)
	if !ok {
		return fmt.Errorf("hostlink: %v isn't an IPv4 address", addr)
	}
	return a.write(ctx, &egressv1.AccountingRecord{Kind: &egressv1.AccountingRecord_MappingEntry{
		MappingEntry: &egressv1.MappingEntry{Name: name.String(), Address: wire},
	}})
}

// Release writes a MappingRelease record.
func (a *Accounting) Release(ctx context.Context, addr netip.Addr) error {
	wire, ok := egressmsg.AddrToWire(addr)
	if !ok {
		return fmt.Errorf("hostlink: %v isn't an IPv4 address", addr)
	}
	return a.write(ctx, &egressv1.AccountingRecord{Kind: &egressv1.AccountingRecord_MappingRelease{
		MappingRelease: &egressv1.MappingRelease{Address: wire},
	}})
}

// Debit writes a WildcardDebit record.
func (a *Accounting) Debit(ctx context.Context, name dnsname.Name) error {
	return a.write(ctx, &egressv1.AccountingRecord{Kind: &egressv1.AccountingRecord_WildcardDebit{
		WildcardDebit: &egressv1.WildcardDebit{Name: name.String()},
	}})
}

// Close closes the channel. Later writes fail.
func (a *Accounting) Close() error {
	a.end(errors.New("closed"))
	return nil
}

// write sends one record under the lock, once wb-hostd's version record
// passed, all within ctx. A write that returns after ctx's deadline
// failed, even when the channel took it.
func (a *Accounting) write(ctx context.Context, m proto.Message) error {
	rec, err := egressmsg.Marshal(m)
	if err != nil {
		return fmt.Errorf("hostlink: %w", err)
	}
	select {
	case a.lock <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("hostlink: wait for the write lock: %w", context.Cause(ctx))
	}
	defer func() { <-a.lock }()
	// A channel that ended fails the write, even when the version record
	// passed: select picks among ready cases at random.
	select {
	case <-a.done:
		return fmt.Errorf("%w: %w", ErrChannelEnded, a.cause())
	default:
	}
	select {
	case <-a.ready:
	case <-a.done:
		return fmt.Errorf("%w: %w", ErrChannelEnded, a.cause())
	case <-ctx.Done():
		return fmt.Errorf("hostlink: wait for wb-hostd's version record: %w", context.Cause(ctx))
	}
	// fdchan's Send ignores ctx, so netd.Within decides whether it
	// returned in time (S04-08-records-and-bounds, "Accounting records").
	if err := netd.Within(ctx, a.now, func(context.Context) error { return a.conn.Send(rec, nil) }); err != nil {
		return fmt.Errorf("hostlink: write: %w", err)
	}
	return nil
}

// read checks wb-hostd's version record, then reads until the channel
// ends. wb-hostd sends nothing after its version record, so a record
// after it, or a message fdchan refused, ends the channel
// (S04-08-records-and-bounds, "Accounting and event channels").
func (a *Accounting) read(timeout time.Duration) {
	if check, err := versionRecord(a.conn, a.log, a.own, timeout); err != nil {
		a.refuse(check, err)
		return
	}
	close(a.ready)
	m, err := a.conn.Recv()
	switch {
	case errors.Is(err, io.EOF):
		a.end(errors.New("wb-hostd closed the accounting channel"))
	case errors.As(err, new(*fdchan.Refusal)):
		// fdchan logged it and closed its descriptors.
		a.refuse("message-form", err)
	case err != nil:
		a.end(fmt.Errorf("read: %w", err))
	default:
		_ = m.Close()
		a.refuse("no-record-expected", fmt.Errorf("a record of %d bytes after the version record", len(m.Record)))
	}
}

// refuse logs what wb-hostd sent that failed check, with the rule
// control-message-refused, and ends the channel. A read error of a
// channel that already ended isn't logged.
func (a *Accounting) refuse(check string, err error) {
	select {
	case <-a.done:
		return
	default:
	}
	a.rec.Note(netd.RuleControlMessageRefused, slog.String("channel", "accounting"),
		slog.String("check", check), slog.String("decision", "end-channel"), slog.String("error", err.Error()))
	a.end(fmt.Errorf("%s: %w", check, err))
}

func (a *Accounting) cause() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

// end closes the channel. Only the first call does anything.
func (a *Accounting) end(why error) {
	a.once.Do(func() {
		a.mu.Lock()
		a.err = why
		a.mu.Unlock()
		close(a.done)
		_ = a.conn.Close()
		a.log.LogAttrs(context.Background(), slog.LevelWarn, "netd accounting channel ended",
			slog.String("reason", why.Error()))
	})
}
