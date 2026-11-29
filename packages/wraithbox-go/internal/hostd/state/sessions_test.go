package state

import (
	"errors"
	"testing"
	"time"
)

func sessionRow(id string) Session {
	return Session{ID: id, ProjectID: idA, Slot: "work", WBPID: 42, Started: time.Unix(200, 0).UTC()}
}

// TestSessionRecordLifecycle moves a session from starting through
// running and ending to ended, and reads the row at each step.
func TestSessionRecordLifecycle(t *testing.T) {
	db := newProjectsDB(t)
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.Insert(projectRow(idA, "/r/a")) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.InsertSession(sessionRow("s1")) }))
	wantSession(t, db, "s1", func(s Session) bool { return s.State == SessionStarting && s.Generation == 0 && s.WBPID == 42 })

	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.MoveSession("s1", SessionRunning, 7) }))
	wantSession(t, db, "s1", func(s Session) bool { return s.State == SessionRunning && s.Generation == 7 })
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.MoveSession("s1", SessionEnding, 0) }))
	wantSession(t, db, "s1", func(s Session) bool { return s.State == SessionEnding && s.Generation == 7 })

	code := 3
	end := SessionEnd{Ended: time.Unix(300, 0), ExitCode: &code, WIPResult: WIPPushFailed, FailureRule: "session-wip-push-failed"}
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.EndSession("s1", end) }))
	wantSession(t, db, "s1", func(s Session) bool {
		return s.State == SessionEnded && s.Ended.Equal(time.Unix(300, 0)) && s.ExitCode != nil && *s.ExitCode == 3 &&
			s.ExitSignal == nil && s.WIPResult == WIPPushFailed && s.FailureRule == "session-wip-push-failed"
	})
	var live []Session
	must(t, inTx(t, db, func(tx *ProjectTx) (err error) { live, err = tx.LiveSessions(idA); return err }))
	if len(live) != 0 {
		t.Fatalf("live sessions after the end = %v", live)
	}
}

// TestSessionRecordParallel: two sessions of one project are both live
// (FR05-parallel-sessions), and the end of one leaves the other.
func TestSessionRecordParallel(t *testing.T) {
	db := newProjectsDB(t)
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.Insert(projectRow(idA, "/r/a")) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.InsertSession(sessionRow("s1")) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.InsertSession(sessionRow("s2")) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.MoveSession("s2", SessionRunning, 1) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error {
		return tx.EndSession("s1", SessionEnd{Ended: time.Unix(1, 0), FailureRule: "vm-start-failed"})
	}))
	wantSession(t, db, "s1", func(s Session) bool { return s.State == SessionEnded && s.Generation == 0 })
	wantSession(t, db, "s2", func(s Session) bool { return s.State == SessionRunning })
	var live []Session
	must(t, inTx(t, db, func(tx *ProjectTx) (err error) { live, err = tx.LiveSessions(idA); return err }))
	if len(live) != 1 || live[0].ID != "s2" {
		t.Fatalf("live sessions = %+v, want s2", live)
	}
}

// TestSessionRecordRefusals: a second insert of an id, an insert for an
// unknown project, a move from the wrong state, a second end, and an
// end with both a code and a signal are each refused, and change
// nothing.
func TestSessionRecordRefusals(t *testing.T) {
	db := newProjectsDB(t)
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.Insert(projectRow(idA, "/r/a")) }))
	must(t, inTx(t, db, func(tx *ProjectTx) error { return tx.InsertSession(sessionRow("s1")) }))
	one, signal := 1, 9
	for _, c := range []struct {
		name string
		fn   func(*ProjectTx) error
		want error
	}{
		{"id taken", func(tx *ProjectTx) error { return tx.InsertSession(sessionRow("s1")) }, ErrSessionIDTaken},
		{"unknown project", func(tx *ProjectTx) error {
			row := sessionRow("s2")
			row.ProjectID = idB
			return tx.InsertSession(row)
		}, ErrProjectNotFound},
		{"unknown session", func(tx *ProjectTx) error { return tx.MoveSession("nope", SessionRunning, 1) }, ErrSessionNotFound},
		{"move to ended", func(tx *ProjectTx) error { return tx.MoveSession("s1", SessionEnded, 1) }, ErrSessionState},
		{"both code and signal", func(tx *ProjectTx) error {
			return tx.EndSession("s1", SessionEnd{Ended: time.Unix(1, 0), ExitCode: &one, ExitSignal: &signal})
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := inTx(t, db, c.fn)
			if c.want == nil && err == nil || c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	wantSession(t, db, "s1", func(s Session) bool { return s.State == SessionStarting })

	must(t, inTx(t, db, func(tx *ProjectTx) error {
		return tx.EndSession("s1", SessionEnd{Ended: time.Unix(1, 0), FailureRule: "x"})
	}))
	err := inTx(t, db, func(tx *ProjectTx) error { return tx.EndSession("s1", SessionEnd{Ended: time.Unix(2, 0)}) })
	if !errors.Is(err, ErrSessionState) {
		t.Fatalf("second end: err = %v", err)
	}
	if err := inTx(t, db, func(tx *ProjectTx) error { return tx.MoveSession("s1", SessionRunning, 1) }); !errors.Is(err, ErrSessionState) {
		t.Fatalf("move after the end: err = %v", err)
	}
}

func wantSession(t *testing.T, db *DB, id string, ok func(Session) bool) {
	t.Helper()
	var s Session
	var found bool
	must(t, inTx(t, db, func(tx *ProjectTx) (err error) { s, found, err = tx.Session(id); return err }))
	if !found || !ok(s) {
		t.Fatalf("session %s = %+v, found %v", id, s, found)
	}
}
