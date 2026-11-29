// Package fdmode reads the access mode of an inherited descriptor, so a
// program can refuse a descriptor opened the wrong way before it uses
// it. wb-download checks its pipes and output files with it
// (S17-03-downloads, "Start interface").
//
// It is in internal/platform because the mechanism is per OS
// (S12-01-platform-interfaces, "Rules"). macOS and Linux read it with
// fcntl F_GETFL. Windows returns an error that wraps
// errors.ErrUnsupported.
package fdmode

// Access is how a descriptor was opened.
type Access int

// The access modes.
const (
	ReadOnly Access = iota + 1
	WriteOnly
	ReadWrite
)

// String names the mode, for the log.
func (a Access) String() string {
	switch a {
	case ReadOnly:
		return "read-only"
	case WriteOnly:
		return "write-only"
	case ReadWrite:
		return "read-write"
	}
	return "unknown"
}

// CanRead reports whether a descriptor of the mode can be read.
func (a Access) CanRead() bool { return a == ReadOnly || a == ReadWrite }

// CanWrite reports whether a descriptor of the mode can be written.
func (a Access) CanWrite() bool { return a == WriteOnly || a == ReadWrite }

// Of returns the access mode of descriptor fd. A closed descriptor is
// an error.
func Of(fd uintptr) (Access, error) { return of(fd) }
