package hostservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/sessionid"
)

// entries registers debug shells and agent sessions in the one registry
// they share, so both count against the cap of 64 per VM, both hold the
// isolated VM for their project, and `wb vm stop` lists both
// (S06-07-slot-admission; S06-09-session-lifecycle, "Idle suspend").
type entries struct {
	store ProjectStore
	reg   *shells.Registry
	now   func() time.Time
	rand  io.Reader
	// command is the wb command a refusal tells the user to run again.
	command string
}

// register draws an id of the session id form (S05-04-naming) and
// records the entry as starting, before the VM's phase is read, so a
// `wb vm stop` either lists it or ran first (vm.Manager.Stop).
func (e entries) register(ctx context.Context, slot vm.Slot, p state.Project, pid int, interactive bool) (*shells.Shell, error) {
	for range shellIDAttempts {
		id, err := sessionid.New(p.Name, e.now(), e.rand)
		if err != nil {
			return nil, err
		}
		sh, err := e.reg.Register(id, slot, p.ID, pid, interactive)
		if errors.Is(err, shells.ErrIDTaken) {
			continue
		}
		if r, ok := errors.AsType[*shells.CapRefusal](err); ok {
			return nil, &projectRefusal{code: codes.ResourceExhausted, rule: shells.RuleSessionCap, msg: r.Error()}
		}
		if r, ok := errors.AsType[*shells.TakenRefusal](err); ok {
			return nil, e.takenRefusal(ctx, r)
		}
		return sh, err
	}
	return nil, fmt.Errorf("no free session id in %d draws", shellIDAttempts)
}

// takenRefusal refuses an entry in the isolated VM that another project
// has, and names that project (S06-04-vms-and-placement, "Isolated slot
// to itself"; NFR06-explained-refusals). An id whose row is gone is
// named as it is.
func (e entries) takenRefusal(ctx context.Context, r *shells.TakenRefusal) *projectRefusal {
	name := r.OtherProjectID
	if p, err := readProject(ctx, e.store, r.OtherProjectID); err == nil {
		name = p.Name
	}
	return &projectRefusal{code: codes.FailedPrecondition, rule: shells.RuleIsolatedTaken, msg: fmt.Sprintf(
		"the project %s has a session or shell in the isolated VM, and an isolated project gets that VM to itself. "+
			"End it and run %s again.", name, e.command)}
}

// readProject reads the project of id.
func readProject(ctx context.Context, store ProjectStore, id string) (state.Project, error) {
	var row state.Project
	err := store.Projects(ctx, func(tx *state.ProjectTx) error {
		var err error
		row, err = byID(tx, id)
		return err
	})
	return row, err
}
