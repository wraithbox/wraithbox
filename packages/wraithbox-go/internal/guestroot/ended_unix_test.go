//go:build darwin || linux

package guestroot

import (
	"bytes"
	"context"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
	"time"

	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
)

// TestNoSignalAfterReap: once the shell is reaped, a signal frame, a
// hangup and the kill send nothing to its old group ID, which the
// kernel may give to another group, and each skip is logged.
func TestNoSignalAfterReap(t *testing.T) {
	// A reaped child stands in for the shell: its group ID is free.
	cmd := exec.CommandContext(t.Context(), "/usr/bin/true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cfg := Config{Log: slog.New(slog.NewJSONHandler(&log, nil)), KillDelay: time.Millisecond}.withDefaults()
	sh := &shell{cfg: cfg, pid: cmd.Process.Pid, ended: true}
	l := &loop{sh: sh, ctx: context.Background()}

	l.frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Signal{Signal: terminalv1.Signal_SIGNAL_INT}})
	l.frame(&terminalv1.ClientFrame{Frame: &terminalv1.ClientFrame_Hangup{Hangup: &terminalv1.Hangup{}}})
	l.kill()

	out := log.String()
	// SIGINT, the hangup's SIGHUP and SIGCONT, and the kill's SIGKILL.
	if n := strings.Count(out, `"signal skipped"`); n != 4 {
		t.Fatalf("%d skips, want 4: %s", n, out)
	}
	if strings.Contains(out, `"signal failed"`) {
		t.Fatalf("a signal was sent: %s", out)
	}
}
