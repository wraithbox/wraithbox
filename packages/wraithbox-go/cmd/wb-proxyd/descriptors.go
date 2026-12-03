package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/egressmsg"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/eventchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdchan"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fdmode"
)

// The descriptors of wb-proxyd's start interface (S04-13-proxyd-start,
// "Start interface").
const (
	logFD        = 2
	controlFD    = 3
	eventsFD     = 4
	accountingFD = 5
)

// channels are the inherited descriptors, each checked.
type channels struct {
	control    *fdchan.Channel
	events     *fdchan.Channel
	accounting *fdchan.Channel
}

// close closes each channel that is open.
func (c *channels) close() {
	for _, ch := range []*fdchan.Channel{c.control, c.events, c.accounting} {
		if ch != nil {
			_ = ch.Close()
		}
	}
}

// inherited says, indexed by descriptor, which descriptors of the start
// interface were as it needs them when run began: 0 and 1 the null
// device, 2 to 5 open.
type inherited [accountingFD + 1]bool

// openAtStart records which descriptors of the start interface are open.
// run calls it first, before anything opens a descriptor, and decides
// nothing on it: openDescriptors refuses a descriptor that was closed
// then. fdchan.New takes a channel through net.FileConn, which
// duplicates the descriptor into the lowest free number. Without the
// record, a start without its event channel would take the duplicate of
// the control channel, at descriptor 4, as the event channel.
func openAtStart() inherited {
	var in inherited
	in[0] = isNull(os.Stdin)
	in[1] = isNull(os.Stdout)
	for fd := logFD; fd <= accountingFD; fd++ {
		_, err := fdmode.Of(uintptr(fd))
		in[fd] = err == nil
	}
	return in
}

// openDescriptors checks each descriptor of the start interface and
// takes it. It refuses one that wasn't open when run began (in), and
// fdchan.New refuses a descriptor that isn't a connected AF_UNIX
// SOCK_DGRAM socket. On an error every descriptor it took is closed.
//
// First it refuses any open descriptor above accountingFD: wb-proxyd
// inherits the start interface's descriptors and no other
// (S04-13-proxyd-start, "Start interface"; SEC12-least-privilege). The
// walk comes before anything in wb-proxyd after the confinement opens a
// descriptor of its own.
func openDescriptors(in inherited) (*channels, error) {
	extra, err := fdchan.FirstOpenFrom(accountingFD + 1)
	switch {
	case err != nil:
		return nil, fmt.Errorf("the descriptors above %d: %w", accountingFD, err)
	case extra >= 0:
		return nil, fmt.Errorf("descriptor %d is open, and the start interface ends at %d", extra, accountingFD)
	}
	for fd := range in {
		switch {
		case in[fd]:
		case fd < logFD:
			return nil, fmt.Errorf("descriptor %d isn't %s", fd, os.DevNull)
		default:
			return nil, fmt.Errorf("descriptor %d wasn't open at the start", fd)
		}
	}
	if err := checkLog(); err != nil {
		return nil, err
	}
	c := &channels{}
	var errs []error
	open := func(fd uintptr, name string, maxRecord int) *fdchan.Channel {
		ch, err := fdchan.New(os.NewFile(fd, name), maxRecord)
		if err != nil {
			errs = append(errs, fmt.Errorf("descriptor %d, the %s: %w", fd, name, err))
		}
		return ch
	}
	c.control = open(controlFD, "control channel", egressmsg.MaxRecord)
	c.events = open(eventsFD, "event channel", eventchan.MaxRecord)
	c.accounting = open(accountingFD, "accounting channel", egressmsg.MaxRecord)
	if err := errors.Join(errs...); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

// isNull reports whether f is the null device. The check runs before the
// confinement, which denies the device's metadata.
func isNull(f *os.File) bool {
	got, err := f.Stat()
	if err != nil {
		return false
	}
	want, err := os.Stat(os.DevNull)
	return err == nil && os.SameFile(got, want)
}

// checkLog checks that descriptor 2 is a pipe open for writing, which
// wb-hostd reads the log from.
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
