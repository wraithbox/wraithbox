//go:build unix

package modelcred

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/dnsname"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/egress"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/placeholder"
)

// The control loop tests run wb-proxyd's handoff.Receiver with this
// package's Handler, against a fake wb-hostd end and the store fake.
// ProxydStart's payload goes on an os.Pipe, which takes the read
// deadline egressmsg.ReadPayload sets on darwin and linux.

const testVersion = "1.2.3"

// hostd is the fake wb-hostd end of the control channel.
type hostd struct {
	t    *testing.T
	in   chan *fdchan.Message
	out  chan []byte
	done chan struct{}
	once sync.Once

	mu   sync.Mutex
	sent [][]byte
}

func (c *hostd) Send(b []byte, _ syscall.Conn) error {
	select {
	case <-c.done:
		return os.ErrClosed
	default:
	}
	b = slices.Clone(b)
	c.mu.Lock()
	c.sent = append(c.sent, b)
	c.mu.Unlock()
	c.out <- b
	return nil
}

func (c *hostd) Recv() (*fdchan.Message, error) {
	select {
	case m := <-c.in:
		return m, nil
	case <-c.done:
		return nil, os.ErrClosed
	}
}

func (c *hostd) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

// loop is a running control loop.
type loop struct {
	*env
	c      *hostd
	served chan error
}

// newLoop starts the receiver with e's Handler, exchanges the version
// records and sends ProxydStart.
func newLoop(t *testing.T, e *env) *loop {
	t.Helper()
	r, err := handoff.NewReceiver(handoff.Config{
		Version: testVersion, Handler: nopStreams{}, Wildcard: nopWildcard{},
		Placeholders: e.h, Log: e.log, LogWindow: time.Nanosecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	l := &loop{env: e, served: make(chan error, 1), c: &hostd{
		t: t, in: make(chan *fdchan.Message, 16), out: make(chan []byte, 64), done: make(chan struct{}),
	}}
	go func() { l.served <- r.Serve(context.Background(), l.c) }()
	t.Cleanup(func() {
		_ = l.c.Close()
		r.Close()
	})
	if got := l.recvRaw(); string(got) != string(hostversion.Record(testVersion)) {
		t.Fatal("wb-proxyd's first record isn't its version record")
	}
	l.c.in <- &fdchan.Message{Record: hostversion.Record(testVersion)}
	l.start()
	return l
}

// start sends ProxydStart with an empty payload on a pipe.
func (l *loop) start() {
	l.t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		l.t.Fatal(err)
	}
	if err := egressmsg.WritePayload(w, &egressv1.ProxydStartPayload{}); err != nil {
		l.t.Fatal(err)
	}
	_ = w.Close()
	l.send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_ProxydStart{ProxydStart: &egressv1.ProxydStart{}}}, r)
}

func (l *loop) send(m *egressv1.HostdToProxyd, f *os.File) {
	l.t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		l.t.Fatal(err)
	}
	l.c.in <- &fdchan.Message{Record: b, File: f}
}

func (l *loop) recvRaw() []byte {
	l.t.Helper()
	select {
	case b := <-l.c.out:
		return b
	case err := <-l.served:
		l.t.Fatalf("the control loop ended: %v\n%s", err, l.logs.String())
	case <-time.After(10 * time.Second):
		l.t.Fatalf("no message from wb-proxyd\n%s", l.logs.String())
	}
	return nil
}

// recv reads and checks one message, as wb-hostd does.
func (l *loop) recv() *egressv1.ProxydToHostd {
	l.t.Helper()
	m, ref := egressmsg.DecodeProxydToHostd(l.recvRaw(), false)
	if ref != nil {
		l.t.Fatalf("wb-proxyd sent a message wb-hostd refuses: %v", ref)
	}
	return m
}

// request sends a PlaceholderRequest for the VM's binding.
func (l *loop) request(vm, name string) {
	l.t.Helper()
	l.send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PlaceholderRequest{
		PlaceholderRequest: &egressv1.PlaceholderRequest{Vm: vm, Binding: name},
	}}, nil)
}

// waitFor waits until done reports true, as a message queued on a VM's
// worker runs after send returns.
func (l *loop) waitFor(what string, done func() bool) {
	l.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			l.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// handBack sends the work VM's PlaceholderSet of the OAuth binding.
func (l *loop) handBack(set ...string) {
	l.t.Helper()
	l.send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PlaceholderSet{
		PlaceholderSet: &egressv1.PlaceholderSet{Vm: "work", Binding: oauth, Placeholders: set},
	}}, nil)
}

// stop sends a stop's HandoffSocketEnd and reads its answer.
func (l *loop) stop(vm string) {
	l.t.Helper()
	l.send(&egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_HandoffSocketEnd{
		HandoffSocketEnd: &egressv1.HandoffSocketEnd{Vm: vm, Generation: 1, Number: 1, Stop: true},
	}}, nil)
	if l.recv().GetHandoffSocketEnded() == nil {
		l.t.Fatal("no HandoffSocketEnded")
	}
}

// record reads a PlaceholderRecord and checks its VM, binding and kind.
func (l *loop) record(vm, name string, kind egressv1.CredentialKind) string {
	l.t.Helper()
	m := l.recv()
	r := m.GetPlaceholderRecord()
	if r.GetVm() != vm || r.GetBinding() != name || r.GetKind() != kind {
		l.t.Fatalf("got %v, want a PlaceholderRecord of %s %s %v", m, vm, name, kind)
	}
	return r.GetPlaceholder()
}

// fetched reads the StoreFetched that starts the answer to a message of
// vm.
func (l *loop) fetched(vm string) {
	l.t.Helper()
	m := l.recv()
	if f := m.GetStoreFetched(); f == nil || f.GetVm() != vm || len(f.GetFetches()) != len(testBindings) {
		l.t.Fatalf("got %v, want a StoreFetched of %s with each binding", m, vm)
	}
}

// unavailable reads a PlaceholderUnavailable of the work VM's OAuth
// binding and checks its rule.
func (l *loop) unavailable(rule string) {
	l.t.Helper()
	m := l.recv()
	u := m.GetPlaceholderUnavailable()
	if u.GetVm() != "work" || u.GetBinding() != oauth || u.GetRule() != rule {
		l.t.Fatalf("got %v, want a PlaceholderUnavailable of work %s with %s", m, oauth, rule)
	}
}

// requireNoSecret searches every message wb-proxyd sent, its logs, its
// events and the store access records wb-hostd writes from its
// StoreFetched messages for the credentials and their HMACs.
func (l *loop) requireNoSecret(creds ...string) {
	l.t.Helper()
	l.c.mu.Lock()
	sent := slices.Clone(l.c.sent)
	l.c.mu.Unlock()
	var msgs strings.Builder
	for _, b := range sent {
		msgs.Write(b)
	}
	requireNoSecret(l.t, map[string]string{
		"a message to wb-hostd": msgs.String(), "the log": l.logs.String(), "an event": eventsText(l.audit.all()),
		"a store access record": l.storeRecords(sent),
	}, creds...)
}

// storeRecords returns, as JSON lines, the 3004 records wb-hostd writes
// from the StoreFetched messages among sent (S15-03-access-rules,
// rule 6). It fails the test when there is none.
func (l *loop) storeRecords(sent [][]byte) string {
	l.t.Helper()
	var out strings.Builder
	n := 0
	for _, b := range sent {
		m, ref := egressmsg.DecodeProxydToHostd(b, false)
		if ref != nil || m.GetStoreFetched() == nil {
			continue
		}
		recs, err := egress.StoreFetchRecords(m.GetStoreFetched(), m.GetStoreFetched().GetVm(), 1)
		if err != nil {
			l.t.Fatal(err)
		}
		for _, r := range recs {
			j, err := json.Marshal(r.Event)
			if err != nil {
				l.t.Fatal(err)
			}
			out.Write(j)
			out.WriteByte('\n')
			n++
		}
	}
	if n == 0 {
		l.t.Fatal("no store access record to search")
	}
	return out.String()
}

type nopStreams struct{}

func (nopStreams) HandleStream(s *handoff.Stream) { s.Reset() }

type nopWildcard struct{}

func (nopWildcard) RecordWildcardName(context.Context, string, dnsname.Name) error { return nil }

const (
	kindOAuth  = egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN
	kindAPIKey = egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY
)

// TestControlRecord: a PlaceholderRequest gets a PlaceholderRecord of
// the kind whose item exists, which names that binding whichever binding
// the request named, and a second request gets the same placeholder
// (C06-model-api, "Placeholders").
func TestControlRecord(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	l := newLoop(t, e)
	l.request("work", oauth)
	l.fetched("work")
	p := l.record("work", oauth, kindOAuth)
	if !egressmsg.ValidPlaceholder(p) || len(p) != len(token) || !strings.HasPrefix(p, "sk-ant-oat01-") {
		t.Fatalf("placeholder of %d bytes isn't of the credential's shape", len(p))
	}
	l.request("work", apiKeyBn)
	l.fetched("work")
	if again := l.record("work", oauth, kindOAuth); again != p {
		t.Fatal("a second request drew again for the same credential")
	}

	e.remove(oauth)
	e.set(apiKeyBn, apiKey)
	l.request("isolated", oauth)
	l.fetched("isolated")
	if k := l.record("isolated", apiKeyBn, kindAPIKey); k == p {
		t.Fatal("two VMs got one placeholder")
	}
	l.requireNoSecret(token, apiKey)
}

// TestControlUnavailable: a locked store, a failed read, both items and
// neither item each get a PlaceholderUnavailable with their rule, logged
// with it. A locked store comes before a failed read (S09-05-credentials,
// "Credential kinds"; S15-03-access-rules, rule 7).
func TestControlUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(e *env)
		rule  string
	}{
		{"locked", func(e *env) { e.set(oauth, token); e.fetchStatus(oauth, -25308) }, egressmsg.RulePlaceholderStoreLocked},
		{"read failed", func(e *env) { e.set(oauth, token); e.fetchStatus(oauth, statusReadFailed) }, egressmsg.RulePlaceholderStoreReadFailed},
		{"locked and failed", func(e *env) {
			e.fetchStatus(oauth, statusReadFailed)
			e.fetchStatus(apiKeyBn, -25308)
		}, egressmsg.RulePlaceholderStoreLocked},
		{"both", func(e *env) { e.set(oauth, token); e.set(apiKeyBn, apiKey) }, egressmsg.RuleModelCredentialAmbiguous},
		{"neither", func(*env) {}, egressmsg.RuleModelCredentialMissing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			tc.setup(e)
			l := newLoop(t, e)
			l.request("work", oauth)
			l.fetched("work")
			l.unavailable(tc.rule)
			if !strings.Contains(e.logs.String(), "rule="+tc.rule) {
				t.Fatalf("log lacks the rule:\n%s", e.logs.String())
			}
			if s := e.book.Set("work", oauth); s != nil {
				t.Fatal("a placeholder was drawn")
			}
			l.requireNoSecret(token, apiKey)
		})
	}
}

// TestControlChangedCredential: a changed credential gets a new
// placeholder, and the old one stays in the VM's set.
func TestControlChangedCredential(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	l := newLoop(t, e)
	l.request("work", oauth)
	l.fetched("work")
	first := l.record("work", oauth, kindOAuth)
	e.set(oauth, token[:len(token)-1]+"B")
	l.request("work", oauth)
	l.fetched("work")
	second := l.record("work", oauth, kindOAuth)
	if second == first {
		t.Fatal("a changed credential kept the placeholder")
	}
	if s := e.book.Set("work", oauth); !slices.Equal(s, []string{first, second}) {
		t.Fatalf("set %q, want the old and the new placeholder", s)
	}
	l.requireNoSecret(token, token[:len(token)-1]+"B")
}

// TestControlHandBack: a handed-back set with a short placeholder, one
// with a character outside the form, and one that is a substring of the
// credential has each discarded, a fresh one drawn and sent as a
// record, one log record with placeholder-invalid and the counts, and
// one 5019 event with placeholder-invalid that names the VM and the
// binding (S09-05-credentials, "Checked when handed back";
// C06-model-api, "Placeholders").
func TestControlHandBack(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	l := newLoop(t, e)
	good, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	short := "sk-ant-oat01-" + strings.Repeat("a", 31)
	outside := strings.Repeat("b", 40) + "_"
	substring := token[13 : 13+40]
	l.handBack(short, good, outside, substring)
	l.fetched("work")
	fresh := l.record("work", oauth, kindOAuth)
	if fresh == good || !egressmsg.ValidPlaceholder(fresh) {
		t.Fatal("no fresh placeholder")
	}
	if s := e.book.Set("work", oauth); !slices.Equal(s, []string{good, fresh}) {
		t.Fatalf("set %q, want the good one and the fresh one", s)
	}
	want := []Event{{VM: "work", Binding: oauth, Rule: placeholder.RuleInvalid, Form: 2, Substring: 1, Fresh: true}}
	if got := e.audit.all(); !slices.Equal(got, want) {
		t.Fatalf("events %+v, want %+v", got, want)
	}
	if n := strings.Count(e.logs.String(), "rule="+placeholder.RuleInvalid); n != 1 {
		t.Fatalf("%d log records with %s, want 1:\n%s", n, placeholder.RuleInvalid, e.logs.String())
	}
	// The fresh one was drawn for this credential, so a request reuses it.
	l.request("work", oauth)
	l.fetched("work")
	if p := l.record("work", oauth, kindOAuth); p != fresh {
		t.Fatal("a request after the hand-back drew again")
	}
	l.requireNoSecret(token)
	for _, p := range []string{short, outside, substring, good, fresh} {
		if strings.Contains(e.logs.String(), p) {
			t.Fatal("the log holds a placeholder")
		}
	}
}

// TestControlHandBackOtherCredential: a placeholder that is a substring
// of the VM's other binding credential is discarded too, and a valid
// set gets no record and no event.
func TestControlHandBackOtherCredential(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	e.set(apiKeyBn, apiKey)
	l := newLoop(t, e)
	good, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	l.handBack(good)
	l.fetched("work")
	l.handBack(apiKey[13:13+40], good)
	l.fetched("work")
	// The first set had nothing to send. The second's record is the
	// next message.
	l.record("work", oauth, kindOAuth)
	if got := e.audit.all(); len(got) != 1 || got[0].Substring != 1 {
		t.Fatalf("events %+v, want one with the substring check", got)
	}
	l.requireNoSecret(token, apiKey)
}

// TestControlHandBackLocked: a set handed back while the store is
// locked has its form checked alone, and nothing is drawn. Its
// substring check runs at the next request that reads the store, which
// sends the fresh one's record before the answer.
func TestControlHandBackLocked(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	e.fetchStatus(oauth, -25308)
	l := newLoop(t, e)
	good, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	substring := token[13 : 13+40]
	l.handBack(substring, "short", good)
	l.fetched("work")
	l.request("work", oauth)
	l.fetched("work")
	l.unavailable(egressmsg.RulePlaceholderStoreLocked)
	if got := e.audit.all(); len(got) != 1 || got[0].Form != 1 || got[0].Substring != 0 || got[0].Fresh {
		t.Fatalf("events %+v, want the form check alone and no draw", got)
	}

	e.fetchStatus(oauth, 0)
	l.request("work", oauth)
	l.fetched("work")
	fresh := l.record("work", oauth, kindOAuth)
	if p := l.record("work", oauth, kindOAuth); p != fresh {
		t.Fatal("the request's answer isn't the rechecked set's fresh placeholder")
	}
	if s := e.book.Set("work", oauth); !slices.Equal(s, []string{good, fresh}) {
		t.Fatalf("set %q after the recheck", s)
	}
	if got := e.audit.all(); len(got) != 2 || got[1].Substring != 1 || !got[1].Fresh {
		t.Fatalf("events %+v, want the recheck's", got)
	}
	l.requireNoSecret(token)
}

// TestControlCheckedAtOtherVM: a set handed back for one VM while the
// store is locked has its substring check run at another VM's request
// that reads the store, which sends the first VM's fresh record before
// its own answer (S09-05-credentials, "Checked when handed back").
func TestControlCheckedAtOtherVM(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	e.fetchStatus(oauth, -25308)
	l := newLoop(t, e)
	substring := token[13 : 13+40]
	l.handBack(substring)
	l.fetched("work")
	l.waitFor("work's hand-back", func() bool { return e.book.Unchecked("work", oauth) })
	e.fetchStatus(oauth, 0)
	l.request("isolated", oauth)
	l.fetched("isolated")
	fresh := l.record("work", oauth, kindOAuth)
	l.record("isolated", oauth, kindOAuth)
	if s := e.book.Set("work", oauth); !slices.Equal(s, []string{fresh}) {
		t.Fatalf("work's set %q, want the fresh one alone", s)
	}
	if got := e.audit.all(); len(got) != 1 || got[0].VM != "work" || got[0].Substring != 1 {
		t.Fatalf("events %+v", got)
	}
	l.requireNoSecret(token)
}

// TestControlStoredAfterHandBack: a credential stored after the
// hand-back that holds a kept placeholder has it discarded at the next
// request, and a fresh one drawn for it.
func TestControlStoredAfterHandBack(t *testing.T) {
	e := newEnv(t)
	l := newLoop(t, e)
	kept, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	l.handBack(kept)
	l.fetched("work")
	l.waitFor("work's hand-back", func() bool { return slices.Contains(e.book.Set("work", oauth), kept) })
	e.set(oauth, kept)
	l.request("work", oauth)
	l.fetched("work")
	fresh := l.record("work", oauth, kindOAuth)
	if p := l.record("work", oauth, kindOAuth); p != fresh || fresh == kept {
		t.Fatal("the request didn't answer with the fresh placeholder")
	}
	if s := e.book.Set("work", oauth); slices.Contains(s, kept) {
		t.Fatalf("set %q still holds the stored credential", s)
	}
	if got := e.audit.all(); len(got) != 1 || got[0].Substring != 1 || !got[0].Fresh {
		t.Fatalf("events %+v", got)
	}
}

// TestControlForgetAtStop: a stop's HandoffSocketEnd drops the VM's
// placeholders, so the next request draws a new one.
func TestControlForgetAtStop(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	l := newLoop(t, e)
	l.request("work", oauth)
	l.fetched("work")
	first := l.record("work", oauth, kindOAuth)
	l.stop("work")
	if s := e.book.Set("work", oauth); s != nil {
		t.Fatalf("set %q after the stop", s)
	}
	l.request("work", oauth)
	l.fetched("work")
	if p := l.record("work", oauth, kindOAuth); p == first {
		t.Fatal("a request after the stop reused the placeholder")
	}
}

// TestControlUnknownBinding: a message that names a binding that isn't
// the model credential's is refused, and the control channel ends.
func TestControlUnknownBinding(t *testing.T) {
	e := newEnv(t)
	l := newLoop(t, e)
	l.request("work", "github-token")
	select {
	case err := <-l.served:
		if err == nil {
			t.Fatal("the control loop ended with no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the control loop didn't end")
	}
	if !strings.Contains(e.logs.String(), "check="+string(handoff.CheckPlaceholderBinding)) {
		t.Fatalf("log lacks the check:\n%s", e.logs.String())
	}
}

// TestControlNoSecret: no credential byte and no HMAC of one leaves
// wb-proxyd in a message, a log record or an event, across requests, a
// changed credential, a hand-back with discards, a locked store and
// both items stored (C06-model-api, "Placeholders"; SEC04-no-guest-secrets,
// SEC12-least-privilege).
func TestControlNoSecret(t *testing.T) {
	e := newEnv(t)
	changed := token[:len(token)-2] + "ZZ"
	e.set(oauth, token)
	l := newLoop(t, e)
	l.request("work", oauth)
	l.fetched("work")
	l.record("work", oauth, kindOAuth)
	e.set(oauth, changed)
	l.request("work", oauth)
	l.fetched("work")
	l.record("work", oauth, kindOAuth)
	l.handBack(changed[13:13+40], "x")
	l.fetched("work")
	l.record("work", oauth, kindOAuth)
	e.fetchStatus(oauth, -25308)
	l.request("work", oauth)
	l.fetched("work")
	l.unavailable(egressmsg.RulePlaceholderStoreLocked)
	e.fetchStatus(oauth, 0)
	e.set(apiKeyBn, apiKey)
	l.request("work", oauth)
	l.fetched("work")
	l.unavailable(egressmsg.RuleModelCredentialAmbiguous)
	l.requireNoSecret(token, changed, apiKey)
}
