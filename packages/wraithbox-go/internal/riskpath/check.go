package riskpath

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// checker is the state of one check.
type checker struct {
	read  Reader
	lim   limits
	steps steps
}

// owned is a change and what the flagger found from its path alone.
type owned struct {
	ch Change
	// name is the path in the form the rules match (nameKey).
	name string
	// rules are the name rules its own path matches.
	rules []Rule
	// over is whether the path is over MaxPath or MaxDepth, or has a
	// component that is a longName. Such a path can't be opened on a
	// host, and is left out of the links and the collisions.
	over bool
}

// alone flags each change by what its own path and modes show, with no
// look at the tree, at a link or at a blob. It reads each byte of a
// path a fixed number of times and folds nothing, so it needs no
// budget, and no limit on the rest of the input takes one of its flags
// away (S08-09-risky-changes, "Limits").
func alone(changes []Change) ([]Flag, []owned) {
	var flags []Flag
	own := make([]owned, len(changes))
	for i, ch := range changes {
		add := func(r Rule, detail string) {
			flags = append(flags, newFlag(ch.Path, r, detail))
		}
		own[i] = byName(ch, add)
		modes(ch, add)
	}
	return flags, own
}

// byName flags a change by its path.
func byName(ch Change, add func(Rule, string)) owned {
	name := nameKey(ch.Path)
	o := owned{ch: ch, name: name, rules: matchKey(name)}
	if limit := pathLimit(ch.Path); limit != "" {
		o.over = true
		add(RuleUnchecked, limit+": its links and collisions not checked")
	}
	if hasLongName(ch.Path) {
		o.over = true
		add(RuleUnparseablePath, "path has "+longNameProblem)
	}
	if p := pathProblem(ch.Path, name); p != "" {
		add(RuleUnparseablePath, p)
	}
	for _, r := range o.rules {
		add(r, status(ch))
	}
	if isLink(ch) {
		for _, n := range linkNames(name) {
			add(n.rule, n.detail)
		}
	}
	return o
}

// isLink reports whether a side of a change is a link. A link that is
// deleted or replaced changes what its name shows as much as a new one.
func isLink(ch Change) bool {
	return ch.OldMode == ModeLink || ch.NewMode == ModeLink
}

func status(ch Change) string {
	switch {
	case ch.OldMode == ModeNone:
		return "added"
	case ch.NewMode == ModeNone:
		return "deleted"
	}
	return "changed"
}

// modes flags new executables, executable-bit changes, gitlinks and
// modes git doesn't write.
func modes(ch Change, add func(Rule, string)) {
	for _, m := range []Mode{ch.OldMode, ch.NewMode} {
		switch m {
		case ModeNone, ModeFile, ModeExec, ModeLink, ModeGitlink:
		default:
			add(RuleMode, fmt.Sprintf("mode %06o", uint32(m)))
		}
	}
	switch {
	case ch.NewMode == ModeExec && ch.OldMode == ModeNone:
		add(RuleExecutable, "new executable")
	case ch.NewMode == ModeExec && ch.OldMode != ModeExec:
		add(RuleExecutable, fmt.Sprintf("mode %06o -> %06o", uint32(ch.OldMode), uint32(ch.NewMode)))
	case ch.OldMode == ModeExec && ch.NewMode == ModeFile:
		add(RuleExecutable, "executable bit cleared")
	}
	if ch.NewMode == ModeGitlink {
		// The ID is shown as the caller gave it, and no code indexes
		// into it (#70). Only MaxDetail cuts it, which is longer than
		// any git object ID.
		add(RuleSubmodule, "gitlink "+ch.NewID)
	}
	if detail := linkChange(ch); detail != "" {
		add(RuleLink, detail)
	}
}

// linkChange returns how a change adds, deletes or retargets a
// symbolic link, or "" when neither side is a link or the link is the
// same. Every such change is flagged RuleLink whatever its target,
// because the files below its old and its new target show at its name
// (S08-09-risky-changes, "Symbolic links"). This needs only the modes
// and IDs, so no limit takes the flag away.
func linkChange(ch Change) string {
	switch {
	case !isLink(ch):
		return ""
	case ch.OldMode == ModeNone:
		return "link added"
	case ch.NewMode == ModeNone:
		return "link deleted"
	case ch.OldMode != ModeLink:
		return "replaced by a link"
	case ch.NewMode != ModeLink:
		return "link replaced"
	case ch.OldID != ch.NewID:
		return "link retargeted"
	}
	return ""
}

// linkName is a rule and the detail of a link at a name the rule knows.
type linkName struct {
	rule   Rule
	detail string
}

// linkNames returns what a link at a path, in key form or in the form
// of nameKey, exposes by its name: a manifest's name, or the leading
// part of a name of more than one component, such as .github, whose
// target then supplies the rest of the name (S08-09-risky-changes,
// "Symbolic links").
func linkNames(k string) []linkName {
	var out []linkName
	for _, l := range leadingRules(k) {
		out = append(out, linkName{l.rule, "link at the directory of " + strings.Join(l.names, ", ")})
	}
	if r, ok := manifestRule(k); ok {
		out = append(out, linkName{r, "link at a manifest's name"})
	}
	return out
}

// linkRules returns every rule that a link at a path names: the rules
// its path matches and those of linkNames, each once.
func linkRules(k string) []Rule {
	out := matchKey(k)
	for _, n := range linkNames(k) {
		if !slices.Contains(out, n.rule) {
			out = append(out, n.rule)
		}
	}
	return out
}

// blob reads a blob with a size cap. problem is why it couldn't.
func (c *checker) blob(id string, limit int) (content []byte, problem string) {
	if c.read == nil {
		return nil, "not read"
	}
	b, err := c.read(id, limit)
	switch {
	case errors.Is(err, ErrTooLarge) || len(b) > limit:
		return nil, fmt.Sprintf("larger than %d bytes", limit)
	case err != nil:
		return nil, "unreadable"
	}
	return b, ""
}
