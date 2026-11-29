//go:build darwin || linux

package filelimit

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func set(n int64) error {
	lim := uint64(n) //nolint:gosec // Set refuses a limit not above 0
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &unix.Rlimit{Cur: lim, Max: lim}); err != nil {
		return fmt.Errorf("filelimit: setrlimit RLIMIT_FSIZE to %d: %w", n, err)
	}
	return nil
}
