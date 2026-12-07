//go:build darwin || linux

package guestd_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/shell"
)

// The test executable runs as the session helper of a Session, and as
// the agent's program, which agentRoot installs as Claude Code's.
const (
	// sessionHelperArg runs the helper with the ProgramCheck of the
	// temporary root after it.
	sessionHelperArg = "session-helper-test"
	// sessionProgramArg runs the test program in the mode after it.
	sessionProgramArg = "session-test-program"
)

// TestMain runs the test executable as a helper or a test program when
// a test starts it so. Those exit with syscall.Exit, which skips the
// exit hooks that go test -cover adds.
func TestMain(m *testing.M) {
	if len(os.Args) >= 3 {
		switch os.Args[1] {
		case sessionHelperArg:
			check := shell.ProgramCheck{Root: os.Args[2], Owner: uint32(os.Getuid())}
			syscall.Exit(shell.HelperMainChecked(os.Args[3:], guestd.Agents(), check))
		case sessionProgramArg:
			syscall.Exit(sessionProgram(os.Args[2]))
		}
	}
	os.Exit(m.Run())
}

// sessionProgram is the agent's program in a test. mode names what it
// does.
func sessionProgram(mode string) int {
	if code, ok := strings.CutPrefix(mode, "exit:"); ok {
		fmt.Println("out before exit")
		n, _ := strconv.Atoi(code)
		return n
	}
	switch mode {
	case "cat":
		_, _ = io.Copy(os.Stdout, os.Stdin)
		return 0
	case "info":
		wd, _ := os.Getwd()
		fmt.Printf("uid=%d\ncwd=%s\n", os.Getuid(), wd)
		return 0
	case "kill-helper":
		// The helper is the parent and leads the program's POSIX session.
		// Kill it, and wait to be killed with what is left of the session.
		// Kill nothing when the parent isn't the session leader, so a
		// helper without setsid can't make this kill the terminal's
		// session leader.
		parent := os.Getppid()
		if sid, err := unix.Getsid(0); err != nil || sid != parent {
			fmt.Fprintf(os.Stderr, "parent %d isn't the session leader: %v\n", parent, err)
			return 3
		}
		_ = syscall.Kill(parent, syscall.SIGKILL)
		time.Sleep(time.Minute)
		return 0
	}
	return 2
}

// agentRoot returns a temporary root with this test executable
// installed as Claude Code's program, /usr/local/bin/claude under it,
// with the properties ProgramCheck checks: a regular file of mode 0755
// in directories of mode 0755, all owned by the test's user.
func agentRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "usr", "local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for d := dir; d != root; d = filepath.Dir(d) {
		chmod(t, d, 0o755)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(dir, "claude")
	if err := os.WriteFile(prog, in, 0o755); err != nil {
		t.Fatal(err)
	}
	chmod(t, prog, 0o755)
	return root
}

func chmod(t *testing.T, name string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}
