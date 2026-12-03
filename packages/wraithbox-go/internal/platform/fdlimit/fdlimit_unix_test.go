//go:build darwin || linux

package fdlimit

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// childEnv makes the test binary lower its hard limit to the value and
// then run the tests, so the hard-limit refusal is tested in a process
// of its own: lowering the hard limit can't be undone.
const childEnv = "WB_FDLIMIT_TEST_HARD"

func TestMain(m *testing.M) {
	if v := os.Getenv(childEnv); v != "" {
		hard, err := strconv.ParseUint(v, 10, 64)
		if err == nil {
			err = unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: hard, Max: hard})
		}
		if err != nil {
			_, _ = os.Stderr.WriteString("lowering the hard limit: " + err.Error() + "\n")
			os.Exit(2)
		}
	}
	os.Exit(m.Run())
}

func limits(t *testing.T) unix.Rlimit {
	t.Helper()
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &lim); err != nil {
		t.Fatal(err)
	}
	return lim
}

// TestRaise raises the soft limit by one, and leaves a soft limit that
// already covers the limit asked for as it is.
func TestRaise(t *testing.T) {
	if os.Getenv(childEnv) != "" {
		t.Skip("the child of TestRaiseHardLimit")
	}
	if _, err := Raise(0); err == nil {
		t.Error("Raise(0) succeeded")
	}
	lim := limits(t)
	if got, err := Raise(lim.Cur / 2); err != nil || got != lim.Cur {
		t.Errorf("Raise(%d) = %d, %v, want %d", lim.Cur/2, got, err, lim.Cur)
	}
	most, err := ceiling(lim.Max)
	if err != nil {
		t.Fatalf("ceiling(%d): %v", lim.Max, err)
	}
	if lim.Cur >= most {
		t.Skipf("the soft limit %d is at the most the process can have, %d", lim.Cur, most)
	}
	if got, err := Raise(lim.Cur + 1); err != nil || got != lim.Cur+1 {
		t.Errorf("Raise(%d) = %d, %v", lim.Cur+1, got, err)
	}
	if after := limits(t); after.Cur != lim.Cur+1 || after.Max != lim.Max {
		t.Errorf("limits after Raise: %+v, want soft %d and hard %d", after, lim.Cur+1, lim.Max)
	}
}

// TestRaiseHardLimit runs TestHardLimitChild in a process whose hard
// limit is 256.
func TestRaiseHardLimit(t *testing.T) {
	if os.Getenv(childEnv) != "" {
		t.Skip("the child of TestRaiseHardLimit")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestHardLimitChild$", "-test.v")
	cmd.Env = append(os.Environ(), childEnv+"=256")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestHardLimitChild") {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

// TestHardLimitChild: past the hard limit, Raise fails with ErrHardLimit
// and leaves the soft limit as it was.
func TestHardLimitChild(t *testing.T) {
	if os.Getenv(childEnv) == "" {
		t.Skip("runs in the child of TestRaiseHardLimit")
	}
	got, err := Raise(257)
	if !errors.Is(err, ErrHardLimit) || got != 256 {
		t.Errorf("Raise(257) = %d, %v, want 256 and ErrHardLimit", got, err)
	}
	if lim := limits(t); lim.Cur != 256 || lim.Max != 256 {
		t.Errorf("limits after a refused Raise: %+v, want 256 and 256", lim)
	}
}
