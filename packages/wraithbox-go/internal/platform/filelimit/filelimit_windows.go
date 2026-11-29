package filelimit

import (
	"errors"
	"fmt"
)

// Windows hosts are later (S12-platforms). Until they are built, Set
// returns an error that wraps errors.ErrUnsupported
// (S12-01-platform-interfaces, "Unimplemented platforms fail clearly").
var errUnsupported = fmt.Errorf("filelimit: a file size limit is not supported for this host yet (windows): %w", errors.ErrUnsupported)

func set(int64) error { return errUnsupported }
