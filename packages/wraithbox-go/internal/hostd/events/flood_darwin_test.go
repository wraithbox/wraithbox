package events

// The flood tests run on macOS only: fdchan.Socketpair is unsupported
// elsewhere, and hold_test.go checks the hold on every OS.

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// gatedFile is a day file whose writes wait until gate is closed.
type gatedFile struct {
	*os.File
	gate chan struct{}
}

func (f gatedFile) Write(p []byte) (int, error) {
	<-f.gate
	return f.File.Write(p)
}

// blocked reports whether a send failed because the receiver doesn't
// read: the sender's socket is full.
func blocked(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.ENOBUFS)
}

// floodUntilBlocked sends well-formed records from *seq on, as a sender
// that ignores every notice, until 20 sends in a row over 100ms fail
// because the socket is full.
func floodUntilBlocked(t *testing.T, raw *os.File, seq *uint64) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for fails := 0; fails < 20; {
		if time.Now().After(deadline) {
			t.Fatalf("the channel never blocked, %d records sent", *seq)
		}
		err := syscall.Sendmsg(int(raw.Fd()), marshal(t, eventRecord(*seq+1, work, validEvent())), nil, nil, 0)
		switch {
		case err == nil:
			*seq++
			fails = 0
		case blocked(err):
			fails++
			time.Sleep(5 * time.Millisecond)
		default:
			t.Fatal(err)
		}
	}
}

// watchQueue samples the writer's queue until stop is closed, and
// sends the largest length it saw on the channel it returns.
func watchQueue(w *audit.Writer, stop <-chan struct{}) <-chan int {
	most := make(chan int, 1)
	go func() {
		n := 0
		for {
			n = max(n, w.Queued())
			select {
			case <-stop:
				most <- n
				return
			case <-time.After(50 * time.Microsecond):
			}
		}
	}()
	return most
}

// notifyWriter is a lockedWriter that tells logged after each write.
// logged holds one value, so a write that finds it full is still seen.
type notifyWriter struct {
	lockedWriter
	logged chan struct{}
}

func (n notifyWriter) Write(p []byte) (int, error) {
	k, err := n.lockedWriter.Write(p)
	select {
	case n.logged <- struct{}{}:
	default:
	}
	return k, err
}

// floodSetup is a real audit writer whose file takes no writes until
// gate is closed, and a receiver on a real socketpair. raw is the
// sender's end, set not to block. logged is told after each log line.
// stops keeps the VM stops the writer hands its stopper.
type floodSetup struct {
	w      *audit.Writer
	stops  *audittest.Recorder
	dir    string
	gate   chan struct{}
	raw    *os.File
	r      *Receiver
	end    *ender
	logs   *bytes.Buffer
	mu     *sync.Mutex
	logged chan struct{}
}

func (f *floodSetup) logHas(text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(f.logs.String(), text)
}

// waitLog waits until the receiver logs a line with rule. The receiver
// logs the first hold of a rule as it begins to wait, so once a hold's
// line is there it reads no more until the hold ends.
func (f *floodSetup) waitLog(t *testing.T, rule string) {
	t.Helper()
	f.waitText(t, "rule="+rule)
}

// waitText waits until the receiver logs a line with text.
func (f *floodSetup) waitText(t *testing.T, text string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !f.logHas(text) {
		select {
		case <-f.logged:
		case <-deadline:
			f.mu.Lock()
			defer f.mu.Unlock()
			t.Fatalf("no line with %s logged:\n%s", text, f.logs)
		}
	}
}

func newFlood(t *testing.T, queueCap int) *floodSetup {
	t.Helper()
	f := &floodSetup{
		dir: t.TempDir(), gate: make(chan struct{}), end: &ender{}, logs: &bytes.Buffer{}, mu: &sync.Mutex{},
		logged: make(chan struct{}, 1),
	}
	now := time.Date(2026, 11, 1, 12, 0, 30, 0, time.UTC)
	w, err := audit.New(audit.Config{
		Dir: f.dir, DataDir: t.TempDir(), RetentionDays: 90, FloorMiB: 1, Version: "test", QueueCap: queueCap,
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }, Tick: make(chan time.Time),
		Open: func(path string) (audit.File, int64, error) {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
			return gatedFile{file, f.gate}, 0, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.w = w
	f.stops = &audittest.Recorder{}
	w.Attach(f.stops)
	hub := NewHub(w, slog.New(slog.NewTextHandler(notifyWriter{lockedWriter{f.mu, f.logs}, f.logged}, nil)))
	hub.Begin(work)
	fa, fb, err := fdchan.Socketpair(eventchan.MaxRecord)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fa.Close() })
	if err := syscall.SetNonblock(int(fa.Fd()), true); err != nil {
		t.Fatal(err)
	}
	ch, err := fdchan.New(fb, eventchan.MaxRecord)
	if err != nil {
		t.Fatal(err)
	}
	f.raw = fa
	f.r = hub.Attach(ch, Netd(work), f.end)
	return f
}

// sendOne sends the record after *seq, and tries again while the
// socket is full, for up to 10 seconds. It reports false, without the
// send, once stopped reports true while the socket is full: the
// receiver holds a stopped VM's channel, so it reads no more.
func sendOne(t *testing.T, raw *os.File, seq *uint64, stopped func() bool) bool {
	t.Helper()
	record := marshal(t, eventRecord(*seq+1, work, validEvent()))
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		err := syscall.Sendmsg(int(raw.Fd()), record, nil, nil, 0)
		if err == nil {
			*seq++
			return true
		}
		if !blocked(err) {
			t.Fatal(err)
		}
		if stopped() {
			return false
		}
		if time.Now().After(deadline) {
			t.Fatalf("the receiver read nothing for 10s, %d records sent", *seq)
		}
	}
}

// TestFloodStopsVM: a sender that ignores every notice floods a real
// socketpair with well-formed records (S04-08-records-and-bounds, "Host
// work the guest can cause"; S09-13-event-senders, "The hold";
// SEC13-bounded-resources). While the audit file takes no writes, the
// writer's queue stays at its cap and the sender's writes fail. Once it
// takes them, the receiver reads on until the sender's records past the
// budget pass the margin, and has the VM stopped with
// event-budget-ignored, once, for the VM's run. Then it holds the
// channel, and reads nothing the sender sends on until the sender is
// gone. Then every record it got into its socket is written, as the
// socket holds fewer than the stop allowance.
func TestFloodStopsVM(t *testing.T) {
	const queueCap = 64
	f := newFlood(t, queueCap)
	stop := make(chan struct{})
	most := watchQueue(f.w, stop)

	var seq uint64
	// A full socket doesn't mean the receiver read up to the cap: it can
	// fall behind the sender, as when it doesn't run for a while under
	// load (#780). Once it logs the hold it reads no more, and the
	// second flood fills what it read.
	floodUntilBlocked(t, f.raw, &seq)
	f.waitLog(t, RuleQueueFull)
	floodUntilBlocked(t, f.raw, &seq)
	if q := f.w.Queued(); q != queueCap {
		t.Fatalf("queue of %d with the file shut, want the cap of %d", q, queueCap)
	}
	close(f.gate)
	limit := f.w.Budget("work").EventsPerMinute + uint64(defaultMargin.records)
	stopped := func() bool { return len(f.stops.Stops()) > 0 }
	for !stopped() && f.w.Budget("work").EventsThisMinute < 2*limit {
		if !sendOne(t, f.raw, &seq, stopped) {
			break
		}
	}
	f.waitText(t, "rule="+RuleBudgetIgnored+" decision=hold")
	held := f.w.Budget("work").EventsThisMinute
	if held != limit {
		t.Fatalf("stopped after %d records, want the margin's end at %d", held, limit)
	}
	floodUntilBlocked(t, f.raw, &seq)
	if n := f.w.Budget("work").EventsThisMinute; n != held {
		t.Fatalf("%d records read after the stop, while the sender sent on", n-held)
	}
	got := f.stops.Stops()
	if len(got) != 1 || got[0] != (audittest.Stop{Slot: "work", Generation: work.Generation, Cause: RuleBudgetIgnored}) {
		t.Fatalf("stops %v, want one of work/2 with %s", got, RuleBudgetIgnored)
	}
	close(stop)
	if m := <-most; m > queueCap {
		t.Fatalf("the queue reached %d, over its cap of %d", m, queueCap)
	}

	_ = f.raw.Close()
	f.r.SenderGone()
	waitDone(t, f.r)
	if err := f.w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "audit-2026-11-01.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if n := uint64(bytes.Count(data, []byte("\n"))); n != seq || len(f.end.got()) != 0 {
		t.Fatalf("%d records written of %d sent, ends %v", n, seq, f.end.got())
	}
}

// TestFloodStopWhileQueueFull: a VM stop while the audit file takes no
// writes, as while writes fail, doesn't wait for the queue: once the
// sender is gone, the receiver reads the rest of its socket and is
// Done. The records wait in the queue and are written once the file
// takes them.
func TestFloodStopWhileQueueFull(t *testing.T) {
	const queueCap = 16
	f := newFlood(t, queueCap)
	var seq uint64
	floodUntilBlocked(t, f.raw, &seq)
	_ = f.raw.Close()
	f.r.SenderGone()
	waitDone(t, f.r)
	if q := uint64(f.w.Queued()); q != seq {
		t.Fatalf("queue of %d, want the %d records sent", q, seq)
	}
	close(f.gate)
	if err := f.w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "audit-2026-11-01.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if n := uint64(bytes.Count(data, []byte("\n"))); n != seq {
		t.Fatalf("%d records written of %d sent", n, seq)
	}
}
