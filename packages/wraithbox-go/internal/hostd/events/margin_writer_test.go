package events

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	auditv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/audit/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit/audittest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
)

// The margin with the real audit writer (S09-13-event-senders, "The
// margin"): the bytes it charges are the writer's lines, records count
// under audit_vm_bytes_per_day too, and a wb-netd that sends on after
// its VM's stop is decided gets no more than the stop allowance read.

// minimalEvent is the smallest event the receiver accepts: its record
// on the channel is a few bytes, and its line in the log many more.
func minimalEvent() *auditv1.Event {
	return &auditv1.Event{Class: auditv1.EventClass_EVENT_CLASS_NETWORK_ACTIVITY, Decision: "a", Rule: "a"}
}

// writerMargin is a real audit writer whose work VM's budget of bytes is
// a KiB, a hub with margin m and an allowance of 4, and a wb-netd of the
// work VM that sends minimal events until quit is closed.
type writerMargin struct {
	w     *audit.Writer
	dir   string
	stops *audittest.Recorder
	r     *Receiver
	conn  *fakeConn
	quit  chan struct{}
}

const writerAllowance = 4

func newWriterMargin(t *testing.T, m margin) *writerMargin {
	t.Helper()
	now := time.Date(2026, 11, 1, 12, 0, 30, 0, time.UTC)
	f := &writerMargin{dir: t.TempDir(), stops: &audittest.Recorder{}, conn: newFakeConn(), quit: make(chan struct{})}
	w, err := audit.New(audit.Config{
		Dir: f.dir, DataDir: t.TempDir(), RetentionDays: 90, FloorMiB: 1, Version: "test",
		EventsPerMinute: 1 << 30, VMBytesPerDay: 1 << 10,
		Logger: slog.New(slog.DiscardHandler), Now: func() time.Time { return now }, Tick: make(chan time.Time),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.w = w
	w.Attach(f.stops)
	hub := NewHub(w, slog.New(slog.DiscardHandler))
	hub.margin, hub.allowance = m, writerAllowance
	hub.now = func() time.Time { return now }
	hub.Begin(work)
	f.r = hub.Attach(f.conn, Netd(work), &ender{})
	go func() {
		for seq := uint64(1); ; seq++ {
			// A record that doesn't marshal is sent empty, and the
			// receiver ends the sender, which fails the test.
			record, _ := proto.Marshal(eventRecord(seq, work, minimalEvent()))
			msg := received{m: &fdchan.Message{Record: record}}
			select {
			case f.conn.in <- msg:
			case <-f.quit:
				return
			}
		}
	}()
	return f
}

// atStop waits for the VM's stop, and returns the work VM's budget once
// the receiver holds the channel. It checks that the receiver reads
// nothing more while the sender sends on.
func (f *writerMargin) atStop(t *testing.T) audit.Budget {
	t.Helper()
	waitFor(t, func() bool { return len(f.stops.Stops()) > 0 })
	waitFor(t, func() bool { return len(f.conn.in) == cap(f.conn.in) })
	b := f.w.Budget("work")
	time.Sleep(50 * time.Millisecond)
	if after := f.w.Budget("work"); after.BytesToday != b.BytesToday {
		t.Fatalf("read on after the stop: %d bytes, then %d", b.BytesToday, after.BytesToday)
	}
	if got := f.stops.Stops(); len(got) != 1 || got[0] != (audittest.Stop{Slot: "work", Generation: 2, Cause: RuleBudgetIgnored}) {
		t.Fatalf("stops %v", got)
	}
	return b
}

// finish ends the sender, waits for the receiver, closes the writer, and
// returns the budget then and the longest line of the log.
func (f *writerMargin) finish(t *testing.T) (audit.Budget, int) {
	t.Helper()
	f.r.SenderGone()
	waitDone(t, f.r)
	close(f.quit)
	b := f.w.Budget("work")
	if err := f.w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.dir, "audit-2026-11-01.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	longest := 0
	for line := range bytes.Lines(data) {
		longest = max(longest, len(line))
	}
	return b, longest
}

// TestBytesMarginChargesLines: over audit_vm_bytes_per_day the margin
// charges the bytes of each record's line in the log, so the bytes past
// the budget at the stop are at most the margin and one line, though
// each record on the channel is a few bytes. Once the sender is gone
// the receiver reads the stop allowance and no more.
func TestBytesMarginChargesLines(t *testing.T) {
	const marginBytes = 4 << 10
	f := newWriterMargin(t, margin{records: 1 << 20, bytes: marginBytes})
	stop := f.atStop(t)
	end, longest := f.finish(t)
	if over := stop.BytesToday - stop.BytesPerDay; over > marginBytes+uint64(longest) {
		t.Fatalf("%d bytes past the budget at the stop, more than the margin of %d and a line of %d",
			over, marginBytes, longest)
	}
	if read := end.EventsThisMinute - stop.EventsThisMinute; read != writerAllowance {
		t.Fatalf("%d records read after the stop, want the allowance of %d", read, writerAllowance)
	}
}

// TestRecordsMarginUnderBytes: over audit_vm_bytes_per_day the records
// of each UTC minute count too, so a sender of records far smaller than
// eventchan.MaxRecord is stopped at the margin's records in one minute,
// long before its bytes.
func TestRecordsMarginUnderBytes(t *testing.T) {
	f := newWriterMargin(t, defaultMargin)
	stop := f.atStop(t)
	_, longest := f.finish(t)
	if over := stop.BytesToday - stop.BytesPerDay; over > uint64(defaultMargin.records+1)*uint64(longest) {
		t.Fatalf("%d bytes past the budget at the stop, more than %d records of %d bytes",
			over, defaultMargin.records+1, longest)
	}
}
