package egress

import (
	"fmt"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
)

// TestSenderGoneDrains: once the sender is gone, the reader reads what
// is queued, applies it, logs the stop with accounting-sender-gone and
// closes the channel, although the sender's end never closes, as when a
// copy of it is in flight in another socket (#968). Nothing is ended. A
// sender gone before its version record stops the read the same way.
func TestSenderGoneDrains(t *testing.T) {
	tests := []struct {
		name    string
		records func(t *testing.T) [][]byte
		kept    int
		logged  string
	}{
		{"records", func(t *testing.T) [][]byte {
			t.Helper()
			return [][]byte{hostversion.Record(own), entryRecord(t, "a.example.com", wire(1)), debitRecord(t, "a.example.com")}
		}, 1, `"records":2`},
		{"version only", func(*testing.T) [][]byte { return [][]byte{hostversion.Record(own)} }, 0, `"records":0`},
		{"nothing", func(*testing.T) [][]byte { return nil }, 0, `"drained":0`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _, buf := newState(t)
			s.Start("work", false)
			conn, end, r := startReader(t, s, NetdSource("work"))
			for _, rec := range tt.records(t) {
				conn.push(rec)
			}
			r.SenderGone()
			done(t, r)
			if got := end.got(); len(got) != 0 {
				t.Fatalf("ended with %q", got)
			}
			if entries, _, _ := s.Kept("work"); len(entries) != tt.kept {
				t.Fatalf("kept %v, want %d entries", entries, tt.kept)
			}
			expectLog(t, buf, `"rule":"`+RuleSenderGone+`"`, `"decision":"stop"`, `"sender":"wb-netd"`, tt.logged)
			if !conn.isClosed() {
				t.Fatal("the reader didn't close the channel")
			}
		})
	}
}

// TestSenderGoneWakesRecv: a reader that waits in Recv for a sender
// that never closes its end stops once the sender is gone.
func TestSenderGoneWakesRecv(t *testing.T) {
	s, _, buf := newState(t)
	s.Start("work", false)
	conn, end, r := startReader(t, s, NetdSource("work"))
	conn.push(hostversion.Record(own))
	conn.push(entryRecord(t, "a.example.com", wire(1)))
	deadline := time.Now().Add(wait)
	for entries, _, _ := s.Kept("work"); len(entries) != 1; entries, _, _ = s.Kept("work") {
		if time.Now().After(deadline) {
			t.Fatal("the record wasn't read")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-r.Done():
		t.Fatal("the reader stopped before the sender was gone")
	case <-time.After(50 * time.Millisecond):
	}
	r.SenderGone()
	done(t, r)
	if got := end.got(); len(got) != 0 {
		t.Fatalf("ended with %q", got)
	}
	expectLog(t, buf, `"rule":"`+RuleSenderGone+`"`, `"decision":"stop"`, `"drained":0`, `"records":1`)
}

// TestSenderGoneDrainBound: a drain that someone keeps filling stops
// after DrainMax records, each of them applied, and logs that it left
// the rest unread with accounting-sender-gone. It doesn't end the gone
// sender.
func TestSenderGoneDrainBound(t *testing.T) {
	s, _, buf := newState(t)
	s.Start("work", false)
	conn, end, r := startReader(t, s, NetdSource("work"))
	conn.push(hostversion.Record(own))
	conn.mu.Lock()
	conn.endless = debitRecord(t, "a.example.com")
	conn.mu.Unlock()
	r.SenderGone()
	select {
	case <-r.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("the drain didn't stop")
	}
	if got := end.got(); len(got) != 0 {
		t.Fatalf("ended with %q", got)
	}
	if _, debited, _ := s.Kept("work"); len(debited) != 1 {
		t.Fatalf("debited %v", names(debited))
	}
	expectLog(t, buf, `"rule":"`+RuleSenderGone+`"`, `"decision":"refuse"`,
		fmt.Sprintf(`"drained":%d`, DrainMax), fmt.Sprintf(`"records":%d`, DrainMax))
	if !conn.isClosed() {
		t.Fatal("the reader didn't close the channel")
	}
}

// TestSenderGoneRefusedRecord: a record refused after the sender is
// gone ends the sender with its rule, as one before does, and nothing
// after it is read.
func TestSenderGoneRefusedRecord(t *testing.T) {
	s, _, buf := newState(t)
	s.Start("work", false)
	conn, end, r := startReader(t, s, NetdSource("work"))
	conn.push(hostversion.Record(own))
	conn.push([]byte("not a record"))
	conn.push(entryRecord(t, "a.example.com", wire(1)))
	r.SenderGone()
	done(t, r)
	end.expect(t, RuleRecordMalformed)
	expectLog(t, buf, `"rule":"`+RuleRecordMalformed+`"`, `"check":"message-form"`)
	if entries, _, _ := s.Kept("work"); len(entries) != 0 {
		t.Fatalf("kept %v after the refusal", entries)
	}
}
