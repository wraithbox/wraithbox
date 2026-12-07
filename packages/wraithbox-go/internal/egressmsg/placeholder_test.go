package egressmsg

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

const (
	// phRandom is a placeholder random throughout, of the fewest
	// characters.
	phRandom = "aB3dE5gH7jK9mN1pQ3sT5vW7yZ9bC1dF"
	// phPrefixed is a placeholder with the model credential prefix.
	phPrefixed = "sk-ant-oat01-" + phRandom
	// testBinding is a binding name.
	testBinding = "claude-oauth-token"
)

func placeholderRequestMsg(vm, binding string) proto.Message {
	return &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PlaceholderRequest{PlaceholderRequest: &egressv1.PlaceholderRequest{Vm: vm, Binding: binding}}}
}

func placeholderSetMsg(vm, binding string, set ...string) proto.Message {
	return &egressv1.HostdToProxyd{Kind: &egressv1.HostdToProxyd_PlaceholderSet{PlaceholderSet: &egressv1.PlaceholderSet{Vm: vm, Binding: binding, Placeholders: set}}}
}

func placeholderRecordMsg(edit func(*egressv1.PlaceholderRecord)) proto.Message {
	m := &egressv1.PlaceholderRecord{Vm: "work", Binding: testBinding, Kind: egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN, Placeholder: phPrefixed}
	if edit != nil {
		edit(m)
	}
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PlaceholderRecord{PlaceholderRecord: m}}
}

func placeholderUnavailableMsg(rule string) proto.Message {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_PlaceholderUnavailable{PlaceholderUnavailable: &egressv1.PlaceholderUnavailable{
		Vm: "isolated", Binding: testBinding, Rule: rule,
	}}}
}

// TestDecodePlaceholderToProxyd: wb-proxyd's decoder takes a request
// and a set with a VM slot and a binding name and no descriptor, and
// leaves the form of each handed-back placeholder to wb-proxyd's own
// check (C06-model-api, "Placeholders").
func TestDecodePlaceholderToProxyd(t *testing.T) {
	runControl(t, func(b []byte, fd bool) *Refusal { _, r := DecodeHostdToProxyd(b, fd); return r }, []controlCase{
		{"request", placeholderRequestMsg("work", testBinding), false, ""},
		{"request with descriptor", placeholderRequestMsg("work", testBinding), true, CheckMessageForm},
		{"request build VM", placeholderRequestMsg(BuildVM, testBinding), false, CheckVMSlot},
		{"request no binding", placeholderRequestMsg("work", ""), false, CheckMessageForm},
		{"request uppercase binding", placeholderRequestMsg("work", "Claude"), false, CheckMessageForm},
		{"request binding with a slash", placeholderRequestMsg("work", "a/b"), false, CheckMessageForm},
		{"request long binding", placeholderRequestMsg("work", strings.Repeat("a", 65)), false, CheckMessageForm},
		{"set", placeholderSetMsg("isolated", testBinding, phRandom, phPrefixed), false, ""},
		{"set of bad placeholders", placeholderSetMsg("work", testBinding, "short", "with space and more than thirty-two characters"), false, ""},
		{"set of nine", placeholderSetMsg("work", testBinding, phRandom, phRandom, phRandom, phRandom, phRandom, phRandom, phRandom, phRandom, phRandom), false, ""},
		{"empty set", placeholderSetMsg("work", testBinding), false, CheckMessageForm},
		{"set with descriptor", placeholderSetMsg("work", testBinding, phRandom), true, CheckMessageForm},
		{"set bad VM", placeholderSetMsg("other", testBinding, phRandom), false, CheckVMSlot},
		{"set bad binding", placeholderSetMsg("work", "a.b", phRandom), false, CheckMessageForm},
	})
}

// TestDecodePlaceholderToHostd: wb-hostd's decoder refuses a record
// whose placeholder isn't of the placeholder form, which ends
// wb-proxyd as a malformed record (S04-08-records-and-bounds,
// "Placeholder records"), and an unavailable answer with another rule.
func TestDecodePlaceholderToHostd(t *testing.T) {
	ph := func(p string) func(*egressv1.PlaceholderRecord) {
		return func(m *egressv1.PlaceholderRecord) { m.Placeholder = p }
	}
	runControl(t, func(b []byte, fd bool) *Refusal { _, r := DecodeProxydToHostd(b, fd); return r }, []controlCase{
		{"record", placeholderRecordMsg(nil), false, ""},
		{"record random throughout", placeholderRecordMsg(ph(phRandom)), false, ""},
		{"record api key", placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) {
			m.Kind, m.Binding = egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY, "anthropic-api-key"
		}), false, ""},
		{"record longest", placeholderRecordMsg(ph(strings.Repeat("a", MaxPlaceholder))), false, ""},
		{"record with descriptor", placeholderRecordMsg(nil), true, CheckMessageForm},
		{"record bad VM", placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Vm = "" }), false, CheckVMSlot},
		{"record bad binding", placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Binding = "binding/x" }), false, CheckMessageForm},
		{"record no kind", placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Kind = 0 }), false, CheckMessageForm},
		{"record unknown kind", placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Kind = 3 }), false, CheckMessageForm},
		{"record short", placeholderRecordMsg(ph(phRandom[1:])), false, CheckMessageForm},
		{"record long", placeholderRecordMsg(ph(strings.Repeat("a", MaxPlaceholder+1))), false, CheckMessageForm},
		{"record underscore", placeholderRecordMsg(ph(phRandom + "_")), false, CheckMessageForm},
		{"record dash outside the prefix", placeholderRecordMsg(ph(phRandom + "-x")), false, CheckMessageForm},
		{"record prefix with a short random part", placeholderRecordMsg(ph("sk-ant-oat01-" + phRandom[1:])), false, CheckMessageForm},
		{"record empty", placeholderRecordMsg(ph("")), false, CheckMessageForm},
		{"unavailable locked", placeholderUnavailableMsg(RulePlaceholderStoreLocked), false, ""},
		{"unavailable read failed", placeholderUnavailableMsg(RulePlaceholderStoreReadFailed), false, ""},
		{"unavailable missing", placeholderUnavailableMsg(RuleModelCredentialMissing), false, ""},
		{"unavailable ambiguous", placeholderUnavailableMsg(RuleModelCredentialAmbiguous), false, ""},
		{"unavailable draw failed", placeholderUnavailableMsg(RulePlaceholderDrawFailed), false, ""},
		{"unavailable other rule", placeholderUnavailableMsg("store-item-not-found"), false, CheckMessageForm},
		{"unavailable no rule", placeholderUnavailableMsg(""), false, CheckMessageForm},
		{"unavailable with descriptor", placeholderUnavailableMsg(RuleModelCredentialMissing), true, CheckMessageForm},
	})
}

func fetch(binding, rule string) *egressv1.StoreFetch {
	return &egressv1.StoreFetch{Binding: binding, Rule: rule}
}

func storeFetchedMsg(vm string, fs ...*egressv1.StoreFetch) proto.Message {
	return &egressv1.ProxydToHostd{Kind: &egressv1.ProxydToHostd_StoreFetched{StoreFetched: &egressv1.StoreFetched{Vm: vm, Fetches: fs}}}
}

// TestDecodeStoreFetched: wb-hostd's decoder takes a StoreFetched of a
// VM slot with 1 to 8 fetches, each of a binding name once with a rule
// of a store fetch, and refuses every other form, so a record of a
// fetch names a real item and outcome (S15-03-access-rules, rule 6).
func TestDecodeStoreFetched(t *testing.T) {
	const other = "anthropic-api-key"
	nine := make([]*egressv1.StoreFetch, 9)
	for i := range nine {
		nine[i] = fetch(strings.Repeat("a", i+1), "")
	}
	runControl(t, func(b []byte, fd bool) *Refusal { _, r := DecodeProxydToHostd(b, fd); return r }, []controlCase{
		{"read", storeFetchedMsg("work", fetch(testBinding, "")), false, ""},
		{"read and missing", storeFetchedMsg("isolated", fetch(testBinding, ""), fetch(other, RuleStoreItemNotFound)), false, ""},
		{"locked", storeFetchedMsg("work", fetch(testBinding, RulePlaceholderStoreLocked)), false, ""},
		{"read failed", storeFetchedMsg("work", fetch(testBinding, RulePlaceholderStoreReadFailed)), false, ""},
		{"refused", storeFetchedMsg("work", fetch(testBinding, string(storeitem.RuleAccessUndeclared))), false, ""},
		{"refused, needs a team", storeFetchedMsg("work", fetch(testBinding, string(storeitem.RuleNeedsTeam))), false, ""},
		{"store rule of a write", storeFetchedMsg("work", fetch(testBinding, string(storeitem.RuleWriteFailed))), false, CheckMessageForm},
		{"eight", storeFetchedMsg("work", nine[:8]...), false, ""},
		{"nine", storeFetchedMsg("work", nine...), false, CheckMessageForm},
		{"none", storeFetchedMsg("work"), false, CheckMessageForm},
		{"binding twice", storeFetchedMsg("work", fetch(testBinding, ""), fetch(testBinding, RuleStoreItemNotFound)), false, CheckMessageForm},
		{"other rule", storeFetchedMsg("work", fetch(testBinding, RuleModelCredentialMissing)), false, CheckMessageForm},
		{"item name for a binding", storeFetchedMsg("work", fetch("binding/"+testBinding, "")), false, CheckMessageForm},
		{"no binding", storeFetchedMsg("work", fetch("", "")), false, CheckMessageForm},
		{"build VM", storeFetchedMsg(BuildVM, fetch(testBinding, "")), false, CheckVMSlot},
		{"no VM", storeFetchedMsg("", fetch(testBinding, "")), false, CheckVMSlot},
		{"with descriptor", storeFetchedMsg("work", fetch(testBinding, "")), true, CheckMessageForm},
	})
}

// TestStoreFetchedFits: a StoreFetched of the most fetches, each of the
// longest binding name and the longest rule, fits in one record.
func TestStoreFetchedFits(t *testing.T) {
	fs := make([]*egressv1.StoreFetch, MaxStoreFetches)
	for i := range fs {
		fs[i] = fetch(strings.Repeat(string(rune('a'+i)), 64), longestFetchRule())
	}
	if _, err := Marshal(storeFetchedMsg("isolated", fs...)); err != nil {
		t.Fatal(err)
	}
}

// TestPlaceholderRefusalHoldsNoPlaceholder: a refused record's error
// names the field and the length, never the placeholder.
func TestPlaceholderRefusalHoldsNoPlaceholder(t *testing.T) {
	bad := phRandom + "_secret"
	_, r := DecodeProxydToHostd(marshal(t, placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Placeholder = bad })), false)
	if r == nil {
		t.Fatal("accepted a record of another form")
	}
	if strings.Contains(r.Error(), bad) || strings.Contains(r.Error(), "secret") {
		t.Fatalf("refusal holds the placeholder: %v", r)
	}
}

func TestPrefixLen(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"sk-ant-oat01-abc", 13},
		{"sk-ant-api03-abc", 13},
		{"sk-ant-a-", 9},
		{"sk-ant-12345678-x", 16},
		{"sk-ant-123456789-x", 0},
		{"sk-ant--x", 0},
		{"sk-ant-Oat01-x", 0},
		{"sk-ant-oat_1-x", 0},
		{"sk-ant-oat01", 0},
		{"sk-ant-", 0},
		{"sk-other-abc-", 0},
		{"", 0},
	} {
		if got := PrefixLen(tc.in); got != tc.want {
			t.Errorf("PrefixLen(%q) = %d, want %d", tc.in, got, tc.want)
		}
		if got := PrefixLen([]byte(tc.in)); got != tc.want {
			t.Errorf("PrefixLen([]byte(%q)) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// TestPlaceholderMessagesFit: a set of the largest kept placeholders
// and a record of the longest placeholder each fit in one record.
func TestPlaceholderMessagesFit(t *testing.T) {
	long := strings.Repeat("a", MaxPlaceholder)
	set := make([]string, 8)
	for i := range set {
		set[i] = long
	}
	binding := strings.Repeat("b", 64)
	for _, m := range []proto.Message{
		placeholderSetMsg("isolated", binding, set...),
		placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Vm, m.Binding, m.Placeholder = "isolated", binding, long }),
	} {
		if _, err := Marshal(m); err != nil {
			t.Errorf("%T: %v", m, err)
		}
	}
}

// seedPlaceholders adds a seed of each placeholder message, and a
// record that fails its form, to FuzzControlMessage.
func seedPlaceholders(add func(dir byte, m proto.Message, fd bool)) {
	add(dirHostdToProxyd, placeholderRequestMsg("work", testBinding), false)
	add(dirHostdToProxyd, placeholderSetMsg("isolated", testBinding, phRandom, "short", phPrefixed), false)
	add(dirProxydToHostd, placeholderRecordMsg(nil), false)
	add(dirProxydToHostd, placeholderRecordMsg(func(m *egressv1.PlaceholderRecord) { m.Placeholder = phRandom + "-" }), false)
	add(dirProxydToHostd, placeholderUnavailableMsg(RuleModelCredentialAmbiguous), false)
	add(dirProxydToHostd, storeFetchedMsg("work", fetch(testBinding, ""), fetch("anthropic-api-key", RuleStoreItemNotFound)), false)
	add(dirProxydToHostd, storeFetchedMsg("work", fetch(testBinding, ""), fetch(testBinding, "")), false)
	add(dirProxydToHostd, storeFetchedMsg("isolated", fetch(testBinding, string(storeitem.RuleGroupMismatch))), false)
}

// requirePlaceholder checks the bounds of an accepted placeholder
// message from wb-hostd, and returns its VM and whether m is one.
func requirePlaceholder(t *testing.T, m *egressv1.HostdToProxyd) (string, bool) {
	t.Helper()
	if q := m.GetPlaceholderRequest(); q != nil {
		requireBinding(t, q.GetBinding())
		return q.GetVm(), true
	}
	if s := m.GetPlaceholderSet(); s != nil {
		requireBinding(t, s.GetBinding())
		if len(s.GetPlaceholders()) == 0 {
			t.Fatal("accepted an empty PlaceholderSet")
		}
		return s.GetVm(), true
	}
	return "", false
}

// requirePlaceholderReply checks the bounds of an accepted placeholder
// answer from wb-proxyd, and returns its VM and whether m is one.
func requirePlaceholderReply(t *testing.T, m *egressv1.ProxydToHostd) (string, bool) {
	t.Helper()
	if r := m.GetPlaceholderRecord(); r != nil {
		requireBinding(t, r.GetBinding())
		if k := r.GetKind(); k != egressv1.CredentialKind_CREDENTIAL_KIND_OAUTH_TOKEN && k != egressv1.CredentialKind_CREDENTIAL_KIND_API_KEY {
			t.Fatalf("accepted a PlaceholderRecord of kind %v", k)
		}
		requirePlaceholderForm(t, r.GetPlaceholder())
		return r.GetVm(), true
	}
	if u := m.GetPlaceholderUnavailable(); u != nil {
		requireBinding(t, u.GetBinding())
		if !unavailableRules[u.GetRule()] {
			t.Fatalf("accepted a PlaceholderUnavailable with rule %q", u.GetRule())
		}
		return u.GetVm(), true
	}
	if f := m.GetStoreFetched(); f != nil {
		requireStoreFetches(t, f.GetFetches())
		return f.GetVm(), true
	}
	return "", false
}

// requireStoreFetches checks the bounds of an accepted StoreFetched's
// fetches again: 1 to 8, each binding once, each rule a known one.
func requireStoreFetches(t *testing.T, fs []*egressv1.StoreFetch) {
	t.Helper()
	if len(fs) == 0 || len(fs) > 8 {
		t.Fatalf("accepted a StoreFetched of %d fetches", len(fs))
	}
	seen := map[string]bool{}
	for _, f := range fs {
		requireBinding(t, f.GetBinding())
		if seen[f.GetBinding()] {
			t.Fatalf("accepted a StoreFetched that names %q twice", f.GetBinding())
		}
		seen[f.GetBinding()] = true
		switch f.GetRule() {
		case "", "store-item-not-found", "store-locked", "store-read-failed",
			"store-dialogs-on", "keychain-needs-team", "store-program-mismatch", "store-group-mismatch",
			"store-access-undeclared", "store-shim-missing":
		default:
			t.Fatalf("accepted a StoreFetch with rule %q", f.GetRule())
		}
	}
}

func requireBinding(t *testing.T, b string) {
	t.Helper()
	if b == "" || len(b) > 64 || strings.Trim(b, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		t.Fatalf("accepted binding %q", b)
	}
}

// requirePlaceholderForm checks an accepted placeholder again, apart
// from ValidPlaceholder: 32 to 256 characters, and at least 32 letters
// and digits after the model credential prefix, if any.
func requirePlaceholderForm(t *testing.T, p string) {
	t.Helper()
	if len(p) < 32 || len(p) > 256 {
		t.Fatalf("accepted a placeholder of %d bytes", len(p))
	}
	rest := p[PrefixLen(p):]
	if len(rest) < 32 || strings.ContainsFunc(rest, func(c rune) bool { return c > 0x7f || !IsAlnum(byte(c)) }) {
		t.Fatalf("accepted placeholder %q", p)
	}
}

// TestFetchOutcome: only a read and a missing item are accepted, a rule
// of the store's own checks is refused, and any other rule, an unknown
// one too, is a failure.
func TestFetchOutcome(t *testing.T) {
	for _, tc := range []struct{ rule, wantRule, decision string }{
		{"", RuleStoreItemRead, FetchAccept},
		{RuleStoreItemNotFound, RuleStoreItemNotFound, FetchAccept},
		{RulePlaceholderStoreLocked, RulePlaceholderStoreLocked, FetchFail},
		{RulePlaceholderStoreReadFailed, RulePlaceholderStoreReadFailed, FetchFail},
		{string(storeitem.RuleGroupMismatch), string(storeitem.RuleGroupMismatch), FetchRefuse},
		{string(storeitem.RuleShimMissing), string(storeitem.RuleShimMissing), FetchRefuse},
		{"something-new", "something-new", FetchFail},
	} {
		if rule, decision := FetchOutcome(tc.rule); rule != tc.wantRule || decision != tc.decision {
			t.Errorf("FetchOutcome(%q) = %q %q, want %q %q", tc.rule, rule, decision, tc.wantRule, tc.decision)
		}
	}
}

// longestFetchRule returns the longest rule a StoreFetch may name.
func longestFetchRule() string {
	out := ""
	for _, m := range []map[string]bool{fetchRules, refusedFetchRules} {
		for r := range m {
			if len(r) > len(out) {
				out = r
			}
		}
	}
	return out
}
