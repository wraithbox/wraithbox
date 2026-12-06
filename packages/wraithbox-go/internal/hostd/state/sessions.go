package state

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// createSessions is the sessions migration: one row per agent session,
// from its admission to its end (S06-09-session-lifecycle, "Session
// states"). The debug shells of V1-M2 stay in memory
// (S06-08-projects-and-sessions, "Debug shells in V1-M2").
//
// The VM generation is set once the session starts in the guest, and a
// session that ends before that, a failed start, has none. A row
// is ended exactly when it has an end time. An exit status is a code or
// a signal, never both. The WIP result, the failure rule, the discarded
// flag and the flag that the end records are written belong to the end.
func createSessions(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `CREATE TABLE sessions (
		id TEXT PRIMARY KEY NOT NULL CHECK (length(id) BETWEEN 1 AND 128),
		project_id TEXT NOT NULL CHECK (length(project_id) = 32 AND project_id NOT GLOB '*[^0-9a-f]*'),
		slot TEXT NOT NULL CHECK (length(slot) BETWEEN 1 AND 64 AND slot NOT GLOB '*[^a-z0-9-]*'),
		generation INTEGER CHECK (generation >= 1),
		state TEXT NOT NULL CHECK (state IN ('starting', 'running', 'paused', 'ending', 'lost', 'ended')),
		wb_pid INTEGER NOT NULL CHECK (wb_pid >= 0),
		started_unix INTEGER NOT NULL,
		ended_unix INTEGER,
		exit_code INTEGER CHECK (exit_code BETWEEN 0 AND 255),
		exit_signal INTEGER CHECK (exit_signal BETWEEN 1 AND 64),
		wip_result TEXT CHECK (wip_result IN ('none', 'pushed', 'commit-failed', 'push-failed')),
		failure_rule TEXT CHECK (length(failure_rule) BETWEEN 1 AND 64 AND failure_rule NOT GLOB '*[^a-z0-9-]*'),
		discarded INTEGER NOT NULL DEFAULT 0 CHECK (discarded IN (0, 1)),
		end_records_written INTEGER NOT NULL DEFAULT 0 CHECK (end_records_written IN (0, 1)),
		CHECK ((state = 'ended') = (ended_unix IS NOT NULL)),
		CHECK (exit_code IS NULL OR exit_signal IS NULL),
		CHECK (state IN ('starting', 'ended') OR generation IS NOT NULL)
	) STRICT`)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `CREATE INDEX sessions_project ON sessions (project_id, state)`)
	return err
}

// The states of a session (S06-09-session-lifecycle, "Session states").
const (
	SessionStarting = "starting"
	SessionRunning  = "running"
	SessionPaused   = "paused"
	SessionEnding   = "ending"
	SessionLost     = "lost"
	SessionEnded    = "ended"
)

// The WIP results of a session's end (S08-03-pushes, "Session end").
const (
	WIPNone         = "none"
	WIPPushed       = "pushed"
	WIPCommitFailed = "commit-failed"
	WIPPushFailed   = "push-failed"
)

// Session is a row of sessions.
type Session struct {
	ID        string
	ProjectID string
	Slot      string
	// Generation is the VM generation the session runs in, 0 before its
	// admission to a run.
	Generation uint64
	State      string
	// WBPID is the process ID of the session's wb, from the IPC peer. 0
	// when the connection had none.
	WBPID   int
	Started time.Time
	// Ended is the zero time until the session ended.
	Ended time.Time
	// ExitCode and ExitSignal are the agent's exit status, at most one
	// of them set.
	ExitCode   *int
	ExitSignal *int
	// WIPResult is empty, or one of the WIP constants.
	WIPResult string
	// FailureRule is the rule of a Wraith Box failure, empty for an end
	// by the report.
	FailureRule string
	Discarded   bool
	// EndRecordsWritten is set once the terminal records of the session
	// are written (M4.11a).
	EndRecordsWritten bool
}

// SessionEnd is what an end records.
type SessionEnd struct {
	Ended       time.Time
	ExitCode    *int
	ExitSignal  *int
	WIPResult   string
	FailureRule string
}

var (
	// ErrSessionIDTaken: an insert with an id another row holds.
	ErrSessionIDTaken = errors.New("state: the session id is taken")
	// ErrSessionNotFound: no session with that id.
	ErrSessionNotFound = errors.New("state: no session with that id")
	// ErrSessionState: a move from a state the move doesn't start from.
	ErrSessionState = errors.New("state: the session isn't in a state that moves there")
)

// sessionFrom lists the states each move starts from. ended is set by
// EndSession only.
var sessionFrom = map[string]string{
	SessionRunning: `('starting')`,
	SessionEnding:  `('starting', 'running')`,
}

const sessionColumns = `id, project_id, slot, generation, state, wb_pid, started_unix, ended_unix,
	exit_code, exit_signal, wip_result, failure_rule, discarded, end_records_written`

// InsertSession adds a starting session. Its project must have a row.
func (p *ProjectTx) InsertSession(s Session) error {
	var taken int
	if err := p.tx.QueryRowContext(p.ctx, `SELECT count(*) FROM sessions WHERE id = ?`, s.ID).Scan(&taken); err != nil {
		return err
	}
	if taken > 0 {
		return ErrSessionIDTaken
	}
	if _, ok, err := p.ByID(s.ProjectID); err != nil || !ok {
		return orTaken(err, true, ErrProjectNotFound)
	}
	_, err := p.tx.ExecContext(p.ctx, `INSERT INTO sessions (id, project_id, slot, state, wb_pid, started_unix)
		VALUES (?, ?, ?, 'starting', ?, ?)`, s.ID, s.ProjectID, s.Slot, s.WBPID, s.Started.Unix())
	return err
}

// Session returns the session with id, and whether there is one.
func (p *ProjectTx) Session(id string) (Session, bool, error) {
	rows, err := p.sessions(`SELECT `+sessionColumns+` FROM sessions WHERE id = ?`, id)
	if err != nil || len(rows) == 0 {
		return Session{}, false, err
	}
	return rows[0], true, nil
}

// LiveSessions returns the project's sessions in any state but ended,
// oldest first.
func (p *ProjectTx) LiveSessions(projectID string) ([]Session, error) {
	return p.sessions(`SELECT `+sessionColumns+` FROM sessions WHERE project_id = ? AND state != 'ended'
		ORDER BY started_unix, id`, projectID)
}

// ReachedGuest reports whether the project has a session other than
// except that reached the guest: one with a VM generation, which a
// session gets when it starts there. A failed start has none, so it
// doesn't count.
func (p *ProjectTx) ReachedGuest(projectID, except string) (bool, error) {
	var n int
	err := p.tx.QueryRowContext(p.ctx, `SELECT count(*) FROM sessions
		WHERE project_id = ? AND id != ? AND generation IS NOT NULL`, projectID, except).Scan(&n)
	return n > 0, err
}

// MoveSession moves a session to running or ending, and records the VM
// generation it runs in when generation isn't 0. A move from a state it
// doesn't start from is ErrSessionState.
func (p *ProjectTx) MoveSession(id, to string, generation uint64) error {
	from, ok := sessionFrom[to]
	if !ok {
		return ErrSessionState
	}
	var g any
	if generation != 0 {
		g = int64(generation) //nolint:gosec // G115: wb-hostd hands out generations from 1 up, one per VM start
	}
	res, err := p.tx.ExecContext(p.ctx, `UPDATE sessions SET state = ?, generation = coalesce(?, generation)
		WHERE id = ? AND state IN `+from, to, g, id)
	if err != nil {
		return err
	}
	return p.moved(res, id)
}

// EndSession records a session's end. A session that already ended is
// ErrSessionState, so an end is recorded once.
func (p *ProjectTx) EndSession(id string, end SessionEnd) error {
	var wip, rule any
	if end.WIPResult != "" {
		wip = end.WIPResult
	}
	if end.FailureRule != "" {
		rule = end.FailureRule
	}
	res, err := p.tx.ExecContext(p.ctx, `UPDATE sessions SET state = 'ended', ended_unix = ?, exit_code = ?,
		exit_signal = ?, wip_result = ?, failure_rule = ? WHERE id = ? AND state != 'ended'`,
		end.Ended.Unix(), nullInt(end.ExitCode), nullInt(end.ExitSignal), wip, rule, id)
	if err != nil {
		return err
	}
	return p.moved(res, id)
}

// moved is ErrSessionNotFound when no row has id, and ErrSessionState
// when res changed none.
func (p *ProjectTx) moved(res sql.Result, id string) error {
	n, err := res.RowsAffected()
	if err != nil || n == 1 {
		return err
	}
	if _, ok, err := p.Session(id); err != nil || !ok {
		return orTaken(err, true, ErrSessionNotFound)
	}
	return ErrSessionState
}

func (p *ProjectTx) sessions(query string, args ...any) ([]Session, error) {
	rows, err := p.tx.QueryContext(p.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanSession(rows *sql.Rows) (Session, error) {
	var (
		s                     Session
		generation, ended     sql.NullInt64
		code, signal          sql.NullInt64
		wip, rule             sql.NullString
		started               int64
		discarded, endRecords int64
	)
	if err := rows.Scan(&s.ID, &s.ProjectID, &s.Slot, &generation, &s.State, &s.WBPID, &started, &ended,
		&code, &signal, &wip, &rule, &discarded, &endRecords); err != nil {
		return Session{}, err
	}
	s.Generation = uint64(generation.Int64) //nolint:gosec // G115: the table's check keeps a generation at 1 or more
	s.Started = time.Unix(started, 0).UTC()
	if ended.Valid {
		s.Ended = time.Unix(ended.Int64, 0).UTC()
	}
	s.ExitCode, s.ExitSignal = intOf(code), intOf(signal)
	s.WIPResult, s.FailureRule = wip.String, rule.String
	s.Discarded, s.EndRecordsWritten = discarded == 1, endRecords == 1
	return s, nil
}

func nullInt(v *int) any {
	if v == nil {
		return nil
	}
	return int64(*v)
}

func intOf(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}
