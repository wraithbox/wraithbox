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
// store failed, locked or not read, is a StoreAccessFailed record. A
// fetch of an item the store doesn't have is a read with the rule
// store-item-not-found. generation is the VM's run, 0 when none runs.
//
// A StoreFetched of another VM than slot breaks the contract of
// control.proto, and is an error that writes no record: the caller
// ends wb-proxyd for it, as for a refused message.
func StoreFetchRecords(m *egressv1.StoreFetched, slot string, generation uint64) ([]audit.Record, error) {
	if m.GetVm() != slot {
		return nil, fmt.Errorf("egress: a StoreFetched of VM %q answered a placeholder message of %q", m.GetVm(), slot)
	}
	program := string(storeitem.ProgramProxyd)
	out := make([]audit.Record, 0, len(m.GetFetches()))
	for _, f := range m.GetFetches() {
		item := storeitem.Prefix + "binding/" + f.GetBinding()
		rule, failed := egressmsg.FetchOutcome(f.GetRule())
		if failed {
			out = append(out, audit.StoreAccessFailed(slot, generation, rule, program, item, audit.StoreFetch))
			continue
		}
		out = append(out, audit.StoreAccessed(slot, generation, rule, program, item, audit.StoreFetch))
	}
	return out, nil
}
