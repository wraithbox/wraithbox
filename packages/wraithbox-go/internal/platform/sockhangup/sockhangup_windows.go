package sockhangup

import (
	"errors"
	"syscall"
)

// hungUp refuses on Windows: no stream reaches wb-proxyd on an AF_UNIX
// socket there until Windows hosts are built (S12-01-platform-interfaces,
// "Socket hang-up"), and callers fail closed on the error.
func hungUp(uintptr) (bool, error) {
	return false, errors.ErrUnsupported
}

// wait refuses on Windows, as hungUp does.
func wait(syscall.RawConn, <-chan struct{}) (bool, error) {
	return false, errors.ErrUnsupported
}
