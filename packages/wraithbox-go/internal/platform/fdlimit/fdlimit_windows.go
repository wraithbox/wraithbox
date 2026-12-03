package fdlimit

import (
	"errors"
	"fmt"
)

// Windows hosts are later (S12-platforms). Until they are built, Raise
// returns an error that wraps errors.ErrUnsupported
// (S12-01-platform-interfaces, "Unimplemented platforms fail clearly").
var errUnsupported = fmt.Errorf("fdlimit: a descriptor limit is not supported for this host yet (windows): %w", errors.ErrUnsupported)

func raise(uint64) (uint64, error) { return 0, errUnsupported }
