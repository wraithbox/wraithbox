//go:build windows

package fdmode

import (
	"errors"
	"testing"
)

// TestUnsupported is the platform contract test for an OS without
// access modes: Of fails with an error that wraps errors.ErrUnsupported
// (S12-01-platform-interfaces, "Unimplemented platforms fail clearly").
func TestUnsupported(t *testing.T) {
	if _, err := Of(0); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Of: %v, want errors.ErrUnsupported", err)
	}
}
