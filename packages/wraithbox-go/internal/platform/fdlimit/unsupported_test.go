//go:build windows

package fdlimit

import (
	"errors"
	"testing"
)

// TestUnsupported is the platform contract test for an OS without a
// descriptor limit: Raise fails with an error that wraps
// errors.ErrUnsupported (S12-01-platform-interfaces, "Unimplemented
// platforms fail clearly").
func TestUnsupported(t *testing.T) {
	if _, err := Raise(1024); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Raise: %v, want errors.ErrUnsupported", err)
	}
}
