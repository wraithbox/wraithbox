package vm_test

import (
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
)

// TestNewActivePeriod: a new active period of a running VM reaches its
// wb-netd (S07-03-dns, "Wildcard budget"). One for a VM that isn't
// running, or for a slot that doesn't exist, is refused with its rule
// and reaches no wb-netd.
func TestNewActivePeriod(t *testing.T) {
	h := newHarness(t)
	network := &fakeNetwork{}
	h.cfg.Network = network
	m := h.manager()
	refusal(t, m.NewActivePeriod(t.Context(), vm.SlotWork), vm.RuleNotRunning)
	refusal(t, m.NewActivePeriod(t.Context(), vm.Slot("build")), vm.RuleSlotUnknown)
	if err := m.Start(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	r := network.last(t)
	if err := m.NewActivePeriod(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	if n := r.periodCount(); n != 1 {
		t.Fatalf("wb-netd heard of %d active periods, want 1", n)
	}
	refusal(t, m.NewActivePeriod(t.Context(), vm.SlotIsolated), vm.RuleNotRunning)
	if err := m.Stop(t.Context(), vm.SlotWork); err != nil {
		t.Fatal(err)
	}
	refusal(t, m.NewActivePeriod(t.Context(), vm.SlotWork), vm.RuleNotRunning)
	if n := r.periodCount(); n != 1 {
		t.Fatalf("wb-netd heard of %d active periods, want 1", n)
	}
}
