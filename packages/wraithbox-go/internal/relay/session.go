package relay

import (
	"errors"
	"fmt"
	"io"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/sessionid"

	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
)

// Bounds of SessionOpened (proto/wraithbox/hostd/v1/session.proto). A
// SessionWaiting has the bounds of a failure frame, maxRule and
// maxMessage.
const (
	maxSessionID = 128
	maxVM        = 64
)

// ErrSessionOpened is wrapped by OpenSession's error when wb-hostd's
// answers before the session's frames aren't waits and then one
// SessionOpened within their bounds.
var ErrSessionOpened = errors.New("relay: wb-hostd's answer isn't a session within bounds")

// errEndedID is returned by a session stream's Recv when SessionEnded
// names another session than the one that opened. It wraps errNotFrame,
// so that the relay ends with that rule, not with stream-broken.
var errEndedID = fmt.Errorf("%w: a session end for another session", errNotFrame)

// Session is the agent session wb-hostd opened, with each text field
// stripped of the escaped set (S16-03-around-the-stream, "Guest text
// elsewhere").
type Session struct {
	ID, Project, User, VM string
	// ReturnsWork is set when the session returns its work as git
	// commits. FirstSession is set at the project's first session.
	ReturnsWork, FirstSession bool
}

// Waiting is one SessionWaiting, checked and stripped.
type Waiting struct {
	Rule, Message string
}

// SessionClient is wb's end of a SessionService.Session call
// (hostdv1.SessionService_SessionClient). The call must be made with
// grpc.MaxCallRecvMsgSize(MaxRecvMsgSize), as ShellClient's.
type SessionClient interface {
	Send(*hostdv1.SessionRequest) error
	Recv() (*hostdv1.SessionResponse, error)
	CloseSend() error
}

// OpenSession sends open, passes each SessionWaiting to wait, and reads
// the SessionOpened. It returns the terminal stream that follows, which
// turns the SessionEnded into the last server frame. c's call must have
// the receive cap of SessionClient. As OpenShell does, it reads on
// after a Send that returned io.EOF, so the user sees wb-hostd's
// refusal.
func OpenSession(c SessionClient, open *hostdv1.SessionOpen, wait func(Waiting)) (Stream, Session, error) {
	req := &hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Open{Open: open}}
	if err := c.Send(req); err != nil && !errors.Is(err, io.EOF) {
		return nil, Session{}, fmt.Errorf("relay: open the session: %w", err)
	}
	for {
		resp, err := c.Recv()
		if err != nil {
			return nil, Session{}, fmt.Errorf("relay: open the session: %w", err)
		}
		if w := resp.GetWaiting(); w != nil {
			cw, err := CheckWaiting(w)
			if err != nil {
				return nil, Session{}, err
			}
			wait(cw)
			continue
		}
		opened := resp.GetOpened()
		if opened == nil {
			return nil, Session{}, fmt.Errorf("%w: neither a wait nor a SessionOpened", ErrSessionOpened)
		}
		s, err := CheckSessionOpened(opened)
		if err != nil {
			return nil, Session{}, err
		}
		return &sessionStream{c: c, id: opened.GetSessionId()}, s, nil
	}
}

// CheckWaiting checks a SessionWaiting against its bounds: a rule of 1
// to 64 bytes of lowercase letters, digits and hyphens, and a message
// of at most 256 bytes, which it strips.
func CheckWaiting(w *hostdv1.SessionWaiting) (Waiting, error) {
	rule, msg := w.GetRule(), w.GetMessage()
	if !validRule(rule) {
		return Waiting{}, fmt.Errorf("%w: a wait rule that isn't 1 to %d bytes of a-z, 0-9 and -", ErrSessionOpened, maxRule)
	}
	if len(msg) > maxMessage {
		return Waiting{}, fmt.Errorf("%w: a wait message of %d bytes, want at most %d", ErrSessionOpened, len(msg), maxMessage)
	}
	return Waiting{Rule: rule, Message: guesttext.Strip(msg)}, nil
}

// CheckSessionOpened checks a SessionOpened against its bounds, and
// strips each text field. The fields name things in the guest, so they
// may hold guest text.
func CheckSessionOpened(o *hostdv1.SessionOpened) (Session, error) {
	fields := []struct {
		name, value string
		limit       int
	}{
		{"session id", o.GetSessionId(), maxSessionID},
		{"project name", o.GetProjectName(), maxProjectName},
		{"guest user", o.GetGuestUser(), maxGuestUser},
		{"VM", o.GetVm(), maxVM},
	}
	for _, f := range fields {
		if f.value == "" || len(f.value) > f.limit {
			return Session{}, fmt.Errorf("%w: a %s of %d bytes, want 1 to %d", ErrSessionOpened, f.name, len(f.value), f.limit)
		}
	}
	// The id names the terminal's title, so it must be of the session
	// id form of S05-04-naming, "Session id and branch".
	if !sessionid.Valid(o.GetSessionId()) {
		return Session{}, fmt.Errorf("%w: a session id that isn't of the session id form", ErrSessionOpened)
	}
	s := Session{
		ID: guesttext.Strip(o.GetSessionId()), Project: guesttext.Strip(o.GetProjectName()),
		User: guesttext.Strip(o.GetGuestUser()), VM: guesttext.Strip(o.GetVm()),
		ReturnsWork: o.GetReturnsWork(), FirstSession: o.GetFirstSession(),
	}
	if s.ID == "" || s.Project == "" || s.User == "" || s.VM == "" {
		return Session{}, fmt.Errorf("%w: a field with nothing printable", ErrSessionOpened)
	}
	return s, nil
}

// sessionStream is the terminal stream of a SessionService.Session
// call. Its last response, the SessionEnded, becomes the last server
// frame: the agent's exit or the failure, which the relay checks as it
// does any frame.
type sessionStream struct {
	c  SessionClient
	id string
}

func (s *sessionStream) Send(f *terminalv1.ClientFrame) error {
	return s.c.Send(&hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: f}})
}

// Recv returns the next server frame. A wait or a second opened
// message, an end without its exit or failure, and an end for another
// session are errors, which end the relay with 255. So is an exit or
// failure inside a frame: a session ends only with SessionEnded, which
// carries its id.
func (s *sessionStream) Recv() (*terminalv1.ServerFrame, error) {
	resp, err := s.c.Recv()
	if err != nil {
		return nil, err
	}
	if f := resp.GetFrame(); f != nil {
		if f.GetExit() != nil || f.GetFailure() != nil {
			return nil, errNotFrame
		}
		return f, nil
	}
	ended := resp.GetEnded()
	if ended == nil {
		return nil, errNotFrame
	}
	if ended.GetSessionId() != s.id {
		return nil, errEndedID
	}
	switch end := ended.GetEnd().(type) {
	case *hostdv1.SessionEnded_Exit:
		return &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Exit{Exit: end.Exit}}, nil
	case *hostdv1.SessionEnded_Failure:
		return &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Failure{Failure: end.Failure}}, nil
	}
	return nil, errNotFrame
}

func (s *sessionStream) CloseSend() error { return s.c.CloseSend() }
