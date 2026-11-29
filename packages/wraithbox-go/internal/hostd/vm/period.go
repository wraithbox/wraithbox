package vm

import (
	"context"
	"fmt"
	"log/slog"
)

// NewActivePeriod tells the wb-netd of slot's running VM that the VM's
// new active period began (S07-01-per-vm-policy, "Active period";
// S07-03-dns, "Wildcard budget"). A slot that isn't running is refused
// with the rule of its phase, and one whose run is ending with
// RuleStopping. A run with no wb-netd has no debits to clear. A send
// that fails ends the wb-netd, and the VM stops for it (RuleNetdExited).
// The NetworkRun is the run's own, so a call that loses a race with the
// stop reaches the stopped wb-netd, which refuses it, and never the
// slot's next run.
func (m *Manager) NewActivePeriod(ctx context.Context, slot Slot) error {
	if r := m.checkRequest(slot); r != nil {
		return m.refuse(ctx, "active-period", r)
	}
	m.mu.Lock()
	rec := m.slots[slot]
	var ref *Refusal
	var network NetworkRun
	switch {
	case rec.phase != PhaseRunning || rec.run == nil:
		ref = phaseRefusal(slot, rec, "start an active period in")
	case rec.run.finishing:
		ref = &Refusal{
			Slot: slot, Phase: rec.phase, Generation: rec.generation, Rule: RuleStopping,
			Message: fmt.Sprintf("can't start an active period in the %s VM: its run is ending", slot),
		}
	default:
		network = rec.run.network
	}
	m.mu.Unlock()
	if ref != nil {
		return m.refuse(ctx, "active-period", ref)
	}
	if network == nil {
		m.log.LogAttrs(ctx, slog.LevelInfo, "new active period without wb-netd",
			slog.String("decision", "none"), slog.String("slot", string(slot)))
		return nil
	}
	return network.NewActivePeriod()
}
