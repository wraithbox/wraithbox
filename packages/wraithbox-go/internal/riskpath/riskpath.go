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
// A limit takes work away in a fixed order, and never the flag of a
// changed file (SEC13-bounded-resources; S08-09-risky-changes,
// "Limits"):
//
//   - Each change is checked on its own: its path, its name and its
//     modes. This reads each byte of the changed paths a fixed number
//     of times and has no budget, so no limit takes one of these flags
//     away.
//   - The links are followed within MaxLinkSteps and MaxLinks: the
//     names a link makes a change visible at, and the target of a
//     changed link. Only the links spend that budget, and the changed
//     paths where they walk the index of the links. Over a limit, each
//     link of the tree at a name of a rule is flagged by that rule as
//     not followed.
//   - Collisions are checked within MaxCollisionSteps, MaxChanges and
//     MaxTree. Over a limit, collisions aren't checked, and nothing
//     else is lost.
//   - The package.json and go.mod files are compared within
//     MaxManifestSteps. Over it, each is flagged by its rule as not
//     compared.
//
// A part that is over a limit is also flagged with RuleUnchecked.
// budget.go says what a step is and which work has no budget.
//
// The package is pure: it doesn't read git, log or escape. The caller
// gets the changes from git, logs each flag with its rule, and passes
// every path and detail through its terminal filter before it shows
// them, since they are returned as the guest wrote them.
package riskpath

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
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
// MaxLinks, the links aren't followed. Over MaxChanges or MaxTree,
// collisions aren't checked. Check then returns one RuleUnchecked flag
// that says which limit, and still checks each change on its own. A
// changed path or a link over MaxPath or MaxDepth is flagged with
// RuleUnchecked and left out of the links and the collisions. The
// flagger also doesn't build a path longer than these two when it
// follows links, and flags the change or link instead.
const (
	MaxChanges = 100_000
	MaxTree    = 1_000_000
	MaxLinks   = 10_000
	MaxPath    = 4096
	MaxDepth   = 128
)

// limits are the limits of one check. Tests lower them.
type limits struct {
	changes, tree, links                     int
	linkSteps, collisionSteps, manifestSteps int64
}

var defaultLimits = limits{
	changes: MaxChanges, tree: MaxTree, links: MaxLinks,
	linkSteps: MaxLinkSteps, collisionSteps: MaxCollisionSteps, manifestSteps: MaxManifestSteps,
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
	flags, own := alone(in.Changes)
	if in.Tree == nil {
		flags = append(flags, Flag{Rule: RuleUnchecked, Detail: "no tree given: links and collisions with unchanged paths not checked"})
	}
	found := c.links(in, own)
	flags = append(flags, found.flags...)
	flags = append(flags, c.collisions(in, own)...)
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

// group sorts flags, drops the duplicates and groups them by rule. It
// sorts the distinct paths once, looks up the rank of each flag's rule
// and path once, and then sorts the flags by those ranks, so the long
// paths of many flags aren't hashed or compared again at each
// comparison.
func group(flags []Flag) []Group {
	rule := map[Rule]int{}
	for i, r := range Rules {
		rule[r] = i
	}
	rank := pathRanks(flags)
	type ranked struct {
		rule, path int
		f          Flag
	}
	keyed := make([]ranked, len(flags))
	for i, f := range flags {
		keyed[i] = ranked{rule: rule[f.Rule], path: rank[f.Path], f: f}
	}
	slices.SortFunc(keyed, func(a, b ranked) int {
		if c := cmp.Compare(a.rule, b.rule); c != 0 {
			return c
		}
		if c := cmp.Compare(a.path, b.path); c != 0 {
			return c
		}
		return strings.Compare(a.f.Detail, b.f.Detail)
	})
	var out []Group
	for i, k := range keyed {
		f := k.f
		if i > 0 && f == keyed[i-1].f {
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

// pathRanks returns the place of each path of flags in sorted order.
func pathRanks(flags []Flag) map[string]int {
	rank := map[string]int{}
	var paths []string
	for _, f := range flags {
		if _, ok := rank[f.Path]; !ok {
			rank[f.Path] = 0
			paths = append(paths, f.Path)
		}
	}
	slices.Sort(paths)
	for i, p := range paths {
		rank[p] = i
	}
	return rank
}
