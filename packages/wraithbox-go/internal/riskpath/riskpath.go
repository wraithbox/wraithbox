// Package riskpath is the risky-path flagger of S08-09-risky-changes. It
// takes the changes between a session's base and its branch tip and
// returns the changed paths the host or CI may run, or that change how
// git behaves, each with the rule that flagged it (SEC03-no-host-exec,
// NFR06-explained-refusals). `wb diff` and the session summary will show
// the flags (#697), and no flag holds back a land.
//
// Every path, link target and blob is guest bytes, so the flagger fails
// closed: a path it can't parse, a link it can't resolve, and a blob it
// can't read or that is over its size cap are all flagged. It matches a
// path in the form a case-insensitive file system compares it
// (S08-09-risky-changes, "How paths are matched"), follows the tree's
// symbolic links, and flags two paths that the host would see as one.
//
// One Check works in three parts, and each has its own bound
// (SEC13-bounded-resources; S08-09-risky-changes, "Limits"):
//
//   - Each change is checked on its own: its path, its name and its
//     modes. The cost is a fixed number of steps for each byte of the
//     changed paths, and nothing else in the input changes it. Folding
//     the components outside ASCII is the costly step of it, and has
//     the budget MaxFoldSteps.
//   - The tip's tree and its links are checked within MaxTreeSteps:
//     the names a link makes a change visible at, the target of a
//     changed link, and collisions.
//   - The package.json and go.mod files are compared within
//     MaxManifestSteps.
//
// A step is a byte hashed, compared, copied or read, and budget.go has
// the other costs. Over MaxFoldSteps, a change whose path has a byte
// outside ASCII is flagged with RuleUnchecked in place of its name
// rules. The second part is dropped as a whole when it runs out of
// steps or the input is over a count limit or MaxFoldSteps, and the
// third when it runs out of steps. A dropped part is flagged with
// RuleUnchecked, and the first part's flags are always returned, so a
// limit never takes away the flag of a changed file. The sort of the
// result is the one cost outside the steps. It compares the flags, and
// their number is bounded by the changes and the links.
//
// The package is pure: it doesn't read git, log or escape. The caller
// gets the changes from git, logs each flag with its rule, and passes
// every path and detail through its terminal filter before it shows
// them, since they are returned as the guest wrote them.
package riskpath

import (
	"errors"
	"fmt"
	"sort"
	"strings"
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
// The IDs are git object IDs as the caller got them, and no code
// indexes into one (#70's crash).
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
	// with. A nil Tree is flagged with RuleUnchecked, since the flagger
	// then sees only the changed paths. A link that is in both Changes
	// and Tree counts once toward MaxLinks.
	Tree []Entry
	// Read returns blob content. A nil Read flags every change whose
	// content the flagger would read.
	Read Reader
}

// Flag is one flagged path. Path and Detail are guest bytes and need
// the caller's terminal filter before they are shown. Path is empty
// for a flag about the whole input, and is otherwise a path of the
// input, whole. Detail is at most MaxDetail bytes.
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

// The count limits of one Check (S08-09-risky-changes, "Limits"). Over
// one of the first three, the tree and its links aren't checked: Check
// returns one RuleUnchecked flag that says which limit, and still
// checks each change on its own. A changed path or a link over one of
// the last two is flagged with RuleUnchecked and left out of the tree
// part. The flagger also doesn't build a path longer than these two
// when it follows links, and flags the change or link instead.
const (
	MaxChanges = 100_000
	MaxTree    = 1_000_000
	MaxLinks   = 10_000
	MaxPath    = 4096
	MaxDepth   = 128
)

// limits are the limits of one check. Tests lower them.
type limits struct {
	changes, tree, links                int
	foldSteps, treeSteps, manifestSteps int64
}

var defaultLimits = limits{
	changes: MaxChanges, tree: MaxTree, links: MaxLinks,
	foldSteps: MaxFoldSteps, treeSteps: MaxTreeSteps, manifestSteps: MaxManifestSteps,
}

// Check returns the flags of in, grouped by rule in the order of Rules.
// The result doesn't depend on the order of in.Changes or in.Tree.
func Check(in Input) []Group {
	groups, _ := check(in, defaultLimits)
	return groups
}

// check is Check with the limits given, and returns the steps it took.
func check(in Input, lim limits) ([]Group, steps) {
	if len(in.Changes) == 0 {
		return nil, steps{}
	}
	c := &checker{read: in.Read, lim: lim}
	flags, own := c.alone(in.Changes)
	if in.Tree == nil {
		flags = append(flags, Flag{Rule: RuleUnchecked, Detail: "no tree given: links and collisions with unchanged paths not checked"})
	}
	found := c.inTree(in, own)
	flags = append(flags, found.flags...)
	flags = append(flags, c.manifests(append(ownManifests(own), found.manifests...))...)
	return group(flags), c.steps
}

// pathLimit returns which limit a path is over, or "".
func pathLimit(p string) string {
	switch {
	case len(p) > MaxPath:
		return fmt.Sprintf("path longer than %d bytes", MaxPath)
	case strings.Count(p, "/") >= MaxDepth:
		return fmt.Sprintf("path has more than %d components", MaxDepth)
	}
	return ""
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
