package dns

import (
	"sync"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd"
	nt "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/netd/netdtest"
)

// TestDebitLate checks that a debit record that returns nil after
// DebitTimeout on the resolver's clock refuses the name with
// accounting-write-failed and spends none of the wildcard budget
// (S07-03-dns, "Wildcard budget", I736). The fake moves the clock inside
// the call and doesn't read its context, so no timer decides the
// outcome: the test fails on a resolver that reads only ctx.Err() after
// the call.
func TestDebitLate(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(1_000_000, 0)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	f := newFixture(t, func(c *Config) { c.Now = now })
	f.names.set(refusedHost, netd.NameWildcard)
	f.calls.Fail(nt.CallDebit, nt.Fault{During: func() {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(DebitTimeout)
	}})
	o := f.ask(query(1, refusedHost, TypeA, false), &outbox{})
	if o.Rule != netd.RuleAccountingWriteFailed || o.When != SendHeld || o.Debited {
		t.Fatalf("outcome %s %v debited %v, want %s held, not debited", o.Rule, o.When, o.Debited, netd.RuleAccountingWriteFailed)
	}
	f.r.debitMu.Lock()
	spent, debited := f.r.spent, f.r.debited[nt.Name(refusedHost)]
	f.r.debitMu.Unlock()
	if spent != 0 || debited {
		t.Fatalf("spent %d, debited %v after a late debit", spent, debited)
	}
	if n := f.r.Recorder().Count(netd.RuleAccountingWriteFailed); n == 0 {
		t.Fatal("the late debit isn't counted with accounting-write-failed")
	}
}
