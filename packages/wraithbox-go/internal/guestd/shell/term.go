package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
)

// The rules of a TERM substitution (S16-03-around-the-stream,
// "Terminfo"). wb-guestd logs them with the requested value. Neither
// refuses the shell.
const (
	// RuleTermUnknown: the guest's terminfo database has no entry for
	// the host's TERM.
	RuleTermUnknown = "shell-term-unknown"
	// RuleTermMalformed: the host's TERM isn't a terminfo name of
	// termNameOK's form, so wb-guestd doesn't look it up.
	RuleTermMalformed = "shell-term-malformed"
)

// FallbackTerm is the TERM a session gets instead of one the guest has
// no entry for (I474). macOS ships its entry.
const FallbackTerm = "xterm-256color"

// TerminfoDirs are the terminfo databases wb-guestd looks TERM up in:
// the image's own (S06-02-image-build, "Terminfo"), which #669 builds
// and names in the project users' TERMINFO_DIRS, and the one macOS
// ships. Root owns both, so a project user can't add an entry wb-guestd
// finds.
var TerminfoDirs = []string{"/usr/local/share/terminfo", "/usr/share/terminfo"}

// maxTermName bounds the TERM value wb-guestd looks up.
const maxTermName = 128

// termNameOK reports whether name has the form of a terminfo name: 1 to
// maxTermName bytes of ASCII letters, digits, '.', '_', '+' and '-',
// starting with a letter or digit. It has no '/', and isn't "." or
// "..", so the lookup stays in the database's directories
// (SEC11-root-gains-nothing: wb-guestd is root, and the value is guest
// session input).
func termNameOK(name string) bool {
	if name == "" || len(name) > maxTermName || !alnum(name[0]) {
		return false
	}
	for _, c := range []byte(name) {
		if !alnum(c) && c != '.' && c != '_' && c != '+' && c != '-' {
			return false
		}
	}
	return true
}

func alnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// hasTerminfo reports whether a database of dirs has a regular file for
// name, reached through no link below the database's directory. ncurses files an entry under a directory named for its first
// byte: the byte itself on most systems, its two hex digits on macOS.
// The name must match a directory entry exactly: a stat alone would
// match another case on the guest's case-insensitive volume, which a
// case-sensitive one doesn't. name must pass termNameOK.
func hasTerminfo(dirs []string, name string) bool {
	subs := []string{name[:1], fmt.Sprintf("%02x", name[0])}
	for _, dir := range dirs {
		for _, sub := range subs {
			if entryIn(filepath.Join(dir, sub), name) {
				return true
			}
		}
	}
	return false
}

// entryIn reports whether dir is a directory, not a link to one, and
// lists name as a regular file, not a link. A link could point out of
// the database (SEC11-root-gains-nothing), and the database macOS ships
// has none.
func entryIn(dir, name string) bool {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	// A DirEntry's type is that of the entry itself, as Lstat gives it.
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return e.Name() == name && e.Type().IsRegular()
	})
}

// guestTerm returns the TERM a session gets for the host's term, and
// the rule of a substitution, or "". It keeps term only when it is
// well formed and the guest has its entry, and otherwise returns
// FallbackTerm, which only narrows the value (I474).
func guestTerm(dirs []string, term string) (string, string) {
	if !termNameOK(term) {
		return FallbackTerm, RuleTermMalformed
	}
	if !hasTerminfo(dirs, term) {
		return FallbackTerm, RuleTermUnknown
	}
	return term, ""
}

// termSubstitution is a TERM that guestTerm replaced.
type termSubstitution struct {
	requested string
	rule      string
}

// withGuestTerm returns env with TERM replaced as guestTerm says, and
// the substitution, or nil. A setup without TERM stays without it.
func withGuestTerm(dirs []string, env []*terminalv1.EnvVar) ([]*terminalv1.EnvVar, *termSubstitution) {
	out := make([]*terminalv1.EnvVar, 0, len(env))
	var sub *termSubstitution
	for _, v := range env {
		if v.GetName() != "TERM" {
			out = append(out, v)
			continue
		}
		term, rule := guestTerm(dirs, v.GetValue())
		if rule != "" {
			sub = &termSubstitution{requested: v.GetValue(), rule: rule}
		}
		out = append(out, &terminalv1.EnvVar{Name: "TERM", Value: term})
	}
	return out, sub
}
