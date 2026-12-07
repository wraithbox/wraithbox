package egress

import (
	"fmt"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	egressv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/egress/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/audit"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
)

// StoreFetchRecords returns the Entity Management (3004) read record of
// each fetch of m, a StoreFetched that egressmsg.DecodeProxydToHostd
// accepted, which wb-proxyd sent first in its answer to a placeholder
// message wb-hostd sent for slot (S15-03-access-rules, rule 6;
// S09-11-audit, "Classes"; SEC10-audit). Each record names wb-proxyd,
// the item `binding/<name>` and the rule, never a value. A fetch the
// store's own checks refused is a StoreAccessRefused record, and one
// the store failed, locked or not read, a StoreAccessFailed record. A
// fetch of an item the store doesn't have is a read with the rule
// store-item-not-found (egressmsg.FetchOutcome). generation is the VM's
// run, 0 when none runs.
//
// A StoreFetched of another VM than slot, or one whose binding doesn't
// make a binding item name, breaks the contract of control.proto, and
// is an error that writes no record: the caller ends wb-proxyd for it,
// as for a refused message.
func StoreFetchRecords(m *egressv1.StoreFetched, slot string, generation uint64) ([]audit.Record, error) {
	if m.GetVm() != slot {
		return nil, fmt.Errorf("egress: a StoreFetched of VM %q answered a placeholder message of %q", m.GetVm(), slot)
	}
	program := string(storeitem.ProgramProxyd)
	out := make([]audit.Record, 0, len(m.GetFetches()))
	for _, f := range m.GetFetches() {
		n, err := storeitem.Parse(storeitem.Prefix + "binding/" + f.GetBinding())
		if err != nil {
			return nil, fmt.Errorf("egress: a StoreFetched names %q: %w", f.GetBinding(), err)
		}
		if n.Form() != storeitem.FormBinding {
			return nil, fmt.Errorf("egress: a StoreFetched names %q, of the item form %s, not a binding", f.GetBinding(), n.Form())
		}
		rule, decision := egressmsg.FetchOutcome(f.GetRule())
		// Only an accepted fetch is recorded as done: a decision this
		// switch doesn't know records a failure (S15-03-access-rules, rule 6).
		var record func(string, uint64, string, string, string, string) audit.Record
		switch decision {
		case egressmsg.FetchAccept:
			record = audit.StoreAccessed
		case egressmsg.FetchRefuse:
			record = audit.StoreAccessRefused
		default:
			record = audit.StoreAccessFailed
		}
		out = append(out, record(slot, generation, rule, program, n.String(), audit.StoreFetch))
	}
	return out, nil
}
