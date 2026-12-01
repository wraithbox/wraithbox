package sockunread

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// fionread and siocatmark are FIONREAD, _IOR('f', 127, u_long), and
// SIOCATMARK, _IOR('s', 7, u_long), of winsock2.h, which
// golang.org/x/sys/windows doesn't export.
const (
	fionread   = 0x4004667F
	siocatmark = 0x40047307
)

// unread asks with WSAIoctl FIONREAD. On a stream socket it gives what a
// single receive can read, which Winsock doesn't promise is all of the
// receive queue, and an urgent mark may end it as SIOCINQ's does on
// Linux. So when FIONREAD gives 0 and SIOCATMARK says urgent data waits,
// unread reports 1 (I950, the security review of PR #959, round 1,
// finding F1).
func unread(fd uintptr) (int, error) {
	n, err := ioctl(windows.Handle(fd), fionread)
	if err != nil || n != 0 {
		return int(n), err
	}
	// SIOCATMARK is TRUE when no urgent data waits to be read.
	noUrgent, err := ioctl(windows.Handle(fd), siocatmark)
	if err != nil {
		return 0, err
	}
	if noUrgent == 0 {
		return 1, nil
	}
	return 0, nil
}

// ioctl runs WSAIoctl code on s, which returns a 4-byte value.
func ioctl(s windows.Handle, code uint32) (uint32, error) {
	var v, returned uint32
	err := windows.WSAIoctl(s, code, nil, 0,
		(*byte)(unsafe.Pointer(&v)), uint32(unsafe.Sizeof(v)), &returned, nil, 0)
	if err != nil {
		return 0, err
	}
	return v, nil
}
