// Package filelimit sets the calling process's file size limit, the
// largest file it can write. A write past it fails with EFBIG: the Go
// runtime ignores SIGXFSZ, so the signal doesn't end the process.
//
// wb-download sets it first thing in main to its entry's limit
// (S17-03-downloads, "Entries", SEC13-bounded-resources). It is in
// internal/platform because the mechanism is per OS
// (S12-01-platform-interfaces, "Rules"). macOS and Linux use
// RLIMIT_FSIZE. Windows returns an error that wraps
// errors.ErrUnsupported.
package filelimit

import "fmt"

// Set lowers both the soft and the hard file size limit to n bytes. A
// process without privileges can't raise the hard limit again, so
// nothing later in the process undoes it. n must be positive.
func Set(n int64) error {
	if n <= 0 {
		return fmt.Errorf("filelimit: a limit of %d bytes, not above 0", n)
	}
	return set(n)
}
