package sessions

import (
	"context"
	"errors"
	"testing"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
)

func code(c uint32) *terminalv1.Exit { return &terminalv1.Exit{Status: &terminalv1.Exit_Code{Code: c}} }

func signal(s uint32) *terminalv1.Exit {
	return &terminalv1.Exit{Status: &terminalv1.Exit_Signal{Signal: s}}
}

func report(id string, exit *terminalv1.Exit, wip guestv1.WipResult, cleanup *guestv1.SessionCleanup) *guestv1.SessionReport {
	return &guestv1.SessionReport{SessionId: id, Exit: exit, Wip: wip, Cleanup: cleanup}
}

func cleanup(r guestv1.KillResult, n uint32) *guestv1.SessionCleanup {
	return &guestv1.SessionCleanup{Result: r, ProcessesLeft: n}
}

const (
	wipNone   = guestv1.WipResult_WIP_RESULT_NONE
	wipPushed = guestv1.WipResult_WIP_RESULT_PUSHED
	clean     = guestv1.KillResult_KILL_RESULT_CLEAN
	left      = guestv1.KillResult_KILL_RESULT_PROCESSES_LEFT
)

// TestSessionReportBounds (C09 "Session lifecycle"): a report within its
// bounds is taken, and each one out of them ends the session with its
// rule.
func TestSessionReportBounds(t *testing.T) {
	for _, c := range []struct {
		name string
		r    *guestv1.SessionReport
		rule string
	}{
		{"code 0, nothing to commit", report("s1", code(0), wipNone, nil), ""},
		{"code 255, pushed, clean", report("s1", code(255), wipPushed, cleanup(clean, 0)), ""},
		{"signal 9, commit failed, 1001 left", report("s1", signal(9), guestv1.WipResult_WIP_RESULT_COMMIT_FAILED, cleanup(left, 1001)), ""},
		{"another session", report("s2", code(0), wipNone, nil), RuleReport},
		{"no WIP result", report("s1", code(0), guestv1.WipResult_WIP_RESULT_UNSPECIFIED, nil), RuleReport},
		{"unknown WIP result", report("s1", code(0), guestv1.WipResult(9), nil), RuleReport},
		{"clean with processes left", report("s1", code(0), wipNone, cleanup(clean, 1)), RuleReport},
		{"processes left 0", report("s1", code(0), wipNone, cleanup(left, 0)), RuleReport},
		{"processes left 1002", report("s1", code(0), wipNone, cleanup(left, 1002)), RuleReport},
		{"no cleanup result", report("s1", code(0), wipNone, cleanup(guestv1.KillResult_KILL_RESULT_UNSPECIFIED, 0)), RuleReport},
		{"exit code 256", report("s1", code(256), wipNone, nil), RuleExitStatus},
		{"signal 0", report("s1", signal(0), wipNone, nil), RuleExitStatus},
		{"signal 65", report("s1", signal(65), wipNone, nil), RuleExitStatus},
		{"no exit status", report("s1", nil, wipNone, nil), RuleExitStatus},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, fail := CheckReport(c.r, "s1")
			if c.rule == "" {
				if fail != nil || got == nil || got.Exit == nil {
					t.Fatalf("refused: %+v", fail)
				}
				return
			}
			if got != nil || fail == nil || fail.Rule != c.rule {
				t.Fatalf("got %+v, failure %+v, want rule %s", got, fail, c.rule)
			}
		})
	}
}

type ledger struct {
	ok  bool
	err error
}

func (l ledger) Pushed(context.Context, string, string) (bool, error) { return l.ok, l.err }

// TestSessionWIPSettled (C09 "Session lifecycle"): a failed WIP commit or
// push ends the session as a failure, and a claimed push counts only when
// the push ledger holds it. Otherwise it is recorded as a failed push.
func TestSessionWIPSettled(t *testing.T) {
	for _, c := range []struct {
		name    string
		wip     string
		ledger  PushLedger
		wantWIP string
		rule    string
	}{
		{"nothing to commit", state.WIPNone, NoPushes{}, state.WIPNone, ""},
		{"push confirmed", state.WIPPushed, ledger{ok: true}, state.WIPPushed, ""},
		{"push unconfirmed", state.WIPPushed, NoPushes{}, state.WIPPushFailed, RulePushUnconfirmed},
		{"ledger failed", state.WIPPushed, ledger{ok: true, err: errors.New("disk")}, state.WIPPushFailed, RulePushUnconfirmed},
		{"commit failed", state.WIPCommitFailed, NoPushes{}, state.WIPCommitFailed, RuleCommitFailed},
		{"push failed", state.WIPPushFailed, NoPushes{}, state.WIPPushFailed, RulePushFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			wip, fail := SettleWIP(context.Background(), c.ledger, "p", "s1", &Report{Exit: code(0), WIP: c.wip})
			gotRule := ""
			if fail != nil {
				gotRule = fail.Rule
				if len(fail.Message) > 256 {
					t.Errorf("message of %d bytes", len(fail.Message))
				}
			}
			if wip != c.wantWIP || gotRule != c.rule {
				t.Fatalf("wip %q rule %q, want %q %q", wip, gotRule, c.wantWIP, c.rule)
			}
		})
	}
}
