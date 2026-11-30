package sessions

import (
	"bytes"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	hostdv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/hostd/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
)

// fakeGuest is wb-guestd's side of a session's stream: the test feeds
// messages, and cancel makes Recv fail.
type fakeGuest struct {
	msgs      chan guestRecv
	sent      chan *guestv1.SessionRequest
	cancelled chan struct{}
	once      sync.Once
	closed    atomic.Bool
	// stalled: the guest stopped reading, so a send waits for the cancel,
	// as one on gRPC flow control does.
	stalled atomic.Bool
}

func newFakeGuest() *fakeGuest {
	return &fakeGuest{msgs: make(chan guestRecv), sent: make(chan *guestv1.SessionRequest, 64), cancelled: make(chan struct{})}
}

func (g *fakeGuest) Recv() (*guestv1.SessionResponse, error) {
	select {
	case r := <-g.msgs:
		return r.resp, r.err
	case <-g.cancelled:
		return nil, status.Error(codes.Canceled, "context canceled")
	}
}

func (g *fakeGuest) Send(req *guestv1.SessionRequest) error {
	if g.stalled.Load() {
		<-g.cancelled
		return status.Error(codes.Canceled, "context canceled")
	}
	g.sent <- req
	return nil
}

func (g *fakeGuest) CloseSend() error {
	g.closed.Store(true)
	return nil
}

func (g *fakeGuest) cancel() { g.once.Do(func() { close(g.cancelled) }) }

func (g *fakeGuest) frame(f *terminalv1.ServerFrame) {
	g.msgs <- guestRecv{resp: &guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Frame{Frame: f}}}
}

func (g *fakeGuest) report(r *guestv1.SessionReport) {
	g.msgs <- guestRecv{resp: &guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Report{Report: r}}}
}

func (g *fakeGuest) end(err error) { g.msgs <- guestRecv{err: err} }

// fakeClient is wb's side: the test feeds requests, and closing reqs
// ends wb's stream.
type fakeClient struct {
	reqs chan *hostdv1.SessionRequest
	sent chan *hostdv1.SessionResponse
}

func (c *fakeClient) Recv() (*hostdv1.SessionRequest, error) {
	req, ok := <-c.reqs
	if !ok {
		return nil, io.EOF
	}
	return req, nil
}

func (c *fakeClient) Send(resp *hostdv1.SessionResponse) error {
	c.sent <- resp
	return nil
}

// fakeAfter holds EndingWait and AckWait until the test fires them, and
// fires every other wait at once. It records the waits asked for.
type fakeAfter struct {
	mu     sync.Mutex
	asked  []time.Duration
	ending chan time.Time
	ack    chan time.Time
}

func (a *fakeAfter) after(d time.Duration) <-chan time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked = append(a.asked, d)
	if d == EndingWait {
		return a.ending
	}
	if d == AckWait {
		return a.ack
	}
	ch := make(chan time.Time, 1)
	ch <- time.Time{}
	return ch
}

func (a *fakeAfter) askedFor(d time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(a.asked, d)
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type relayTest struct {
	relay  *Relay
	guest  *fakeGuest
	client *fakeClient
	after  *fakeAfter
	down   chan struct{}
	// clientDone is wb's stream's context's Done.
	clientDone chan struct{}
	logs       *syncBuffer
	ending     atomic.Int32
	out        chan Outcome
}

func startRelay(t *testing.T) *relayTest {
	t.Helper()
	rt := &relayTest{
		guest:      newFakeGuest(),
		client:     &fakeClient{reqs: make(chan *hostdv1.SessionRequest), sent: make(chan *hostdv1.SessionResponse, 64)},
		after:      &fakeAfter{ending: make(chan time.Time, 1), ack: make(chan time.Time, 1)},
		down:       make(chan struct{}),
		clientDone: make(chan struct{}),
		logs:       &syncBuffer{},
		out:        make(chan Outcome, 1),
	}
	rt.relay = &Relay{
		ID: "s1", Slot: "work", ProjectID: "p", Generation: 1, Client: rt.client, Guest: rt.guest,
		Cancel: rt.guest.cancel, Down: rt.down, ClientDone: rt.clientDone, Checker: shells.NewChecker(&terminalv1.Setup{Interactive: true}),
		OnEnding: func() { rt.ending.Add(1) }, Log: slog.New(slog.NewJSONHandler(rt.logs, nil)), After: rt.after.after,
	}
	go func() { rt.out <- rt.relay.Run() }()
	t.Cleanup(func() {
		select {
		case <-rt.client.reqs:
		default:
			close(rt.client.reqs)
		}
	})
	return rt
}

func (rt *relayTest) outcome(t *testing.T) Outcome {
	t.Helper()
	select {
	case o := <-rt.out:
		return o
	case <-time.After(5 * time.Second):
		t.Fatal("the relay didn't end")
		return Outcome{}
	}
}

// toGuest returns the next message wb-guestd got.
func (rt *relayTest) toGuest(t *testing.T) *guestv1.SessionRequest {
	t.Helper()
	select {
	case r := <-rt.guest.sent:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("wb-guestd got nothing")
		return nil
	}
}

func output(s string) *terminalv1.ServerFrame {
	return &terminalv1.ServerFrame{Frame: &terminalv1.ServerFrame_Output{Output: &terminalv1.Output{Stream: terminalv1.Stream_STREAM_STDOUT, Data: []byte(s)}}}
}

func wantRule(t *testing.T, o Outcome, rule string) {
	t.Helper()
	if o.Failure == nil || o.Failure.Rule != rule || o.Report != nil {
		t.Fatalf("outcome %+v, failure %+v, want rule %s", o, o.Failure, rule)
	}
}

// TestSessionRelayReport (C09 "Session lifecycle"): output reaches wb,
// and an accepted report ends the relay. The ack goes after it, and
// closes the guest stream's send side.
func TestSessionRelayReport(t *testing.T) {
	rt := startRelay(t)
	rt.guest.frame(output("hi"))
	if got := (<-rt.client.sent).GetFrame().GetOutput().GetData(); string(got) != "hi" {
		t.Fatalf("wb got %q", got)
	}
	rt.guest.report(report("s1", code(3), wipNone, nil))
	o := rt.outcome(t)
	if o.Failure != nil || o.Report.Exit.GetCode() != 3 || o.Report.WIP != state.WIPNone {
		t.Fatalf("outcome %+v %+v", o, o.Failure)
	}
	if err := rt.relay.Ack(); err != nil {
		t.Fatal(err)
	}
	if ack := rt.toGuest(t).GetAck(); ack.GetSessionId() != "s1" || !rt.guest.closed.Load() {
		t.Fatalf("ack %v, closed %v", ack, rt.guest.closed.Load())
	}
	if rt.ending.Load() != 0 {
		t.Fatal("ending without a hangup")
	}
}

// TestSessionRelayClientClose (C09 "Session lifecycle"): wb's closed
// stream has wb-guestd hang up the session, which then is ending, and
// its report ends it.
func TestSessionRelayClientClose(t *testing.T) {
	rt := startRelay(t)
	close(rt.client.reqs)
	if rt.toGuest(t).GetFrame().GetHangup() == nil {
		t.Fatal("no hangup sent")
	}
	rt.guest.report(report("s1", signal(1), wipPushed, cleanup(clean, 0)))
	o := rt.outcome(t)
	if o.Failure != nil || o.Report.Exit.GetSignal() != 1 || o.Report.Cleanup == nil {
		t.Fatalf("outcome %+v", o)
	}
	if rt.ending.Load() != 1 {
		t.Fatalf("ending called %d times", rt.ending.Load())
	}
	if !strings.Contains(rt.logs.String(), `"rule":"session-hangup"`) {
		t.Fatalf("log: %s", rt.logs.String())
	}
}

// TestSessionRelayHangupFrame: wb's hangup frame, which it sends on its
// SIGHUP, has wb-guestd hang up the session.
func TestSessionRelayHangupFrame(t *testing.T) {
	rt := startRelay(t)
	rt.client.reqs <- &hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: hangupFrame}}
	if rt.toGuest(t).GetFrame().GetHangup() == nil {
		t.Fatal("no hangup sent")
	}
	rt.guest.report(report("s1", code(0), wipNone, nil))
	if o := rt.outcome(t); o.Failure != nil {
		t.Fatalf("failure %+v", o.Failure)
	}
}

// TestSessionRelayEndingTimeout (C09 "Session lifecycle"): a guest that
// sends no report within EndingWait of the hangup has its stream
// cancelled, and the session ends as a failure.
func TestSessionRelayEndingTimeout(t *testing.T) {
	rt := startRelay(t)
	close(rt.client.reqs)
	rt.toGuest(t)
	for deadline := time.Now().Add(5 * time.Second); !rt.after.askedFor(EndingWait); {
		if time.Now().After(deadline) {
			t.Fatal("the relay didn't start the ending wait")
		}
		time.Sleep(time.Millisecond)
	}
	rt.after.ending <- time.Time{}
	wantRule(t, rt.outcome(t), RuleEndingTimeout)
	select {
	case <-rt.guest.cancelled:
	default:
		t.Fatal("the stream wasn't cancelled")
	}
}

// TestSessionRelayFrameOutOfBounds (C09 "Session lifecycle"): an exit
// frame, a failure frame, an oversized output frame or an empty message
// ends the session with guest-session-frame. The relay hangs the session
// up, and a later report doesn't change the end, and isn't taken.
func TestSessionRelayFrameOutOfBounds(t *testing.T) {
	for name, msg := range map[string]*guestv1.SessionResponse{
		"exit frame": {Msg: &guestv1.SessionResponse_Frame{Frame: &terminalv1.ServerFrame{
			Frame: &terminalv1.ServerFrame_Exit{Exit: code(0)},
		}}},
		"failure frame": {Msg: &guestv1.SessionResponse_Frame{Frame: &terminalv1.ServerFrame{
			Frame: &terminalv1.ServerFrame_Failure{Failure: &terminalv1.Failure{Rule: "x", Message: "y"}},
		}}},
		"oversized output": {Msg: &guestv1.SessionResponse_Frame{Frame: output(strings.Repeat("a", shells.MaxFrameData+1))}},
		"empty":            {},
	} {
		t.Run(name, func(t *testing.T) {
			rt := startRelay(t)
			rt.guest.msgs <- guestRecv{resp: msg}
			if rt.toGuest(t).GetFrame().GetHangup() == nil {
				t.Fatal("no hangup sent")
			}
			rt.guest.report(report("s1", code(0), wipNone, nil))
			wantRule(t, rt.outcome(t), RuleFrame)
			if len(rt.client.sent) != 0 {
				t.Fatal("wb got a frame")
			}
		})
	}
}

// TestSessionRelayAfterFailure: past shells.MaxAfterLast frames after a
// failure, the relay cancels the guest stream.
func TestSessionRelayAfterFailure(t *testing.T) {
	rt := startRelay(t)
	rt.guest.msgs <- guestRecv{resp: &guestv1.SessionResponse{}}
	for range shells.MaxAfterLast + 1 {
		rt.guest.frame(output("x"))
	}
	wantRule(t, rt.outcome(t), RuleFrame)
	select {
	case <-rt.guest.cancelled:
	default:
		t.Fatal("the stream wasn't cancelled")
	}
}

// TestSessionRelayBadReport (C09 "Session lifecycle"): a report out of
// its bounds ends the session with its rule.
func TestSessionRelayBadReport(t *testing.T) {
	rt := startRelay(t)
	rt.guest.report(report("s1", code(256), wipNone, nil))
	wantRule(t, rt.outcome(t), RuleExitStatus)
}

// TestSessionRelayStreamEnds: a guest stream that ends before the guest
// sent anything is a refused start, one that ends after is closed, and
// one that ends with the link down is lost.
func TestSessionRelayStreamEnds(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		rt := startRelay(t)
		rt.guest.end(status.Error(codes.PermissionDenied, "no\x1b[2J"))
		o := rt.outcome(t)
		wantRule(t, o, RuleRefused)
		if strings.Contains(o.Failure.Message, "\x1b") {
			t.Fatalf("guest text in %q", o.Failure.Message)
		}
	})
	t.Run("closed", func(t *testing.T) {
		rt := startRelay(t)
		rt.guest.frame(output("x"))
		rt.guest.end(io.EOF)
		wantRule(t, rt.outcome(t), RuleClosed)
	})
	t.Run("lost", func(t *testing.T) {
		rt := startRelay(t)
		close(rt.down)
		rt.guest.end(status.Error(codes.Unavailable, "gone"))
		o := rt.outcome(t)
		wantRule(t, o, RuleLinkLost)
		if !o.Lost {
			t.Fatal("not lost")
		}
	})
}

// waitAsked waits until the relay asked for a wait of d.
func (rt *relayTest) waitAsked(t *testing.T, d time.Duration) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !rt.after.askedFor(d); {
		if time.Now().After(deadline) {
			t.Fatalf("the relay didn't start the wait of %s", d)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestSessionRelayGuestStopsReading (C09 "Session lifecycle"): with a
// guest that stopped reading, a send of wb's frame waits on flow control,
// so wb's close shows only in its stream's context. The relay takes it
// as the hangup, starts the ending wait, and past it cancels the stream,
// which frees the send.
func TestSessionRelayGuestStopsReading(t *testing.T) {
	rt := startRelay(t)
	rt.guest.stalled.Store(true)
	rt.client.reqs <- &hostdv1.SessionRequest{Msg: &hostdv1.SessionRequest_Frame{Frame: &terminalv1.ClientFrame{
		Frame: &terminalv1.ClientFrame_Input{Input: []byte("hi")},
	}}}
	close(rt.clientDone)
	rt.waitAsked(t, EndingWait)
	if rt.ending.Load() != 1 {
		t.Fatalf("ending called %d times", rt.ending.Load())
	}
	rt.after.ending <- time.Time{}
	wantRule(t, rt.outcome(t), RuleEndingTimeout)
}

// TestSessionRelayAckBounded (C09 "Session lifecycle"): an ack to a
// guest that stopped reading waits at most AckWait. Then the relay
// cancels the stream, which frees the send, and Ack fails.
func TestSessionRelayAckBounded(t *testing.T) {
	rt := startRelay(t)
	rt.guest.report(report("s1", code(0), wipNone, nil))
	if o := rt.outcome(t); o.Report == nil {
		t.Fatalf("outcome %+v", o)
	}
	rt.guest.stalled.Store(true)
	rt.after.ack <- time.Time{}
	if err := rt.relay.Ack(); err == nil {
		t.Fatal("the ack to a stalled guest didn't fail")
	}
	select {
	case <-rt.guest.cancelled:
	default:
		t.Fatal("the stream wasn't cancelled")
	}
}

// TestSessionRelayLostAfterFailure: a link that drops after a failure
// leaves the failure's rule as the end, and the session lost.
func TestSessionRelayLostAfterFailure(t *testing.T) {
	rt := startRelay(t)
	rt.guest.msgs <- guestRecv{resp: &guestv1.SessionResponse{}}
	rt.toGuest(t)
	close(rt.down)
	rt.guest.end(status.Error(codes.Unavailable, "gone"))
	o := rt.outcome(t)
	wantRule(t, o, RuleFrame)
	if !o.Lost {
		t.Fatal("not lost")
	}
}
