//go:build darwin || linux

package fdlimit

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func raise(n uint64) (uint64, error) {
	var lim unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &lim); err != nil {
		return 0, fmt.Errorf("fdlimit: getrlimit RLIMIT_NOFILE: %w", err)
	}
	if lim.Cur >= n {
		return lim.Cur, nil
	}
	most, err := ceiling(lim.Max)
	if err != nil {
		return lim.Cur, err
	}
	if most < n {
		return lim.Cur, fmt.Errorf("%w: hard limit %d, per-process limit %d, soft limit %d, asked for %d",
			ErrHardLimit, lim.Max, most, lim.Cur, n)
	}
	if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: n, Max: lim.Max}); err != nil {
		return lim.Cur, fmt.Errorf("fdlimit: setrlimit RLIMIT_NOFILE to %d: %w", n, err)
	}
	return n, nil
}
