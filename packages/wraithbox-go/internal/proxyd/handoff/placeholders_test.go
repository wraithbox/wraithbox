package handoff

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
)

// holdFixture is the work VM with a hand-off socket and two open
// streams, on a receiver whose control channel keeps what it sends.
type holdFixture struct {
	r     *Receiver
	ctl   *ctlConn
	st    *vmState
	sock  *socket
	peers []net.Conn
}

func newHoldFixture(t *testing.T) *holdFixture {
	t.Helper()
	r, _ := logReceiver(t)
	f := &holdFixture{r: r, ctl: &ctlConn{}}
	r.ctl = f.ctl
	f.st = r.vm("work")
	f.sock = newSocket(r, f.st, 1, 7, &ctlConn{})
	f.st.sock = f.sock
	for i := range 2 {
		c, peer := net.Pipe()
		s := &Stream{VM: "work", Generation: 1, ID: uint64(i + 1), Conn: c, sock: f.sock}
		f.sock.streams[s] = struct{}{}
		f.peers = append(f.peers, peer)
	}
	return f
}

func unavailableMsg(rule string) *egressv1.ProxydToHostd {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PlaceholderUnavailable{
		PlaceholderUnavailable: &egressv1.PlaceholderUnavailable{Vm: "work", Binding: "claude-oauth-token", Rule: rule},
	}}
}

// TestPlaceholderHold: an answer whose draw failed resets the VM's open
// streams, each logged with placeholder-held, and holds the VM, so
// decideStream refuses its new streams (TestDecideStream). Its reply
// still goes to wb-hostd. A later answer with a placeholder releases
// it, also one on another VM's worker, and a stop's Forget does too.
func TestPlaceholderHold(t *testing.T) {
	f := newHoldFixture(t)
	f.r.answerPlaceholder("work", PlaceholderAnswer{
		Hold: map[string]bool{"work": true}, Replies: []*egressv1.ProxydToHostd{unavailableMsg(egressmsg.RulePlaceholderDrawFailed)},
	})
	if !f.st.held {
		t.Fatal("the VM isn't held after a failed draw")
	}
	if len(f.sock.streams) != 0 {
		t.Fatalf("%d streams still open on a held VM", len(f.sock.streams))
	}
	for i, p := range f.peers {
		if _, err := p.Read(make([]byte, 1)); err == nil {
			t.Fatalf("stream %d still open", i+1)
		}
	}
	msgs := f.ctl.messages(t)
	if len(msgs) != 1 || msgs[0].GetPlaceholderUnavailable().GetRule() != egressmsg.RulePlaceholderDrawFailed {
		t.Fatalf("sent %v, want the PlaceholderUnavailable", msgs)
	}

	f.r.answerPlaceholder("work", PlaceholderAnswer{})
	if !f.st.held {
		t.Fatal("an answer with neither Hold nor Release ended the hold")
	}
	f.r.answerPlaceholder("isolated", PlaceholderAnswer{Hold: map[string]bool{"work": false}})
	if f.st.held {
		t.Fatal("an answer with a placeholder left the VM held")
	}

	f.r.answerPlaceholder("isolated", PlaceholderAnswer{Hold: map[string]bool{"work": true}})
	if !f.st.held {
		t.Fatal("another VM's answer didn't hold the VM")
	}
	forgot := &fakePlaceholders{}
	f.r.cfg.Placeholders = forgot
	f.r.forgetPlaceholders("work")
	if f.st.held || len(forgot.forgot) != 1 || forgot.forgot[0] != "work" {
		t.Fatalf("after the stop: held %v, forgot %v", f.st.held, forgot.forgot)
	}
}

// TestPlaceholderHoldLogged: the hold, each reset stream and the
// release are logged with placeholder-held and the decision.
func TestPlaceholderHoldLogged(t *testing.T) {
	r, logs := logReceiver(t)
	r.ctl = &ctlConn{}
	st := r.vm("work")
	sock := newSocket(r, st, 1, 7, &ctlConn{})
	st.sock = sock
	c, peer := net.Pipe()
	defer func() { _ = peer.Close() }()
	sock.streams[&Stream{VM: "work", Generation: 1, ID: 1, Conn: c, sock: sock}] = struct{}{}
	r.answerPlaceholder("work", PlaceholderAnswer{Hold: map[string]bool{"work": true}})
	r.answerPlaceholder("work", PlaceholderAnswer{Hold: map[string]bool{"work": false}})
	for _, want := range []string{
		`"rule":"placeholder-held","decision":"hold","vm":"work"`,
		`"rule":"placeholder-held","decision":"refuse","check":"placeholder-held","vm":"work","generation":1`,
		`"rule":"placeholder-held","decision":"release","vm":"work"`,
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log lacks %s:\n%s", want, logs.String())
		}
	}
}

// TestPlaceholderRefusal: an answer that refuses the message ends the
// control channel with placeholder-binding, and sends nothing.
func TestPlaceholderRefusal(t *testing.T) {
	r, logs := logReceiver(t)
	ctl := &ctlConn{}
	r.ctl = ctl
	r.answerPlaceholder("work", PlaceholderAnswer{
		Err:     errors.New("not a binding of the model credential"),
		Replies: []*egressv1.ProxydToHostd{unavailableMsg(egressmsg.RuleModelCredentialMissing)},
	})
	if !ctl.closed || r.controlCause() == nil || len(ctl.messages(t)) != 0 {
		t.Fatalf("closed %v, cause %v, sent %d", ctl.closed, r.controlCause(), len(ctl.messages(t)))
	}
	if !strings.Contains(logs.String(), `"check":"placeholder-binding"`) {
		t.Fatalf("log lacks the check:\n%s", logs.String())
	}
}

// TestPlaceholderReplyUnsent: a reply that can't be sent ends the
// control channel.
func TestPlaceholderReplyUnsent(t *testing.T) {
	r, _ := logReceiver(t)
	ctl := &ctlConn{err: errors.New("a full buffer")}
	r.ctl = ctl
	r.answerPlaceholder("work", PlaceholderAnswer{
		Replies: []*egressv1.ProxydToHostd{unavailableMsg(egressmsg.RulePlaceholderStoreLocked)},
	})
	if !ctl.closed || r.controlCause() == nil {
		t.Fatal("an unsent reply left the control channel open")
	}
}

// TestPlaceholderUnknownBinding: a placeholder message whose binding
// Known refuses is refused at once, before it is queued.
func TestPlaceholderUnknownBinding(t *testing.T) {
	r, logs := logReceiver(t)
	r.cfg.Placeholders = &fakePlaceholders{}
	req := &egressv1.PlaceholderRequest{Vm: "work", Binding: "github-token"}
	if err := r.placeholderRequest(t.Context(), req); err == nil {
		t.Fatal("a PlaceholderRequest with an unknown binding was taken")
	}
	if !strings.Contains(logs.String(), `"check":"placeholder-binding"`) {
		t.Fatalf("log lacks the check:\n%s", logs.String())
	}
	r, _ = logReceiver(t)
	r.cfg.Placeholders = &fakePlaceholders{}
	set := &egressv1.PlaceholderSet{Vm: "work", Binding: "github-token"}
	if err := r.placeholderSet(t.Context(), set); err == nil {
		t.Fatal("a PlaceholderSet with an unknown binding was taken")
	}
}

// TestPlaceholderNoHandler: with no Placeholders, a placeholder message
// is refused and ends the channel (SEC05-default-deny).
func TestPlaceholderNoHandler(t *testing.T) {
	r, logs := logReceiver(t)
	req := &egressv1.PlaceholderRequest{Vm: "work", Binding: "claude-oauth-token"}
	if err := r.placeholderRequest(t.Context(), req); err == nil {
		t.Fatal("a PlaceholderRequest with no handler was taken")
	}
	if !strings.Contains(logs.String(), "a message kind the receiver has no handler for") {
		t.Fatalf("refusal not logged:\n%s", logs.String())
	}
	r, _ = logReceiver(t)
	set := &egressv1.PlaceholderSet{Vm: "work", Binding: "claude-oauth-token"}
	if err := r.placeholderSet(t.Context(), set); err == nil {
		t.Fatal("a PlaceholderSet with no handler was taken")
	}
}

// fakePlaceholders records the VMs it forgot.
type fakePlaceholders struct {
	forgot []string
}

func (*fakePlaceholders) Known(binding string) bool { return binding == "claude-oauth-token" }

func (*fakePlaceholders) Request(context.Context, *egressv1.PlaceholderRequest) PlaceholderAnswer {
	return PlaceholderAnswer{}
}

func (*fakePlaceholders) HandBack(context.Context, *egressv1.PlaceholderSet) PlaceholderAnswer {
	return PlaceholderAnswer{}
}

func (f *fakePlaceholders) Forget(_ context.Context, vm string) { f.forgot = append(f.forgot, vm) }
