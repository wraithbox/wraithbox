//go:build windows

package filelimit

import (
	"errors"
	"testing"
)

// TestUnsupported is the platform contract test for an OS without a
// file size limit: Set fails with an error that wraps
// errors.ErrUnsupported (S12-01-platform-interfaces, "Unimplemented
// platforms fail clearly").
func TestUnsupported(t *testing.T) {
	if err := Set(1 << 20); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Set: %v, want errors.ErrUnsupported", err)
	}
}
