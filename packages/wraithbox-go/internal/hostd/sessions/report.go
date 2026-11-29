// Package sessions holds wb-hostd's agent sessions of `wb claude`
// (S06-09-session-lifecycle): the relay between wb's SessionService
// stream and wb-guestd's GuestService.Session stream, the checks of the
// report that ends a session, and the push ledger that the report's
// push claim is checked against.
//
// Every message from the guest is adversarial input, wb-guestd's own
// included (SEC11-root-gains-nothing). A frame goes through the checks of
// internal/hostd/shells, and the frame wb gets is built new from it. A
// report goes through CheckReport. Anything out of bounds ends the
// session as a Wraith Box failure, and the log names the rule.
package sessions

import (
	"context"
	"fmt"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/shells"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
)

// The rules of a session's end, in the session record, the audit log
// and the failure wb gets.
const (
	// RuleEnd: the guest's report was accepted, and the session ended
	// with the agent's exit status.
	RuleEnd = "session-end"
	// RuleFrame: a guest message that is unset, of a kind this build
	// doesn't know, out of its bounds, or an exit or failure frame, which
	// a session's stream never carries: its exit comes in the report.
	RuleFrame = "guest-session-frame"
	// RuleReport: a report for another session, or with a field out of
	// its bounds (guest.proto, SessionReport).
	RuleReport = "guest-session-report"
	// RuleExitStatus: a report with an exit code over 255, a signal
	// outside 1 to 64, or neither (S06-09-session-lifecycle, "Ending").
	RuleExitStatus = shells.RuleExitStatus
	// RuleRefused: wb-guestd refused the session's start, or its stream
	// didn't open.
	RuleRefused = "guest-session-refused"
	// RuleClosed: the guest stream ended or failed before the report,
	// with the link up.
	RuleClosed = "guest-session-closed"
	// RuleLinkLost: the link to wb-guestd dropped under the session. Until
	// M4.6b pauses the session instead, it ends as a failure.
	RuleLinkLost = "session-link-lost"
	// RuleEndingTimeout: no report came within EndingWait of the hangup,
	// and the stream was cancelled (S06-09-session-lifecycle,
	// "Deadlines").
	RuleEndingTimeout = "session-ending-timeout"
	// RulePushUnconfirmed: the report claimed a WIP push that the push
	// ledger doesn't hold (S06-09-session-lifecycle, "Returned work comes
	// from the host").
	RulePushUnconfirmed = "session-push-unconfirmed"
	// RuleCommitFailed and RulePushFailed: the report says the WIP commit
	// or push failed (S08-03-pushes, "Session end").
	RuleCommitFailed = "session-wip-commit-failed"
	RulePushFailed   = "session-wip-push-failed"
)

// maxProcessesLeft is the cap of a cleanup's count of processes left
// (S06-09-session-lifecycle, "Reports kept in the guest").
const maxProcessesLeft = 1001

// wipResults maps each WIP result a report may hold to the session
// record's. Any other value, the unspecified one included, is out of
// bounds.
var wipResults = map[guestv1.WipResult]string{
	guestv1.WipResult_WIP_RESULT_NONE:          state.WIPNone,
	guestv1.WipResult_WIP_RESULT_PUSHED:        state.WIPPushed,
	guestv1.WipResult_WIP_RESULT_COMMIT_FAILED: state.WIPCommitFailed,
	guestv1.WipResult_WIP_RESULT_PUSH_FAILED:   state.WIPPushFailed,
}

// Report is a report CheckReport accepted, rebuilt from the checked
// fields only.
type Report struct {
	Exit *terminalv1.Exit
	// WIP is one of state's WIP constants.
	WIP string
	// Cleanup is nil when the report had none. ProcessesLeft is 0 for a
	// clean result.
	Cleanup *Cleanup
}

// Cleanup is the result of the kill loop after a project's last session
// (S06-10-leftover-processes).
type Cleanup struct {
	ProcessesLeft int
}

// CheckReport checks the report that ends session id. It returns the
// report rebuilt from its checked fields, or the failure that ends the
// session. The failure's message holds no guest text.
func CheckReport(r *guestv1.SessionReport, id string) (*Report, *shells.Failure) {
	if r.GetSessionId() != id {
		return nil, reportFailure("a report for another session: " + shells.LogText(r.GetSessionId()))
	}
	wip, ok := wipResults[r.GetWip()]
	if !ok {
		return nil, reportFailure(fmt.Sprintf("WIP result %d", r.GetWip()))
	}
	cleanup, fail := checkCleanup(r.GetCleanup())
	if fail != nil {
		return nil, fail
	}
	exit, fail := shells.CheckExit(r.GetExit())
	if fail != nil {
		return nil, fail
	}
	return &Report{Exit: exit.GetExit(), WIP: wip, Cleanup: cleanup}, nil
}

// checkCleanup accepts no cleanup, a clean one with no processes left,
// or one of 1 to 1001 processes left.
func checkCleanup(c *guestv1.SessionCleanup) (*Cleanup, *shells.Failure) {
	if c == nil {
		return nil, nil
	}
	n := c.GetProcessesLeft()
	switch c.GetResult() {
	case guestv1.KillResult_KILL_RESULT_CLEAN:
		if n == 0 {
			return &Cleanup{}, nil
		}
	case guestv1.KillResult_KILL_RESULT_PROCESSES_LEFT:
		if n >= 1 && n <= maxProcessesLeft {
			return &Cleanup{ProcessesLeft: int(n)}, nil
		}
	case guestv1.KillResult_KILL_RESULT_UNSPECIFIED:
	}
	return nil, reportFailure(fmt.Sprintf("cleanup result %d with %d processes left", c.GetResult(), n))
}

func reportFailure(detail string) *shells.Failure {
	return &shells.Failure{
		Rule: RuleReport, Detail: detail,
		Message: "wb-guestd sent a session report out of its bounds, so the session ended as a failure. The wb-hostd log has the detail.",
	}
}

// PushLedger holds the pushes wb-hostd's own receive-pack accepted
// (S06-09-session-lifecycle, "Returned work comes from the host").
type PushLedger interface {
	// Pushed reports whether receive-pack accepted a push to session
	// id's branch of project projectID.
	Pushed(ctx context.Context, projectID, id string) (bool, error)
}

// NoPushes is the push ledger until wb-hostd's receive-pack keeps one
// (#693): it holds no push, so every claimed push is recorded as a
// failed one.
type NoPushes struct{}

// Pushed is false.
func (NoPushes) Pushed(context.Context, string, string) (bool, error) { return false, nil }

// SettleWIP checks the WIP result of an accepted report. It returns the
// WIP result to record and the failure that ends the session, if any: a
// failed commit or push, or a push the ledger doesn't hold, which is
// recorded as a failed push. A ledger that fails confirms nothing.
func SettleWIP(ctx context.Context, ledger PushLedger, projectID, id string, r *Report) (string, *shells.Failure) {
	switch r.WIP {
	case state.WIPCommitFailed:
		return r.WIP, &shells.Failure{Rule: RuleCommitFailed, Message: "the session's WIP commit failed in the guest. " + keptInGuest}
	case state.WIPPushFailed:
		return r.WIP, &shells.Failure{Rule: RulePushFailed, Message: "the session's WIP push failed in the guest. " + keptInGuest}
	case state.WIPPushed:
		ok, err := ledger.Pushed(ctx, projectID, id)
		if err == nil && ok {
			return r.WIP, nil
		}
		detail := "the ledger holds no push to the session's branch"
		if err != nil {
			detail = "the ledger failed: " + err.Error()
		}
		return state.WIPPushFailed, &shells.Failure{Rule: RulePushUnconfirmed, Detail: detail, Message: "wb-guestd reported a WIP push " +
			"that wb-hostd didn't receive, so it is recorded as a failed push. " + keptInGuest}
	}
	return r.WIP, nil
}

// keptInGuest says where the changes of a session whose WIP wasn't
// returned are (S06-09-session-lifecycle, "Changes left in the guest").
const keptInGuest = "Its changes stay in the session's worktree in the guest, which wb shell reaches."
