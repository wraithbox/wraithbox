package sockunread

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// sendUrgent sends b on the socket fd with MSG_OOB, as TCP urgent data.
func sendUrgent(fd uintptr, b []byte) error {
	buf := windows.WSABuf{Len: uint32(len(b)), Buf: unsafe.SliceData(b)}
	var sent uint32
	return windows.WSASend(windows.Handle(fd), &buf, 1, &sent, windows.MSG_OOB, nil, nil)
}
