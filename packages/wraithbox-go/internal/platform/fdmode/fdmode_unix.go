//go:build darwin || linux

package fdmode

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func of(fd uintptr) (Access, error) {
	flags, err := unix.FcntlInt(fd, unix.F_GETFL, 0)
	if err != nil {
		return 0, fmt.Errorf("fdmode: fcntl F_GETFL on descriptor %d: %w", fd, err)
	}
	switch flags & unix.O_ACCMODE {
	case unix.O_RDONLY:
		return ReadOnly, nil
	case unix.O_WRONLY:
		return WriteOnly, nil
	case unix.O_RDWR:
		return ReadWrite, nil
	}
	return 0, fmt.Errorf("fdmode: descriptor %d has access mode %#x", fd, flags&unix.O_ACCMODE)
}
