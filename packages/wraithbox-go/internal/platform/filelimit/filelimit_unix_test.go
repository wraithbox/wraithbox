//go:build darwin || linux

package filelimit

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// childEnv makes the test binary a child that sets the limit and writes
// past it, so the limit doesn't stay on the test process.
const childEnv = "WB_FILELIMIT_TEST_CHILD"

func TestMain(m *testing.M) {
	if dir := os.Getenv(childEnv); dir != "" {
		os.Exit(child(dir))
	}
	os.Exit(m.Run())
}

// child sets a limit of 4096 bytes, checks both limits, and writes 4097
// bytes. The exit status says which step failed.
func child(dir string) int {
	if err := Set(4096); err != nil {
		return 10
	}
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &lim); err != nil || lim.Cur != 4096 || lim.Max != 4096 {
		return 11
	}
	// The hard limit can't be raised again.
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: 8192, Max: 8192}); err == nil {
		return 12
	}
	f, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		return 13
	}
	n, err := f.Write(make([]byte, 4097))
	if n != 4096 || !errors.Is(err, syscall.EFBIG) {
		return 14
	}
	return 0
}

// TestSetStopsWrites: after Set, a write past the limit fails with
// EFBIG and the process lives on, because Go ignores SIGXFSZ
// (SEC13-bounded-resources).
func TestSetStopsWrites(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), childEnv+"="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	info, err := os.Stat(filepath.Join(dir, "out"))
	if err != nil || info.Size() != 4096 {
		t.Fatalf("the file: %v, %v, want 4096 bytes", info, err)
	}
}

func TestSetRefusesZero(t *testing.T) {
	for _, n := range []int64{0, -1} {
		if err := Set(n); err == nil {
			t.Errorf("Set(%d) = nil, want an error", n)
		}
	}
}
