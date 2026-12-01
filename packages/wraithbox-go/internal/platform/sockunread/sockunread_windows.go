package sockunread

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// fionread is FIONREAD of winsock2.h, _IOR('f', 127, u_long), which
// golang.org/x/sys/windows doesn't export.
const fionread = 0x4004667F

// unread asks with WSAIoctl FIONREAD, which on a stream socket gives the
// bytes in its receive queue.
func unread(fd uintptr) (int, error) {
	var n, returned uint32
	err := windows.WSAIoctl(windows.Handle(fd), fionread, nil, 0,
		(*byte)(unsafe.Pointer(&n)), uint32(unsafe.Sizeof(n)), &returned, nil, 0)
	if err != nil {
		return 0, err
	}
	return int(n), nil
}
