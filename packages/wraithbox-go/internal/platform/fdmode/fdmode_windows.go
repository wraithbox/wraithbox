package fdmode

import (
	"errors"
	"fmt"
)

// Windows hosts are later (S12-platforms). Until they are built, Of
// returns an error that wraps errors.ErrUnsupported
// (S12-01-platform-interfaces, "Unimplemented platforms fail clearly").
var errUnsupported = fmt.Errorf("fdmode: access modes are not supported for this host yet (windows): %w", errors.ErrUnsupported)

func of(uintptr) (Access, error) { return 0, errUnsupported }
