package riskpath

import (
	"errors"
	"fmt"
	"strings"
)

// checker is the state of one check.
type checker struct {
	read  Reader
	lim   limits
	steps steps
	// unfolded is whether the changed paths are over lim.foldSteps.
	unfolded bool
}

// owned is a change and what the flagger found from its path alone.
type owned struct {
	ch Change
	// key is the path in key form, or "" for a change that is unkeyed.
	key string
	// rules are the name rules its own path matches.
	rules []Rule
	// over is whether the path is over MaxPath or MaxDepth, or unkeyed.
	// Such a change is left out of the tree part.
	over bool
}

// uncheckedName is the detail of a change whose path has bytes outside
// ASCII in a check that is over MaxFoldSteps.
const uncheckedName = "name not matched: the changed paths outside ASCII cost more than %d steps"

// alone flags each change by what its own path and modes show, with no
// look at the tree, at a link or at a blob. It runs on every change
// whatever the count limits say, so a named file is flagged in any
// input (S08-09-risky-changes, "Limits").
//
// Its cost is in proportion to the bytes of the changed paths, and the
// part of it that folds the components outside ASCII has the budget
// lim.foldSteps. Over it, no component is folded: each change whose
// path has a byte outside ASCII is flagged with RuleUnchecked in place
// of its name rules, and c.unfolded is set. The cost is added up before
// any work, so the order of the changes doesn't decide who is flagged.
func (c *checker) alone(changes []Change) ([]Flag, []owned) {
	var fold int64
	for _, ch := range changes {
		fold += foldCost(ch.Path)
	}
	c.steps.own += int64(len(changes))
	c.unfolded = fold > c.lim.foldSteps
	var flags []Flag
	own := make([]owned, len(changes))
	for i, ch := range changes {
		add := func(r Rule, detail string) {
			flags = append(flags, newFlag(ch.Path, r, detail))
		}
		if c.unfolded && !isASCII(ch.Path) {
			own[i] = c.unkeyed(ch, add)
		} else {
			own[i] = c.keyed(ch, add)
		}
		modes(ch, add)
	}
	return flags, own
}

// foldCost returns the steps that key takes to fold the components of p
// that aren't ASCII.
func foldCost(p string) int64 {
	if isASCII(p) {
		return 0
	}
	var cost int64
	for c := range strings.SplitSeq(p, "/") {
		if !isASCII(c) {
			cost += stepsPerFoldByte * int64(len(c))
		}
	}
	return cost
}

// keyed flags a change by its path.
func (c *checker) keyed(ch Change, add func(Rule, string)) owned {
	k, cost := key(ch.Path)
	c.steps.own += cost + int64(len(ch.Path)+len(k)) + stepsPerItem
	o := owned{ch: ch, key: k, rules: matchKey(k)}
	if limit := pathLimit(ch.Path); limit != "" {
		o.over = true
		add(RuleUnchecked, limit+": its links and collisions not checked")
	}
	if p := pathProblem(ch.Path, k); p != "" {
		add(RuleUnparseablePath, p)
	}
	for _, r := range o.rules {
		add(r, status(ch))
	}
	if ch.NewMode == ModeLink {
		for _, n := range linkNames(k) {
			add(n.rule, n.detail)
		}
	}
	return o
}

// unkeyed flags a change whose path the check doesn't fold. The path
// problems that need no key are still flagged.
func (c *checker) unkeyed(ch Change, add func(Rule, string)) owned {
	c.steps.own += int64(len(ch.Path)) + stepsPerItem
	add(RuleUnchecked, fmt.Sprintf(uncheckedName, c.lim.foldSteps))
	if p := pathProblem(ch.Path, ch.Path); p != "" {
		add(RuleUnparseablePath, p)
	}
	return owned{ch: ch, over: true}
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
}

// named is a rule and the detail of a link at a name the rule knows.
type named struct {
	rule   Rule
	detail string
}

// linkNames returns what a link at a path in key form exposes by its
// name: a manifest's name, or the leading part of a name of more than
// one component, such as .github, whose target then supplies the rest
// of the name (S08-09-risky-changes, "Symbolic links").
func linkNames(k string) []named {
	var out []named
	for _, l := range leadingRules(k) {
		out = append(out, named{l.rule, "link at the directory of " + strings.Join(l.names, ", ")})
	}
	if r, ok := manifestRule(k); ok {
		out = append(out, named{r, "link at a manifest's name"})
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
