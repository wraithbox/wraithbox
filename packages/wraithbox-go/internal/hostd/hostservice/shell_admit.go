package hostservice

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/guestconn"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/kills"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/vm"
)

// RuleShellStartTimeout: the VM or its guest wasn't ready for the shell
// within the start wait. The refusal names the last thing it waited
// for.
const RuleShellStartTimeout = "shell-start-timeout"

// RuleShellClientGone: wb's stream ended while the shell waited for its
// VM or guest, so the shell didn't start.
const RuleShellClientGone = "shell-client-gone"

// waiting is a step of the admission that isn't ready yet, which the
// shell or session waits for.
type waiting struct {
	rule string
	msg  string
}

func (w *waiting) Error() string { return w.msg }

// passingRules are the refusals of the guest links that pass on their
// own: the link comes up, the mount and the project user are answered,
// and the kills finish.
var passingRules = map[string]bool{
	guestconn.RuleSessionNoLink:       true,
	guestconn.RuleSessionMountPending: true,
	guestconn.RuleSessionKillsPending: true,
	guestconn.RuleSessionUserPending:  true,
	kills.RuleKillPending:             true,
}

// passes reports whether err is a step the admission waits for, and
// returns it as one.
func passes(err error) (*waiting, bool) {
	if w, ok := errors.AsType[*waiting](err); ok {
		return w, true
	}
	if r, ok := errors.AsType[*guestconn.SessionRefusal](err); ok && passingRules[r.Rule] {
		return &waiting{rule: r.Rule, msg: r.Message}, true
	}
	return nil, false
}

// admitLinks is the guest links as an admission uses them.
type admitLinks interface {
	CheckSessionStart(slot vm.Slot, generation uint64) error
	EnsureProjectUser(ctx context.Context, slot vm.Slot, generation uint64, projectID string) (state.ProjectUser, error)
	UnlockUser(ctx context.Context, slot vm.Slot, generation uint64, u state.ProjectUser) error
}

// admission waits until a VM can start a debug shell or an agent
// session. ShellServer and SessionServer build one each from their
// fields.
type admission struct {
	vms    ShellVMs
	links  admitLinks
	shells *shells.Registry
	wait   time.Duration
	poll   time.Duration
	after  func(time.Duration) <-chan time.Time
	// command is the wb command a refusal tells the user to run again,
	// and noun what it admits: "shell" or "session".
	command string
	noun    string
	// timeoutRule and goneRule are the rules of a wait past wait and of a
	// wb that went while it waited.
	timeoutRule string
	goneRule    string
	// onWait, when set, gets each step the admission waits for.
	onWait func(*waiting)
}

// admit waits until slot's VM runs, its guest can start a session, and
// projectID's user is confirmed, and returns the run's generation and
// the user. It starts a stopped VM, as a session start does
// (S06-04-vms-and-placement). Each step that refuses for good refuses
// with its rule and message. One that is still pending past the start
// wait refuses with the timeout rule.
func (a *admission) admit(ctx context.Context, slot vm.Slot, projectID string) (uint64, state.ProjectUser, error) {
	wait, poll := a.wait, a.poll
	if wait <= 0 {
		wait = DefaultStartWait
	}
	if poll <= 0 {
		poll = DefaultStartPoll
	}
	deadline := a.after(wait)
	for {
		generation, u, err := a.tryAdmit(ctx, slot, projectID)
		w, ok := passes(err)
		if err == nil || !ok {
			return generation, u, err
		}
		if a.onWait != nil {
			a.onWait(w)
		}
		select {
		case <-ctx.Done():
			return 0, state.ProjectUser{}, &projectRefusal{code: codes.Canceled, rule: a.goneRule, msg: fmt.Sprintf(
				"wb went while the %s waited for the %s VM: %s", a.noun, slot, ctx.Err())}
		case <-deadline:
			return 0, state.ProjectUser{}, &projectRefusal{code: codes.Unavailable, rule: a.timeoutRule, msg: fmt.Sprintf(
				"the %s VM wasn't ready for the %s within %s: %s Try again.", slot, a.noun, wait, err.Error())}
		case <-a.after(poll):
		}
	}
}

// tryAdmit runs each step of the admission once.
func (a *admission) tryAdmit(ctx context.Context, slot vm.Slot, projectID string) (uint64, state.ProjectUser, error) {
	generation, err := a.running(ctx, slot)
	if err != nil {
		return 0, state.ProjectUser{}, err
	}
	// Nothing runs as a project user before the data mount of this link
	// succeeded and the first-connection kills were sent
	// (S06-05-disks, "Mounting the data volume"; SEC08-proj-isolation).
	if err := a.links.CheckSessionStart(slot, generation); err != nil {
		return 0, state.ProjectUser{}, err
	}
	if a.shells.Killing(slot, generation, projectID) {
		return 0, state.ProjectUser{}, &waiting{rule: kills.RuleKillPending, msg: fmt.Sprintf(
			"wb-hostd is stopping the project's processes in the %s VM.", slot)}
	}
	u, err := a.links.EnsureProjectUser(ctx, slot, generation, projectID)
	return generation, u, err
}

// running returns the generation of slot's running VM. It starts a
// stopped one, and waits for one that is starting. A VM that is stopping
// refuses: it would be gone under the shell or session.
func (a *admission) running(ctx context.Context, slot vm.Slot) (uint64, error) {
	st := a.vms.Status(slot)
	switch st.Phase {
	case vm.PhaseRunning:
		return st.Generation, nil
	case vm.PhaseStarting:
		return 0, &waiting{rule: string(vm.RuleStarting), msg: fmt.Sprintf("the %s VM is starting.", slot)}
	case vm.PhaseStopping:
		return 0, &projectRefusal{code: codes.FailedPrecondition, rule: string(vm.RuleStopping), msg: fmt.Sprintf(
			"the %s VM is stopping. Wait until it has stopped, and run %s again.", slot, a.command)}
	case vm.PhaseStopped:
	}
	// A start runs to its end when wb goes, as StartVM's does.
	generation, err := a.vms.StartRun(context.WithoutCancel(ctx), slot)
	if err != nil {
		if r, ok := errors.AsType[*vm.Refusal](err); ok && r.Rule == vm.RuleRunning {
			// Another start won the race: wait for it.
			return 0, &waiting{rule: string(vm.RuleStarting), msg: fmt.Sprintf("the %s VM is starting.", slot)}
		}
		return 0, err
	}
	return generation, nil
}
