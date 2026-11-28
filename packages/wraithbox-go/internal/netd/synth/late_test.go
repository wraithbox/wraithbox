package synth

import (
	"context"
	"slices"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// The fakes of these tests move the pool's clock past SendTimeout inside
// the call and return nil without reading their context, so no timer
// decides the outcome. They fail on a pool that reads only ctx.Err()
// after the call (I736). A synctest bubble can't show this: its timer
// always runs before a fake's Delay ends.

// TestAnswerLate checks that an entry write or a name report that
// returns nil after SendTimeout fails the answer with its rule and
// gives the address to no name (S07-06-name-mapping).
func TestAnswerLate(t *testing.T) {
	cases := []struct {
		kind nt.CallKind
		rule netd.Rule
	}{
		{nt.CallEntry, netd.RuleAccountingWriteFailed},
		{nt.CallReport, netd.RuleHandoffSendFailed},
	}
	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			f := newFixture(t, "198.18.0.0/15")
			f.calls.Fail(c.kind, nt.Fault{During: func() { f.clock.advance(SendTimeout) }})
			f.refused("api.example.com", c.rule)
			if n := f.p.Len(); n != 0 {
				t.Fatalf("%d live entries after a late answer", n)
			}
			if _, _, ok := f.p.Open(addr("198.18.0.0")); ok {
				t.Fatal("the late entry's address opens")
			}
		})
	}
}

// TestReleaseLate checks that a release write or report that returns
// nil after SendTimeout fails the sweep with its rule and keeps the
// address off the free list (S07-06-name-mapping, "Releases").
func TestReleaseLate(t *testing.T) {
	cases := []struct {
		kind nt.CallKind
		rule netd.Rule
	}{
		{nt.CallRelease, netd.RuleAccountingWriteFailed},
		{nt.CallReportRelease, netd.RuleHandoffSendFailed},
	}
	for _, c := range cases {
		t.Run(string(c.kind), func(t *testing.T) {
			f := newFixture(t, "198.18.0.0/31")
			a := f.answer("a.example.com")
			f.answer("b.example.com")
			f.clock.advance(expire)
			f.answer("b.example.com")

			f.calls.Fail(c.kind, nt.Fault{During: func() { f.clock.advance(SendTimeout) }})
			if rule := f.p.Sweep(context.Background()); rule != c.rule {
				t.Fatalf("sweep %q, want %q", rule, c.rule)
			}
			f.p.mu.Lock()
			free := slices.Clone(f.p.free)
			f.p.mu.Unlock()
			if slices.Contains(free, a) {
				t.Fatalf("the late release put %v on the free list", a)
			}
		})
	}
}
