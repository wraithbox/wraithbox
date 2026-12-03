package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
)

// errAccountingEnded is the error of a write after the accounting
// channel ended.
var errAccountingEnded = errors.New("wb-proxyd: the accounting channel ended")

// accountingConn is the accounting channel: an *fdchan.Channel, or a
// fake in tests.
type accountingConn interface {
	Send(record []byte, fd syscall.Conn) error
	Recv() (*fdchan.Message, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

// accounting is wb-proxyd's end of its accounting channel to wb-hostd
// (S04-08-records-and-bounds, "Accounting and event channels"). It sends
// wb-proxyd's version record, checks that wb-hostd's arrives within
// hostversion.Timeout, and writes each ProxydWildcardName after it
// (handoff.WildcardRecorder). wb-hostd sends nothing after its version
// record, so anything after it ends the channel, logged with
// control-message-refused, and later writes fail. Its methods are safe
// for concurrent use.
type accounting struct {
	conn accountingConn
	own  string
	log  *slog.Logger

	ready chan struct{} // closed when wb-hostd's version record passed
	done  chan struct{} // closed when the channel ended
	read  sync.WaitGroup

	once sync.Once
	mu   sync.Mutex
	err  error // why the channel ended
}

// newAccounting sends the version record on conn and starts reading
// wb-hostd's, within timeout. It closes conn when the send fails.
func newAccounting(conn accountingConn, own string, log *slog.Logger, timeout time.Duration) (*accounting, error) {
	if err := conn.Send(hostversion.Record(own), nil); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("wb-proxyd: send the accounting channel's version record: %w", err)
	}
	a := &accounting{conn: conn, own: own, log: log, ready: make(chan struct{}), done: make(chan struct{})}
	a.read.Add(1)
	go a.readLoop(timeout)
	return a, nil
}

// RecordWildcardName writes one ProxydWildcardName record once
// wb-hostd's version record passed, in one attempt, all within ctx
// (S07-06-name-mapping, "Wildcard budget, second layer"). The caller
// bounds ctx with handoff.WildcardWriteTimeout.
func (a *accounting) RecordWildcardName(ctx context.Context, vm string, name dnsname.Name) error {
	// A channel that ended fails the write, even when the version record
	// passed: select picks among ready cases at random.
	select {
	case <-a.done:
		return fmt.Errorf("%w: %w", errAccountingEnded, a.cause())
	default:
	}
	select {
	case <-a.ready:
	case <-a.done:
		return fmt.Errorf("%w: %w", errAccountingEnded, a.cause())
	case <-ctx.Done():
		return fmt.Errorf("wb-proxyd: wait for wb-hostd's accounting version record: %w", context.Cause(ctx))
	}
	return handoff.AccountingChannel{Ch: a.conn}.RecordWildcardName(ctx, vm, name)
}

// close ends the channel and waits for its reader. Later writes fail.
func (a *accounting) close() {
	a.end(errors.New("closed"))
	a.read.Wait()
}

// readLoop checks wb-hostd's version record, then reads until the
// channel ends.
func (a *accounting) readLoop(timeout time.Duration) {
	defer a.read.Done()
	if check, err := a.versionRecord(timeout); err != nil {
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

// versionRecord reads and checks wb-hostd's version record, the first
// record on the channel, within timeout (S04-architecture, "The version
// record"). The check names what failed. hostversion logs its own
// refusals with their rules.
func (a *accounting) versionRecord(timeout time.Duration) (check string, err error) {
	if err := a.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "deadline", err
	}
	m, err := a.conn.Recv()
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return hostversion.RuleTimeout, hostversion.RecordTimeout(a.log, a.own, err)
	case err != nil:
		return "recv", err
	}
	hasFD := m.File != nil
	_ = m.Close()
	if hasFD {
		return "version-record", errors.New("the version record carries a descriptor")
	}
	if _, err := hostversion.CheckRecord(a.log, a.own, m.Record); err != nil {
		return "version-record", err
	}
	if err := a.conn.SetReadDeadline(time.Time{}); err != nil {
		return "deadline", err
	}
	return "", nil
}

// refuse logs what wb-hostd sent that failed check, with the rule
// control-message-refused, and ends the channel. A read error of a
// channel that already ended isn't logged.
func (a *accounting) refuse(check string, err error) {
	select {
	case <-a.done:
		return
	default:
	}
	a.log.LogAttrs(context.Background(), slog.LevelError, "wb-proxyd accounting channel message refused",
		slog.String("rule", handoff.RuleControlRefused), slog.String("decision", "end-channel"),
		slog.String("channel", "accounting"), slog.String("check", check), slog.String("error", err.Error()))
	a.end(fmt.Errorf("%s: %w", check, err))
}

func (a *accounting) cause() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

// end closes the channel. Only the first call does anything.
func (a *accounting) end(why error) {
	a.once.Do(func() {
		a.mu.Lock()
		a.err = why
		a.mu.Unlock()
		close(a.done)
		_ = a.conn.Close()
		a.log.LogAttrs(context.Background(), slog.LevelWarn, "wb-proxyd accounting channel ended",
			slog.String("reason", why.Error()))
	})
}
