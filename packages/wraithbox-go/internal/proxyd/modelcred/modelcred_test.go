package modelcred

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/secretstore"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/handoff"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/placeholder"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// TestNewRefuses: New refuses a config with no store, no book, no
// binding, a binding name that isn't a store item part, a repeated name
// or kind, or an unknown kind.
func TestNewRefuses(t *testing.T) {
	e := newEnv(t)
	oauthKind := egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN
	for _, tc := range []struct {
		name string
		cfg  Config
	}{
		{"no store", Config{Book: e.book, Bindings: testBindings}},
		{"no book", Config{Store: e.store, Bindings: testBindings}},
		{"no binding", Config{Store: e.store, Book: e.book}},
		{"bad name", Config{Store: e.store, Book: e.book, Bindings: []Binding{{Name: "a/b", Kind: oauthKind}}}},
		{"repeated name", Config{Store: e.store, Book: e.book, Bindings: []Binding{
			{Name: oauth, Kind: oauthKind}, {Name: oauth, Kind: egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY},
		}}},
		{"repeated kind", Config{Store: e.store, Book: e.book, Bindings: []Binding{
			{Name: oauth, Kind: oauthKind}, {Name: apiKeyBn, Kind: oauthKind},
		}}},
		{"unknown kind", Config{Store: e.store, Book: e.book, Bindings: []Binding{
			{Name: oauth, Kind: egressv1.CredentialKind_CREDENTIAL_KIND_UNSPECIFIED},
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg); err == nil {
				t.Fatal("New took the config")
			}
		})
	}
}

// TestNewRefusesMoreBindingsThanAStoreFetched: more bindings than one
// StoreFetched can name are refused before any is checked, so no answer
// can need a StoreFetched egressmsg refuses.
func TestNewRefusesMoreBindingsThanAStoreFetched(t *testing.T) {
	e := newEnv(t)
	var bs []Binding
	for i := range egressmsg.MaxStoreFetches + 1 {
		bs = append(bs, Binding{Name: fmt.Sprintf("binding-%d", i), Kind: egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN})
	}
	_, err := New(Config{Store: e.store, Book: e.book, Bindings: bs})
	if err == nil || !strings.Contains(err.Error(), "a StoreFetched takes at most 8") {
		t.Fatalf("New: %v, want the StoreFetched bound", err)
	}
	if _, err := New(Config{Store: e.store, Book: e.book, Bindings: testBindings}); err != nil {
		t.Fatal(err)
	}
}

// TestUnknownBinding: a request or a set that names a binding that isn't
// the model credential's is refused, with no reply and no store read.
func TestUnknownBinding(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	a := e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: "github-token"})
	if a.Err == nil || len(a.Replies) != 0 || a.Hold != nil {
		t.Fatalf("request answer %+v, want a refusal alone", a)
	}
	a = e.h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "work", Binding: "github-token", Placeholders: []string{"x"}})
	if a.Err == nil || len(a.Replies) != 0 {
		t.Fatalf("set answer %+v, want a refusal alone", a)
	}
	if e.book.Set("work", "github-token") != nil {
		t.Fatal("the Book kept a set for an unknown binding")
	}
}

// TestStoreFetched: a request and a hand-back each start their answer
// with a StoreFetched that names each binding fetched with its outcome,
// a refused or failed fetch too, and log each fetch with its decision
// and rule, never a value (S15-03-access-rules, rule 6; SEC10-audit).
func TestStoreFetched(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) *env
		// want is the rule of each binding's fetch, oauth then apiKeyBn.
		want [2]string
		// notRead is how many fetches of an answer were refused or failed.
		notRead int
	}{
		{"read and not found", stored(oauth, token), [2]string{"", egressmsg.RuleStoreItemNotFound}, 0},
		{"both read", stored(oauth, token, apiKeyBn, apiKey), [2]string{"", ""}, 0},
		{"neither", stored(), [2]string{egressmsg.RuleStoreItemNotFound, egressmsg.RuleStoreItemNotFound}, 0},
		{
			"locked", func(t *testing.T) *env {
				e := stored(oauth, token)(t)
				e.fetchStatus(oauth, -25308)
				return e
			},
			[2]string{egressmsg.RulePlaceholderStoreLocked, egressmsg.RuleStoreItemNotFound},
			1,
		},
		{
			"read failed", func(t *testing.T) *env {
				e := stored(apiKeyBn, apiKey)(t)
				e.fetchStatus(apiKeyBn, statusReadFailed)
				return e
			},
			[2]string{egressmsg.RuleStoreItemNotFound, egressmsg.RulePlaceholderStoreReadFailed},
			1,
		},
		{
			// wb-proxyd doesn't hold the binding group, so the store's
			// own check refuses each fetch before the backend runs.
			"refused", newRefusingEnv,
			[2]string{string(storeitem.RuleGroupMismatch), string(storeitem.RuleGroupMismatch)},
			2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.setup(t)
			good, err := placeholder.Draw(rand.Reader, []byte(token))
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range []handoff.PlaceholderAnswer{
				e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "isolated", Binding: oauth}),
				e.h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "isolated", Binding: oauth, Placeholders: []string{good}}),
			} {
				fs, _ := afterFetched(t, a, "isolated")
				requireFetches(t, fs, tc.want)
			}
			requireFetchLogs(t, e.logs.String(), tc.want, tc.notRead)
		})
	}
}

// requireFetches checks that fs names the OAuth binding and then the API
// key binding, with the rules in want.
func requireFetches(t *testing.T, fs []*egressv1.StoreFetch, want [2]string) {
	t.Helper()
	if len(fs) != 2 || fs[0].GetBinding() != oauth || fs[1].GetBinding() != apiKeyBn ||
		fs[0].GetRule() != want[0] || fs[1].GetRule() != want[1] {
		t.Fatalf("fetches %v, want %s %q and %s %q", fs, oauth, want[0], apiKeyBn, want[1])
	}
}

// requireFetchLogs checks the log of a request and a hand-back: a log
// record of each of their 4 fetches, notRead of them per answer logged
// with decision refuse or fail, each rule in want with its decision,
// and no secret.
func requireFetchLogs(t *testing.T, logs string, want [2]string, notRead int) {
	t.Helper()
	if n := strings.Count(logs, `msg="binding fetched"`); n != 4 {
		t.Fatalf("%d fetch log records, want 4:\n%s", n, logs)
	}
	n := strings.Count(logs, `msg="binding fetched" decision=fail`) + strings.Count(logs, `msg="binding fetched" decision=refuse`)
	if n != 2*notRead {
		t.Fatalf("%d refused or failed fetch log records, want %d:\n%s", n, 2*notRead, logs)
	}
	for _, r := range want {
		rule, decision := egressmsg.FetchOutcome(r)
		if !strings.Contains(logs, "decision="+decision+" rule="+rule+" vm=isolated") {
			t.Fatalf("log lacks a fetch with decision %s and rule %s:\n%s", decision, rule, logs)
		}
	}
	requireNoSecret(t, map[string]string{"the log": logs}, token, apiKey)
}

// TestUnavailableNamesAsked: a PlaceholderUnavailable names the binding
// the request asked for, and a record names the binding whose item
// exists.
func TestUnavailableNamesAsked(t *testing.T) {
	e := newEnv(t)
	a := e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: apiKeyBn})
	_, replies := afterFetched(t, a, "work")
	u := replies[0].GetPlaceholderUnavailable()
	if u.GetBinding() != apiKeyBn || u.GetRule() != egressmsg.RuleModelCredentialMissing || a.Hold != nil {
		t.Fatalf("answer %+v", a)
	}
	e.set(oauth, token)
	a = e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: apiKeyBn})
	_, replies = afterFetched(t, a, "work")
	if r := replies[0].GetPlaceholderRecord(); r.GetBinding() != oauth || !maps.Equal(a.Hold, map[string]bool{"work": false}) {
		t.Fatalf("answer %+v, want a record of %s that releases the VM", a, oauth)
	}
	e.remove(oauth)
	e.fetchStatus(apiKeyBn, statusReadFailed)
	a = e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth})
	_, replies = afterFetched(t, a, "work")
	if u := replies[0].GetPlaceholderUnavailable(); u.GetBinding() != oauth || u.GetRule() != egressmsg.RulePlaceholderStoreReadFailed {
		t.Fatalf("answer %+v, want store-read-failed naming %s", a, oauth)
	}
}

// TestDrawFailed: a draw that fails answers placeholder-draw-failed and
// holds the VM, and the next request whose draw works releases it
// (S09-05-credentials, "Model credential").
func TestDrawFailed(t *testing.T) {
	e := newEnvWith(t, io.MultiReader(bytes.NewReader(hmacKey), iotest.ErrReader(errors.New("no entropy"))))
	e.set(oauth, token)
	a := e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth})
	_, replies := afterFetched(t, a, "work")
	u := replies[0].GetPlaceholderUnavailable()
	if u.GetRule() != egressmsg.RulePlaceholderDrawFailed || !maps.Equal(a.Hold, map[string]bool{"work": true}) || a.Err != nil {
		t.Fatalf("answer %+v, want placeholder-draw-failed and a hold", a)
	}
	if !strings.Contains(e.logs.String(), "rule="+egressmsg.RulePlaceholderDrawFailed) {
		t.Fatalf("log lacks the rule:\n%s", e.logs.String())
	}
	requireNoSecret(t, map[string]string{"the log": e.logs.String()}, token)
}

// TestHandBackEvent: a set with a discard gets one event with the
// counts and a fresh record, and neither the event nor the log holds the
// credential (S09-05-credentials, "Checked when handed back").
func TestHandBackEvent(t *testing.T) {
	e := newEnv(t)
	e.set(oauth, token)
	a := e.h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "work", Binding: oauth, Placeholders: []string{token[13:53]}})
	_, replies := afterFetched(t, a, "work")
	if len(replies) != 1 || replies[0].GetPlaceholderRecord().GetPlaceholder() == "" || a.Hold != nil {
		t.Fatalf("answer %+v, want a fresh record", a)
	}
	want := []Event{{VM: "work", Binding: oauth, Rule: "placeholder-invalid", Substring: 1, Fresh: true}}
	if got := e.audit.all(); !slices.Equal(got, want) {
		t.Fatalf("events %+v, want %+v", got, want)
	}
	requireNoSecret(t, map[string]string{"the log": e.logs.String(), "an event": eventsText(e.audit.all())}, token)
}

// keepStore is a Store that keeps every value it returns, so a test can
// check they were zeroed.
type keepStore struct {
	secretstore.Store
	mu   sync.Mutex
	kept [][]byte
}

func (s *keepStore) Fetch(ctx context.Context, item storeitem.Name, role storeitem.Role) ([]byte, error) {
	v, err := s.Store.Fetch(ctx, item, role)
	s.mu.Lock()
	s.kept = append(s.kept, v)
	s.mu.Unlock()
	return v, err
}

// TestValuesZeroed: every credential fetched for a message is zeroed
// when the message's work ends, whatever the answer
// (S15-03-access-rules, rule 3).
func TestValuesZeroed(t *testing.T) {
	e := newEnv(t)
	keep := &keepStore{Store: e.store}
	h, err := New(Config{Store: keep, Book: e.book, Bindings: testBindings, Log: e.log})
	if err != nil {
		t.Fatal(err)
	}
	e.set(oauth, token)
	h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth})
	h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "work", Binding: oauth, Placeholders: []string{token[13:53]}})
	e.set(apiKeyBn, apiKey)
	h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth})
	e.fetchStatus(apiKeyBn, -25308)
	h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth})
	n := 0
	for _, v := range keep.kept {
		if len(v) == 0 {
			continue
		}
		n++
		if slices.ContainsFunc(v, func(b byte) bool { return b != 0 }) {
			t.Fatal("a fetched credential wasn't zeroed")
		}
	}
	if n < 5 {
		t.Fatalf("%d values fetched, want at least 5", n)
	}
}

// TestDiscardWithoutDraw: a hand-back that discards a placeholder and
// draws none in its place holds the VM, as a failed draw does: with the
// store locked, and with the binding's item missing while the other
// kind's exists. A later request that gets a placeholder releases it.
func TestDiscardWithoutDraw(t *testing.T) {
	good, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		setup func(e *env)
		// fix makes the store answer the next request.
		fix func(e *env)
	}{
		{"locked", func(e *env) { e.set(oauth, token); e.fetchStatus(oauth, -25308) }, func(e *env) { e.fetchStatus(oauth, 0) }},
		{"item missing", func(e *env) { e.set(apiKeyBn, apiKey) }, func(e *env) { e.remove(apiKeyBn); e.set(oauth, token) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			tc.setup(e)
			a := e.h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "work", Binding: oauth, Placeholders: []string{"short", good}})
			if _, replies := afterFetched(t, a, "work"); len(replies) != 0 || !maps.Equal(a.Hold, map[string]bool{"work": true}) {
				t.Fatalf("answer %+v, want a hold and no record", a)
			}
			if got := e.audit.all(); len(got) != 1 || got[0].Form != 1 || got[0].Fresh {
				t.Fatalf("events %+v", got)
			}
			tc.fix(e)
			if a := e.h.Request(t.Context(), &egressv1.PlaceholderRequest{Vm: "work", Binding: oauth}); !maps.Equal(a.Hold, map[string]bool{"work": false}) {
				t.Fatalf("request answer %+v, want a release", a)
			}
		})
	}
}

// TestValidSetNoHold: a valid set handed back while the store is locked
// neither holds nor releases the VM.
func TestValidSetNoHold(t *testing.T) {
	e := newEnv(t)
	e.fetchStatus(oauth, -25308)
	good, err := placeholder.Draw(rand.Reader, []byte(token))
	if err != nil {
		t.Fatal(err)
	}
	a := e.h.HandBack(t.Context(), &egressv1.PlaceholderSet{Vm: "work", Binding: oauth, Placeholders: []string{good}})
	if _, replies := afterFetched(t, a, "work"); len(replies) != 0 || a.Hold != nil || !e.book.Unchecked("work", oauth) {
		t.Fatalf("answer %+v, unchecked %v", a, e.book.Unchecked("work", oauth))
	}
}
