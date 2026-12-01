// Package riskpath is the risky-path flagger of S08-09-risky-changes. It
// takes the changes between a session's base and its branch tip and
// returns the changed paths the host or CI may run, or that change how
// git behaves, each with the rule that flagged it (SEC03-no-host-exec,
// NFR06-explained-refusals). `wb diff` and the session summary show the
// flags, and no flag holds back a land.
//
// Every path, link target and blob is guest bytes, so the flagger fails
// closed: a path it can't parse, a link it can't resolve and a blob it
// can't read or that is over its size cap are all flagged. It matches a
// path in the form a case-insensitive file system compares it
// (S08-09-risky-changes, "How paths are matched"), follows the tree's
// symbolic links, and flags two paths that the host would see as one.
//
// The package is pure: it doesn't read git, log or escape. The caller
// gets the changes from git, logs each flag with its rule, and passes
// every path and detail through its terminal filter before it shows
// them, since they are returned as the guest wrote them.
package riskpath

import (
	"errors"
	"sort"
)

// Mode is a git file mode, as `git diff-tree --raw` prints it in octal.
// ModeNone is the side of a change where the path doesn't exist.
type Mode uint32

// The git file modes. Any other mode is flagged with RuleMode.
const (
	ModeNone    Mode = 0
	ModeFile    Mode = 0o100644
	ModeExec    Mode = 0o100755
	ModeLink    Mode = 0o120000
	ModeGitlink Mode = 0o160000
)

// Change is one changed path between the session's base and its tip.
// The IDs are git object IDs as the caller got them, never sliced
// (#70's crash).
type Change struct {
	Path    string
	OldMode Mode
	NewMode Mode
	OldID   string
	NewID   string
}

// Entry is one path of the tip's tree, as `git ls-tree -r` lists it.
type Entry struct {
	Path string
	Mode Mode
	ID   string
}

// ErrTooLarge is what a Reader returns for a blob longer than its limit.
var ErrTooLarge = errors.New("riskpath: blob larger than the limit")

// Reader returns the content of the blob with the given ID. It returns
// ErrTooLarge, and not a prefix, when the blob is longer than limit
// bytes. The flagger treats a longer result as too large as well.
type Reader func(id string, limit int) ([]byte, error)

// The size caps of the content reads (S08-09-risky-changes, "How the
// flagger reads a change"). A link target longer than PATH_MAX doesn't
// resolve on the host, and a manifest over 1 MiB is flagged unread.
const (
	MaxLinkTarget = 4096
	MaxManifest   = 1 << 20
)

// Input is what Check flags.
type Input struct {
	// Changes are the changed paths, as `git diff-tree -r --no-renames`
	// lists them.
	Changes []Change
	// Tree is every path of the tip's tree. It finds the links that
	// lead to a changed path and the paths a changed path collides
	// with. Without it, the flagger sees only the changed paths.
	Tree []Entry
	// Read returns blob content. A nil Read flags every change whose
	// content the flagger would read.
	Read Reader
}

// Flag is one flagged path. Path and Detail are guest bytes and need
// the caller's terminal filter before they are shown.
type Flag struct {
	Path   string
	Rule   Rule
	Detail string
}

// Group is the flags of one rule, sorted by path and detail.
type Group struct {
	Rule  Rule
	Flags []Flag
}

// Check returns the flags of in, grouped by rule in the order of Rules.
// The result doesn't depend on the order of in.Changes or in.Tree.
func Check(in Input) []Group {
	c := newChecker(in)
	var flags []Flag
	for _, ch := range in.Changes {
		flags = append(flags, c.change(ch)...)
	}
	return group(flags)
}

// group sorts flags, drops the duplicates and groups them by rule.
func group(flags []Flag) []Group {
	rank := map[Rule]int{}
	for i, r := range Rules {
		rank[r] = i
	}
	sort.Slice(flags, func(i, j int) bool {
		a, b := flags[i], flags[j]
		if a.Rule != b.Rule {
			return rank[a.Rule] < rank[b.Rule]
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Detail < b.Detail
	})
	var out []Group
	for i, f := range flags {
		if i > 0 && f == flags[i-1] {
			continue
		}
		if len(out) == 0 || out[len(out)-1].Rule != f.Rule {
			out = append(out, Group{Rule: f.Rule})
		}
		g := &out[len(out)-1]
		g.Flags = append(g.Flags, f)
	}
	return out
}
