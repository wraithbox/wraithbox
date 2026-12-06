package relay

import (
	"errors"
	"io"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guesttext"
)

// fakeSessionClient answers with responses in turn, then io.EOF.
type fakeSessionClient struct {
	sent      []*hostdv1.SessionRequest
	responses []*hostdv1.SessionResponse
}

func (c *fakeSessionClient) Send(r *hostdv1.SessionRequest) error {
	c.sent = append(c.sent, r)
	return nil
}

func (c *fakeSessionClient) Recv() (*hostdv1.SessionResponse, error) {
	if len(c.responses) == 0 {
		return nil, io.EOF
	}
	r := c.responses[0]
	c.responses = c.responses[1:]
	return r, nil
}

func (c *fakeSessionClient) CloseSend() error { return nil }

const testSessionID = "p-20261021-1412-k3f9"

func waitingResp(rule, msg string) *hostdv1.SessionResponse {
	return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Waiting{Waiting: &hostdv1.SessionWaiting{Rule: rule, Message: msg}}}
}

func openedResp(o *hostdv1.SessionOpened) *hostdv1.SessionResponse {
	return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Opened{Opened: o}}
}

func goodOpened() *hostdv1.SessionOpened {
	return &hostdv1.SessionOpened{SessionId: testSessionID, ProjectName: "p", GuestUser: "wbp1", Vm: "work", FirstSession: true}
}

func endedResp(id string, code uint32) *hostdv1.SessionResponse {
	return &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Ended{Ended: &hostdv1.SessionEnded{
		SessionId: id, End: &hostdv1.SessionEnded_Exit{Exit: &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: code}}},
	}}}
}

// TestOpenSession: OpenSession sends the open, passes each wait on,
// returns the session, and turns the SessionEnded into the exit frame.
func TestOpenSession(t *testing.T) {
	c := &fakeSessionClient{responses: []*hostdv1.SessionResponse{
		waitingResp("vm-starting", "the work VM is starting\x1b[2J"),
		openedResp(goodOpened()),
		endedResp(testSessionID, 7),
	}}
	var waits []Waiting
	stream, s, err := OpenSession(c, &hostdv1.SessionOpen{Agent: "claude"}, func(w Waiting) { waits = append(waits, w) })
	if err != nil {
		t.Fatal(err)
	}
	if c.sent[0].GetOpen().GetAgent() != "claude" {
		t.Errorf("sent %v, want the open", c.sent)
	}
	if len(waits) != 1 || waits[0].Rule != "vm-starting" || strings.ContainsRune(waits[0].Message, 0x1b) {
		t.Errorf("waits = %q, want one stripped vm-starting", waits)
	}
	if s.ID != testSessionID || !s.FirstSession || s.ReturnsWork || s.VM != "work" {
		t.Errorf("session = %+v", s)
	}
	f, err := stream.Recv()
	if err != nil || f.GetExit().GetCode() != 7 {
		t.Errorf("Recv = %v, %v; want exit 7", f, err)
	}
}

// TestOpenSessionRefused: each answer out of its bounds or out of
// order fails the open with ErrSessionOpened, and no wait after it is
// passed on.
func TestOpenSessionRefused(t *testing.T) {
	long := strings.Repeat("a", 300)
	tests := map[string][]*hostdv1.SessionResponse{
		"frame first":      {{Msg: &hostdv1.SessionResponse_Frame{Frame: &terminalv1.ServerFrame{}}}},
		"ended first":      {endedResp(testSessionID, 0)},
		"wait rule bad":    {waitingResp("Bad Rule", "m")},
		"wait rule empty":  {waitingResp("", "m")},
		"wait message big": {waitingResp("vm-starting", long)},
		"id not the form":  {openedResp(&hostdv1.SessionOpened{SessionId: "../x", ProjectName: "p", GuestUser: "u", Vm: "work"})},
		"no vm":            {openedResp(&hostdv1.SessionOpened{SessionId: testSessionID, ProjectName: "p", GuestUser: "u"})},
		"project only escapes": {openedResp(&hostdv1.SessionOpened{
			SessionId: testSessionID, ProjectName: "\x1b\u202e", GuestUser: "u", Vm: "work",
		})},
	}
	for name, responses := range tests {
		t.Run(name, func(t *testing.T) {
			_, _, err := OpenSession(&fakeSessionClient{responses: responses}, &hostdv1.SessionOpen{}, func(Waiting) {})
			if !errors.Is(err, ErrSessionOpened) {
				t.Errorf("OpenSession = %v, want ErrSessionOpened", err)
			}
		})
	}
}

// TestSessionStreamEnd: after the open, a SessionEnded for another
// session, a second SessionOpened and a wait end the relay with an
// error, and a failure end becomes the failure frame.
func TestSessionStreamEnd(t *testing.T) {
	failure := &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Ended{Ended: &hostdv1.SessionEnded{
		SessionId: testSessionID, End: &hostdv1.SessionEnded_Failure{Failure: &terminalv1.Failure{Rule: "agent-start-failed"}},
	}}}
	tests := []struct {
		name    string
		resp    *hostdv1.SessionResponse
		wantErr error
	}{
		{name: "other session", resp: endedResp("q-20261021-1412-k3f9", 0), wantErr: errEndedID},
		{name: "other session ends the relay as not a frame", resp: endedResp("q-20261021-1412-k3f9", 0), wantErr: errNotFrame},
		{name: "exit inside a frame", resp: &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Frame{
			Frame: &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Exit{Exit: &terminalv1.Exit{}}},
		}}, wantErr: errNotFrame},
		{name: "failure inside a frame", resp: &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Frame{
			Frame: &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Failure{Failure: &terminalv1.Failure{Rule: "agent-start-failed"}}},
		}}, wantErr: errNotFrame},
		{name: "second opened", resp: openedResp(goodOpened()), wantErr: errNotFrame},
		{name: "wait", resp: waitingResp("vm-starting", "m"), wantErr: errNotFrame},
		{name: "end without status", resp: &hostdv1.SessionResponse{Msg: &hostdv1.SessionResponse_Ended{
			Ended: &hostdv1.SessionEnded{SessionId: testSessionID},
		}}, wantErr: errNotFrame},
		{name: "failure", resp: failure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &fakeSessionClient{responses: []*hostdv1.SessionResponse{openedResp(goodOpened()), tt.resp}}
			stream, _, err := OpenSession(c, &hostdv1.SessionOpen{}, func(Waiting) {})
			if err != nil {
				t.Fatal(err)
			}
			f, err := stream.Recv()
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Recv = %v, %v; want error %v", f, err, tt.wantErr)
			}
			if tt.wantErr == nil && f.GetFailure().GetRule() != "agent-start-failed" {
				t.Errorf("Recv = %v, want the failure frame", f)
			}
		})
	}
}

// FuzzSessionResponse: whatever wb-hostd sends before the session's
// frames, a wait or SessionOpened that passes its check is within its
// bounds and holds nothing of the escaped set, and no input panics.
func FuzzSessionResponse(f *testing.F) {
	for _, r := range []*hostdv1.SessionResponse{
		waitingResp("vm-starting", "the work VM is starting"),
		waitingResp("vm-starting", "\x1b]2;title\x07"),
		openedResp(goodOpened()),
		openedResp(&hostdv1.SessionOpened{SessionId: testSessionID, ProjectName: "p\u202e", GuestUser: "u\x1b[2J", Vm: "w"}),
	} {
		b, err := proto.Marshal(r)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		var r hostdv1.SessionResponse
		if proto.Unmarshal(in, &r) != nil {
			return
		}
		if w := r.GetWaiting(); w != nil {
			if cw, err := CheckWaiting(w); err == nil {
				checkClean(t, maxMessage, cw.Message)
			}
		}
		if o := r.GetOpened(); o != nil {
			if s, err := CheckSessionOpened(o); err == nil {
				checkClean(t, maxSessionID, s.ID, s.Project, s.User, s.VM)
			}
		}
	})
}

// checkClean fails when a value is over limit bytes
// or holds a rune of the escaped set.
func checkClean(t *testing.T, limit int, values ...string) {
	t.Helper()
	for _, v := range values {
		if len(v) > limit {
			t.Fatalf("%q is over %d bytes", v, limit)
		}
		for _, r := range v {
			if guesttext.Escaped(r) {
				t.Fatalf("%q holds the escaped rune %U", v, r)
			}
		}
	}
}
