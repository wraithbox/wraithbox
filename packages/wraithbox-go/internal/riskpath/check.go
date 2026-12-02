package riskpath

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// checker holds what Check knows about the whole tree while it flags
// one change at a time.
type checker struct {
	read  Reader
	links *linkIndex
	// targets maps a link's path and ID to its target.
	targets map[string]linkTarget
	// blobs caches each link target read, by blob ID, so many links to
	// one blob cost one read and one copy.
	blobs map[string]blobRead
	// resolved caches each target by the link's directory and blob ID.
	resolved map[string]linkTarget
	names    *nameTree
}

type linkTarget struct {
	raw     string
	key     string
	problem string
}

type blobRead struct {
	content string
	problem string
}

// newChecker indexes the tree and the new side of the changes. The
// caller has dropped the paths over the limits.
func newChecker(changes []Change, tree []Entry, read Reader) *checker {
	c := &checker{
		read: read, targets: map[string]linkTarget{}, blobs: map[string]blobRead{},
		resolved: map[string]linkTarget{}, names: newNameTree(),
	}
	var links []link
	addEntry := func(e Entry, changed bool) {
		c.names.add(e.Path)
		id := e.Path + "\x00" + e.ID
		if _, done := c.targets[id]; done || e.Mode != ModeLink {
			return
		}
		t := c.target(e.Path, e.ID)
		c.targets[id] = t
		links = append(links, link{path: e.Path, key: key(e.Path), target: t.key, problem: t.problem, changed: changed})
	}
	for _, ch := range changes {
		if ch.NewMode != ModeNone {
			addEntry(Entry{Path: ch.Path, Mode: ch.NewMode, ID: ch.NewID}, true)
		}
	}
	for _, e := range tree {
		addEntry(e, false)
	}
	c.links = newLinkIndex(links)
	return c
}

// target reads and resolves the link with the given ID at p.
func (c *checker) target(p, id string) linkTarget {
	dir, _ := path.Split(p)
	if t, ok := c.resolved[dir+"\x00"+id]; ok {
		return t
	}
	b, ok := c.blobs[id]
	if !ok {
		content, problem := c.blob(id, MaxLinkTarget)
		b = blobRead{content: string(content), problem: problem}
		c.blobs[id] = b
	}
	var t linkTarget
	if b.problem != "" {
		t = linkTarget{problem: "link target " + b.problem}
	} else {
		k, problem := resolveTarget(p, b.content)
		t = linkTarget{raw: b.content, key: k, problem: problem}
	}
	c.resolved[dir+"\x00"+id] = t
	return t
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
	k := key(ch.Path)
	as, ok := c.links.aliases(k)
	if !ok {
		add(RuleLinkTarget, fmt.Sprintf("visible at more than %d paths through links", maxAliases))
	}
	nameFlags(ch, k, as, add)
	c.modes(ch, add)
	if ch.NewMode == ModeLink {
		c.linkChange(ch, k, as, add)
	}
	if ch.NewMode != ModeNone {
		if d := c.names.collision(ch.Path); d != "" {
			add(RuleCollision, d)
		}
	}
	if ch.NewMode == ModeFile || ch.NewMode == ModeExec {
		c.content(ch, k, as, add)
	}
	return out
}

// unchangedLinks flags each link of the tree that isn't one of the
// changes and whose target the flagger can't place inside the tree: a
// change below its target would be visible at its path unseen
// (S08-09-risky-changes, "Symbolic links").
func (c *checker) unchangedLinks() []Flag {
	var out []Flag
	for _, l := range c.links.all {
		if !l.changed && l.problem != "" {
			out = append(out, Flag{Path: l.path, Rule: RuleLinkTarget, Detail: "unchanged link: " + l.problem})
		}
	}
	return out
}

// nameFlags flags the name rules a change's path matches, directly or at
// a path a link makes it visible at (S08-09-risky-changes, "Symbolic
// links").
func nameFlags(ch Change, k string, as []alias, add func(Rule, string)) {
	done := map[Rule]bool{}
	for _, r := range matchKey(k) {
		done[r] = true
		add(r, status(ch))
	}
	for _, a := range as {
		for _, r := range matchKey(a.key) {
			if !done[r] {
				done[r] = true
				add(r, status(ch)+throughLink(a.via))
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

// linkChange flags what a changed link exposes at its own name and
// what its target is (S08-09-risky-changes, "Symbolic links").
func (c *checker) linkChange(ch Change, k string, as []alias, add func(Rule, string)) {
	for _, a := range append([]alias{{key: k}}, as...) {
		linkName(a, add)
	}
	c.linkTarget(ch, add)
}

// linkName flags a link at a manifest's name, and a link at the leading
// part of a name of more than one component, such as .github, whose
// target then supplies the rest of the name.
func linkName(a alias, add func(Rule, string)) {
	via := throughLink(a.via)
	for _, l := range leadingRules(a.key) {
		add(l.rule, "link at the directory of "+strings.Join(l.names, ", ")+via)
	}
	if r, _, ok := contentRule(a.key); ok {
		add(r, "link at a manifest's name"+via)
	}
}

// linkTarget flags a changed link whose target leaves the tree or
// can't be resolved, and the rules and manifest names its target and
// the links on the way match.
func (c *checker) linkTarget(ch Change, add func(Rule, string)) {
	t := c.targets[ch.Path+"\x00"+ch.NewID]
	if t.problem != "" {
		add(RuleLinkTarget, t.problem)
		return
	}
	keys, problems := c.links.follow(t.key)
	for _, p := range problems {
		add(RuleLinkTarget, p)
	}
	done := map[Rule]bool{}
	for _, tk := range keys {
		rs := matchKey(tk)
		if r, _, ok := contentRule(tk); ok {
			rs = append(rs, r)
		}
		for _, r := range rs {
			if !done[r] {
				done[r] = true
				add(r, "link to "+t.raw)
			}
		}
	}
}

// throughLink is the end of a detail for a path seen through link via,
// or "" for the path itself.
func throughLink(via string) string {
	if via == "" {
		return ""
	}
	return " through link " + via
}
