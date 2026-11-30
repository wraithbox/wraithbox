package main

import (
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"syscall"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdmode"
)

// The descriptors of the start interface (S04-05-helper-programs,
// "`wb-release-check`").
const (
	logFD       = 2
	resultFD    = 3
	manifestFD  = 4
	signatureFD = 5
	binaryFD    = 6
	// firstExtraFD is the first descriptor that must be closed.
	firstExtraFD = 7
)

// descriptors are the checked descriptors of the start interface.
type descriptors struct {
	result                   net.Conn
	manifest, signature, bin *os.File
}

func (d *descriptors) close() {
	_ = d.result.Close()
	for _, f := range []*os.File{d.manifest, d.signature, d.bin} {
		_ = f.Close()
	}
}

// fromStart is a reader of f's bytes from offset 0, with pread, so the
// check neither depends on nor moves the offset the descriptor shares
// with wb-hostd's (S14-01-install, "The checked bytes").
func fromStart(f *os.File) io.Reader {
	return io.NewSectionReader(f, 0, math.MaxInt64)
}

// openDescriptors checks each descriptor of the start interface and
// takes it. The log must be a pipe open for writing, the result channel
// a connected Unix-domain stream socket open for reading and writing,
// and the three release files regular files open for reading only. No
// descriptor past them is open: wb-release-check inherits the start
// interface's descriptors and no other (SEC12-least-privilege).
func openDescriptors() (*descriptors, error) {
	if err := checkLog(); err != nil {
		return nil, err
	}
	switch extra, err := fdchan.FirstOpenFrom(firstExtraFD); {
	case err != nil:
		return nil, fmt.Errorf("the descriptors from %d: %w", firstExtraFD, err)
	case extra >= 0:
		return nil, fmt.Errorf("descriptor %d is open, and the start interface ends at %d", extra, firstExtraFD-1)
	}
	result, err := checkResult()
	if err != nil {
		return nil, err
	}
	d := &descriptors{result: result}
	files := []struct {
		fd   uintptr
		name string
		dst  **os.File
	}{
		{manifestFD, "manifest", &d.manifest},
		{signatureFD, "signature", &d.signature},
		{binaryFD, "binary", &d.bin},
	}
	for _, f := range files {
		file, err := checkFile(f.fd, f.name)
		if err != nil {
			_ = result.Close()
			return nil, err
		}
		*f.dst = file
	}
	return d, nil
}

// checkLog checks that descriptor 2, the log pipe, is a pipe open for
// writing: a log that can't be written loses every decision
// (SEC10-audit). It uses os.Stderr, which already holds descriptor 2, so
// that no second *os.File closes it.
func checkLog() error {
	mode, err := fdmode.Of(logFD)
	if err != nil {
		return fmt.Errorf("descriptor %d, the log pipe: %w", logFD, err)
	}
	if !mode.CanWrite() {
		return fmt.Errorf("descriptor %d, the log pipe, is %s", logFD, mode)
	}
	info, err := os.Stderr.Stat()
	if err != nil {
		return fmt.Errorf("descriptor %d, the log pipe: %w", logFD, err)
	}
	if info.Mode().Type() != os.ModeNamedPipe {
		return fmt.Errorf("descriptor %d, the log pipe, is of type %s", logFD, info.Mode().Type())
	}
	return nil
}

// checkResult takes descriptor 3, the result channel, which must be a
// connected Unix-domain stream socket open for reading and writing. A
// listening or unconnected socket has no peer, and is refused here
// rather than at the first write. net.FileConn duplicates the
// descriptor, so the original is closed here.
func checkResult() (net.Conn, error) {
	const name = "result channel"
	mode, err := fdmode.Of(resultFD)
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", resultFD, name, err)
	}
	if mode != fdmode.ReadWrite {
		return nil, fmt.Errorf("descriptor %d, the %s, is %s", resultFD, name, mode)
	}
	f := os.NewFile(resultFD, name)
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", resultFD, name, err)
	}
	if info.Mode().Type() != os.ModeSocket {
		return nil, fmt.Errorf("descriptor %d, the %s, is of type %s", resultFD, name, info.Mode().Type())
	}
	family, typ, err := fdchan.SocketType(f)
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", resultFD, name, err)
	}
	if family != syscall.AF_UNIX || typ != syscall.SOCK_STREAM {
		return nil, fmt.Errorf("descriptor %d, the %s, isn't a Unix-domain stream socket", resultFD, name)
	}
	if err := fdchan.Connected(f); err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s, has no peer: %w", resultFD, name, err)
	}
	conn, err := net.FileConn(f)
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", resultFD, name, err)
	}
	return conn, nil
}

// checkFile takes descriptor fd, which must be a regular file open for
// reading only.
func checkFile(fd uintptr, name string) (*os.File, error) {
	mode, err := fdmode.Of(fd)
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", fd, name, err)
	}
	if mode != fdmode.ReadOnly {
		return nil, fmt.Errorf("descriptor %d, the %s, is %s", fd, name, mode)
	}
	f := os.NewFile(fd, name)
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("descriptor %d, the %s: %w", fd, name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("descriptor %d, the %s, is of type %s", fd, name, info.Mode().Type())
	}
	return f, nil
}
