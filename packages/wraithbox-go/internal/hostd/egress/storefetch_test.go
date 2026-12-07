package egress

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// TestStoreFetchRecords: each outcome of a fetch of a binding item that
// wb-proxyd reports gets one Entity Management (3004) read record with
// wb-proxyd, the item name and the rule. A refused one has the decision
// refuse, a failed one the decision fail, and both the status failure
// (S15-03-access-rules, rules 1 and 6; S09-11-audit, "Classes").
func TestStoreFetchRecords(t *testing.T) {
	const binding = "claude-oauth-token"
	for _, tc := range []struct {
		name     string
		rule     string
		wantRule string
		decision string
		status   int
	}{
		{"read", "", egressmsg.RuleStoreItemRead, "accept", 0},
		{"not found", egressmsg.RuleStoreItemNotFound, egressmsg.RuleStoreItemNotFound, "accept", 0},
		{"locked", egressmsg.RulePlaceholderStoreLocked, egressmsg.RulePlaceholderStoreLocked, "fail", 2},
		{"read failed", egressmsg.RulePlaceholderStoreReadFailed, egressmsg.RulePlaceholderStoreReadFailed, "fail", 2},
		{"refused", string(storeitem.RuleAccessUndeclared), string(storeitem.RuleAccessUndeclared), "refuse", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &egressv1.StoreFetched{Vm: "work", Fetches: []*egressv1.StoreFetch{{Binding: binding, Rule: tc.rule}}}
			recs, err := StoreFetchRecords(m, "work", 3)
			if err != nil {
				t.Fatal(err)
			}
			if len(recs) != 1 {
				t.Fatalf("%d records, want 1", len(recs))
			}
			r := recs[0]
			requireFetchRecord(t, r, "wraithbox/binding/"+binding)
			f := r.Fields()
			if f.Decision != tc.decision || f.Rule != tc.wantRule || r.StatusID() != tc.status {
				t.Fatalf("decision %q rule %q status %d, want %q %q %d", f.Decision, f.Rule, r.StatusID(), tc.decision, tc.wantRule, tc.status)
			}
		})
	}
}

// requireFetchRecord checks that r is a 3004 record of wb-proxyd's fetch
// of item, for the work VM at generation 3.
func requireFetchRecord(t *testing.T, r audit.Record, item string) {
	t.Helper()
	f := r.Fields()
	want := audit.StoreItem{Program: "wb-proxyd", Item: item, Access: audit.StoreFetch}
	if r.ClassUID() != audit.ClassEntityManagement || f.Store == nil || *f.Store != want {
		t.Fatalf("record %+v, want a 3004 record of %+v", f, want)
	}
	if r.Slot != "work" || r.Generation != 3 || f.VM != "work" {
		t.Fatalf("record of %s %d, want work 3", r.Slot, r.Generation)
	}
}

// TestStoreFetchRecordsBatch: a batch of both bindings gets one record
// each, in order, and holds no value: only the item names.
func TestStoreFetchRecordsBatch(t *testing.T) {
	m := &egressv1.StoreFetched{Vm: "isolated", Fetches: []*egressv1.StoreFetch{
		{Binding: "claude-oauth-token"}, {Binding: "anthropic-api-key", Rule: egressmsg.RuleStoreItemNotFound},
	}}
	recs, err := StoreFetchRecords(m, "isolated", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].Fields().Store.Item != "wraithbox/binding/claude-oauth-token" ||
		recs[1].Fields().Store.Item != "wraithbox/binding/anthropic-api-key" {
		t.Fatalf("records %+v", recs)
	}
	for _, r := range recs {
		b, err := json.Marshal(r.Event)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"entity":{"name":"wraithbox/binding/`) {
			t.Fatalf("record doesn't name the item as its entity: %s", b)
		}
	}
}

// TestStoreFetchRecordsNotBinding: a StoreFetched whose binding doesn't
// make a binding item name, which egressmsg refuses on the wire, is
// refused here too, and writes no record.
func TestStoreFetchRecordsNotBinding(t *testing.T) {
	for _, b := range []string{"", "a/b", "Upper"} {
		m := &egressv1.StoreFetched{Vm: "work", Fetches: []*egressv1.StoreFetch{{Binding: "claude-oauth-token"}, {Binding: b}}}
		recs, err := StoreFetchRecords(m, "work", 1)
		if err == nil || recs != nil {
			t.Errorf("binding %q: records %v, error %v: want a refusal and none", b, recs, err)
		}
	}
}

// TestStoreFetchRecordsOtherVM: a StoreFetched of another VM than the
// message wb-hostd sent is refused, and writes no record.
func TestStoreFetchRecordsOtherVM(t *testing.T) {
	m := &egressv1.StoreFetched{Vm: "isolated", Fetches: []*egressv1.StoreFetch{{Binding: "claude-oauth-token"}}}
	recs, err := StoreFetchRecords(m, "work", 1)
	if err == nil || recs != nil {
		t.Fatalf("records %v, error %v: want a refusal and none", recs, err)
	}
}
