package fdlimit

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// ceiling is the most descriptors the process can be given: the hard
// limit, and on macOS also kern.maxfilesperproc, which setrlimit doesn't
// let a soft limit pass.
func ceiling(hard uint64) (uint64, error) {
	perProc, err := unix.SysctlUint32("kern.maxfilesperproc")
	if err != nil {
		return 0, fmt.Errorf("fdlimit: sysctl kern.maxfilesperproc: %w", err)
	}
	return min(hard, uint64(perProc)), nil
}
