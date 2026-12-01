package riskpath

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// checker holds what Check knows about the whole tree while it flags
// one change at a time.
type checker struct {
	read Reader
	// links are the tree's links, sorted.
	links []link
	// targets maps a link's path and ID to its target, so each link is
	// read once.
	targets map[string]linkTarget
	// names maps the key of each path of the tree, and of each of its
	// directories, to the paths that have that key.
	names map[string]map[string]bool
}

type linkTarget struct {
	raw     string
	key     string
	problem string
}

func newChecker(in Input) *checker {
	c := &checker{read: in.Read, targets: map[string]linkTarget{}, names: map[string]map[string]bool{}}
	entries := append([]Entry(nil), in.Tree...)
	for _, ch := range in.Changes {
		if ch.NewMode != ModeNone {
			entries = append(entries, Entry{Path: ch.Path, Mode: ch.NewMode, ID: ch.NewID})
		}
	}
	for _, e := range entries {
		c.addName(e.Path)
		id := e.Path + "\x00" + e.ID
		if _, done := c.targets[id]; done || e.Mode != ModeLink {
			continue
		}
		t := c.target(e.Path, e.ID)
		c.targets[id] = t
		c.links = append(c.links, link{path: e.Path, key: key(e.Path), target: t.key, problem: t.problem})
	}
	sortLinks(c.links)
	return c
}

// addName records p and each of its directories under their keys.
func (c *checker) addName(p string) {
	for i := 1; i <= len(p); i++ {
		if i < len(p) && p[i] != '/' {
			continue
		}
		raw := p[:i]
		k := key(raw)
		if c.names[k] == nil {
			c.names[k] = map[string]bool{}
		}
		c.names[k][raw] = true
	}
}

// target reads and resolves the link with the given ID at p.
func (c *checker) target(p, id string) linkTarget {
	b, problem := c.blob(id, MaxLinkTarget)
	if problem != "" {
		return linkTarget{problem: "link target " + problem}
	}
	k, problem := resolveTarget(p, string(b))
	return linkTarget{raw: string(b), key: k, problem: problem}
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

// change returns the flags of one change.
func (c *checker) change(ch Change) []Flag {
	var out []Flag
	add := func(r Rule, detail string) {
		out = append(out, Flag{Path: ch.Path, Rule: r, Detail: detail})
	}
	if p := pathProblem(ch.Path); p != "" {
		add(RuleUnparseablePath, p)
	}
	c.nameFlags(ch, add)
	c.modes(ch, add)
	if ch.NewMode == ModeLink {
		c.linkChange(ch, add)
	}
	if ch.NewMode != ModeNone {
		c.collisions(ch.Path, add)
	}
	if ch.NewMode == ModeFile || ch.NewMode == ModeExec {
		c.content(ch, add)
	}
	return out
}

// nameFlags flags the name rules a change's path matches, directly or at
// a path a link makes it visible at (S08-09-risky-changes, "Symbolic
// links").
func (c *checker) nameFlags(ch Change, add func(Rule, string)) {
	k := key(ch.Path)
	done := map[Rule]bool{}
	for _, r := range matchKey(k) {
		done[r] = true
		add(r, status(ch))
	}
	as, ok := aliases(k, c.links)
	if !ok {
		add(RuleLinkTarget, fmt.Sprintf("visible at more than %d paths through links", maxAliases))
	}
	for _, a := range as {
		for _, r := range matchKey(a.key) {
			if !done[r] {
				done[r] = true
				add(r, status(ch)+" through link "+a.via)
			}
		}
	}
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
func (c *checker) modes(ch Change, add func(Rule, string)) {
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
		// The ID is shown whole, never sliced (#70).
		add(RuleSubmodule, "gitlink "+ch.NewID)
	}
}

// linkChange flags a changed link whose target leaves the tree or can't
// be resolved, and the rules its target matches.
func (c *checker) linkChange(ch Change, add func(Rule, string)) {
	t := c.targets[ch.Path+"\x00"+ch.NewID]
	if t.problem != "" {
		add(RuleLinkTarget, t.problem)
		return
	}
	keys, problem := follow(t.key, c.links)
	if problem != "" {
		add(RuleLinkTarget, problem)
	}
	done := map[Rule]bool{}
	for _, k := range keys {
		for _, r := range matchKey(k) {
			if !done[r] {
				done[r] = true
				add(r, "link to "+t.raw)
			}
		}
	}
}

// collisions flags a changed path when it, or one of its directories,
// has the key of another path of the tree: the two are one file on a
// case-insensitive host (S08-09-risky-changes, "Collisions").
func (c *checker) collisions(p string, add func(Rule, string)) {
	for i := 1; i <= len(p); i++ {
		if i < len(p) && p[i] != '/' {
			continue
		}
		var others []string
		for o := range c.names[key(p[:i])] {
			if o != p[:i] {
				others = append(others, o)
			}
		}
		if len(others) == 0 {
			continue
		}
		sort.Strings(others)
		add(RuleCollision, "same file as "+strings.Join(others, ", "))
	}
}
