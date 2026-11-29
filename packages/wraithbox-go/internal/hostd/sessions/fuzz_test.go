package sessions

import (
	"regexp"
	"testing"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostd/state"
)

// FuzzGuestSessionReport feeds arbitrary bytes as a GuestService.Session
// response through the decoding and CheckReport (C09 "Session
// lifecycle"). The properties:
//
//   - nothing panics;
//   - an accepted report is of the session, with an exit code of 0 to
//     255 or a signal of 1 to 64, a known WIP result, and no cleanup, a
//     clean one, or one of 1 to 1001 processes left;
//   - a refused one has the rule guest-session-report or
//     guest-exit-status, and a message of at most 256 bytes that holds
//     none of the guest's text.
func FuzzGuestSessionReport(f *testing.F) {
	for _, r := range []*guestv1.SessionReport{
		report("s1", code(0), wipNone, nil),
		report("s1", signal(15), wipPushed, cleanup(left, 3)),
		report("s1", code(256), wipNone, nil),
		report("s2\x1b[2J", code(0), wipNone, nil),
		report("s1", code(0), guestv1.WipResult(7), cleanup(clean, 2)),
	} {
		b, err := proto.Marshal(&guestv1.SessionResponse{Msg: &guestv1.SessionResponse_Report{Report: r}})
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var resp guestv1.SessionResponse
		if proto.Unmarshal(data, &resp) != nil || resp.GetReport() == nil {
			return
		}
		r := resp.GetReport()
		got, fail := CheckReport(r, "s1")
		if fail != nil {
			checkFailure(t, r, got, fail.Rule, fail.Message)
			return
		}
		checkAccepted(t, r, got)
	})
}

func checkFailure(t *testing.T, r *guestv1.SessionReport, got *Report, rule, msg string) {
	t.Helper()
	if got != nil {
		t.Fatal("a report and a failure")
	}
	if rule != RuleReport && rule != RuleExitStatus {
		t.Fatalf("rule %q", rule)
	}
	if len(msg) > 256 || !utf8.ValidString(msg) {
		t.Fatalf("message %q", msg)
	}
	// The message is fixed text, or the exit check's, whose end is built
	// from numbers only: no guest text reaches wb.
	if msg != reportFailure("").Message && !exitMessage.MatchString(msg) {
		t.Fatalf("message %q for report %v", msg, r)
	}
}

var exitMessage = regexp.MustCompile(`^wb-guestd reported an exit status out of range: (exit code [0-9]+|signal [0-9]+|no code and no signal)$`)

func checkAccepted(t *testing.T, r *guestv1.SessionReport, got *Report) {
	t.Helper()
	if r.GetSessionId() != "s1" {
		t.Fatalf("a report of session %q accepted", r.GetSessionId())
	}
	c, s := got.Exit.GetCode(), got.Exit.GetSignal()
	switch {
	case got.Exit.GetStatus() == nil:
		t.Fatal("no exit status")
	case c > 255, s > 64:
		t.Fatalf("exit %v", got.Exit)
	case got.Exit.GetSignal() == 0 && r.GetExit().GetCode() != c:
		t.Fatalf("exit %v rebuilt as %v", r.GetExit(), got.Exit)
	}
	switch got.WIP {
	case state.WIPNone, state.WIPPushed, state.WIPCommitFailed, state.WIPPushFailed:
	default:
		t.Fatalf("WIP %q", got.WIP)
	}
	if got.Cleanup != nil && (got.Cleanup.ProcessesLeft < 0 || got.Cleanup.ProcessesLeft > 1001) {
		t.Fatalf("cleanup %+v", got.Cleanup)
	}
	if got.Cleanup == nil && r.GetCleanup() != nil {
		t.Fatal("a cleanup dropped")
	}
}
