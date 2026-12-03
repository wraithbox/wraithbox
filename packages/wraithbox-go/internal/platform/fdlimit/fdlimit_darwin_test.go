package fdlimit

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// TestRaisePerProcLimit asks for one more than kern.maxfilesperproc,
// which setrlimit refuses even below the hard limit, and sees Raise fail
// with ErrHardLimit and leave the soft limit as it was.
func TestRaisePerProcLimit(t *testing.T) {
	if os.Getenv(childEnv) != "" {
		t.Skip("the child of TestRaiseHardLimit")
	}
	perProc, err := unix.SysctlUint32("kern.maxfilesperproc")
	if err != nil {
		t.Fatalf("sysctl kern.maxfilesperproc: %v", err)
	}
	lim := limits(t)
	if lim.Max <= uint64(perProc) {
		t.Skipf("the hard limit %d is at or below kern.maxfilesperproc %d", lim.Max, perProc)
	}
	ask := uint64(perProc) + 1
	if got, err := Raise(ask); !errors.Is(err, ErrHardLimit) || got != lim.Cur {
		t.Errorf("Raise(%d) = %d, %v, want %d, ErrHardLimit", ask, got, err, lim.Cur)
	}
	if after := limits(t); after != lim {
		t.Errorf("limits after a refused Raise: %+v, want %+v", after, lim)
	}
}
