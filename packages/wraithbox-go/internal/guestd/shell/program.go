package shell

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/fileowner"
)

// ProgramCheck is where an agent's program must be, and whose
// (S14-00-claude-in-guest, "Starting the agent"; S14-01-install, "Into
// the image"). The zero value is production's: the guest's own root,
// and root as the owner. Tests set a temporary root, which they own.
type ProgramCheck struct {
	// Root is the directory the program's absolute path is under, ""
	// for /. Root itself is checked, and nothing above it.
	Root string
	// Owner is the user ID that must own the program and every
	// directory from Root down.
	Owner uint32
}

// errProgramUnsafe is the error of a program that fails the check.
var errProgramUnsafe = errors.New("agent program unsafe")

// Check checks the agent's program, an absolute guest path, with lstat
// from c's root down: every directory and the program must be owned by
// c's owner, not writable by group or others, and not a symbolic link,
// and the program must be an executable regular file without the setuid
// or setgid bit. A program that fails it could
// be swapped by a project user or the toolchain user, so the start is
// refused (S14-01-install, "Into the image"; SEC08-proj-isolation). It
// returns the path to start the program by.
func (c ProgramCheck) Check(program string) (string, error) {
	if !path.IsAbs(program) || path.Clean(program) != program || program == "/" {
		return "", fmt.Errorf("%w: %q isn't a clean absolute path", errProgramUnsafe, program)
	}
	at := c.Root
	if at == "" {
		at = "/"
	}
	if err := c.checkEntry(at, true); err != nil {
		return "", err
	}
	parts := strings.Split(program[1:], "/")
	for i, part := range parts {
		at = filepath.Join(at, part)
		if err := c.checkEntry(at, i < len(parts)-1); err != nil {
			return "", err
		}
	}
	return at, nil
}

// checkEntry checks one directory, or the program when dir is false.
func (c ProgramCheck) checkEntry(name string, dir bool) error {
	info, err := os.Lstat(name)
	if err != nil {
		return fmt.Errorf("%w: %w", errProgramUnsafe, err)
	}
	if reason := c.unsafe(info, dir); reason != "" {
		return fmt.Errorf("%w: %s: %s", errProgramUnsafe, name, reason)
	}
	return nil
}

// unsafe returns why info fails the check, or "".
func (c ProgramCheck) unsafe(info fs.FileInfo, dir bool) string {
	mode := info.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		return "a symbolic link"
	case dir && !mode.IsDir():
		return "not a directory"
	case !dir && !mode.IsRegular():
		return "not a regular file"
	case mode.Perm()&0o022 != 0:
		return fmt.Sprintf("mode %v, writable by its group or others", mode.Perm())
	case !dir && mode&(fs.ModeSetuid|fs.ModeSetgid) != 0:
		// The agent runs as the project user, never with the program
		// owner's rights (SEC12-least-privilege).
		return "setuid or setgid"
	case !dir && mode.Perm()&0o111 == 0:
		return "not executable"
	}
	uid, err := fileowner.UID(info)
	if err != nil {
		return err.Error()
	}
	if uid != c.Owner {
		return fmt.Sprintf("owned by user ID %d, want %d", uid, c.Owner)
	}
	return ""
}
