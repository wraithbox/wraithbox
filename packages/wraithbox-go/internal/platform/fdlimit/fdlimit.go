// Package fdlimit raises the calling process's descriptor limit, the
// most descriptors it can hold open at once.
//
// wb-proxyd raises it at its start to cover every descriptor the
// wb-netds of all VM slots can make it hold (S07-20-handoff-sockets,
// "Who a failure is charged to"; SEC13-bounded-resources). It is in
// internal/platform because the mechanism is per OS
// (S12-01-platform-interfaces, "Rules"). macOS and Linux use the soft
// RLIMIT_NOFILE. Windows returns an error that wraps
// errors.ErrUnsupported.
package fdlimit

import (
	"errors"
	"fmt"
)

// ErrHardLimit is the error of Raise when the hard limit, or on macOS
// kern.maxfilesperproc, is below the limit asked for. A process without privileges can't raise it.
var ErrHardLimit = errors.New("fdlimit: the hard descriptor limit is below the limit asked for")

// Raise raises the soft descriptor limit to at least n and returns the
// soft limit it leaves. A soft limit already at n or above is left as it
// is. It returns an error that wraps ErrHardLimit when the hard limit is
// below n, and leaves the soft limit unchanged then. n must be positive.
func Raise(n uint64) (uint64, error) {
	if n == 0 {
		return 0, fmt.Errorf("fdlimit: a limit of %d descriptors, not above 0", n)
	}
	return raise(n)
}
