package riskpath

import (
	"fmt"
	"math/bits"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// linkPart is the part of a check that follows the links of the tip's
// tree. It indexes the links by the components of their keys and of
// their targets' keys, and walks each changed path down that index. Its
// budget is spent by the links, and by a changed path only where the
// index has the path's components, so the other entries of the tree
// and the changes that no link leads to cost it nothing
// (S08-09-risky-changes, "Limits").
type linkPart struct {
	c    *checker
	b    *budget
	f    *folder
	root *linkNode
	// links are the links of the changes and the tree, by path and ID.
	links map[linkID]*link
	// blobs caches each link target read, by blob ID, so many links to
	// one blob cost one read.
	blobs map[string]blobRead
	edges []*edge
	// named are the rules that a link of the tree is at a name of. It
	// is filled on first use.
	named     []Rule
	namedDone bool
	found     found
}

// found is what the links add to a check.
type found struct {
	flags []Flag
	// manifests are the changed files that a link makes visible at a
	// manifest's name.
	manifests []manifest
}

// linkNode is one directory or file of the index of the links, by the
// keys of its components.
type linkNode struct {
	kids map[string]*linkNode
	// order is the keys of kids, sorted. It is filled on first use.
	order []string
	// wide is whether the key of a kid isn't ASCII, and longest the
	// bytes of the longest key of a kid. A component that neither
	// allows isn't one of the kids, which is known without folding it.
	wide    bool
	longest int
	// links are the links at this node, and into the links that point
	// to it. Both are in the order of connect.
	links []*edge
	into  []*edge
	// deep is whether a link points to this node or below it.
	deep bool
}

type linkID struct{ path, id string }

// link is a symbolic link of the changes or the tree.
type link struct {
	path string // as the guest wrote it
	id   string
	// changed is whether the link is the new side of a change.
	changed bool
	// skip is whether the link's path is over a limit, so it isn't
	// followed.
	skip bool
	key  string
	raw  string // the target as the guest wrote it
	// target is the target's key. "" is the top of the tree.
	target string
	// problem is why the target isn't inside the tree, or "".
	problem string
}

type blobRead struct {
	content string
	problem string
}

// edge is the links that have one key, one target and one problem.
// Following them costs the same as following one, however many the
// guest wrote (S08-09-risky-changes, "Limits").
type edge struct {
	path    string // the first of the links' paths in sorted order
	key     string
	target  string
	problem string
	// keyParts and targetParts are the components of key and target.
	keyParts, targetParts int
}

// The details of a check whose links weren't followed.
const (
	uncheckedLinks  = ": links not followed"
	uncheckedLink   = "link target not checked"
	linkNotFollowed = "link not followed: a change below its target is not matched at this name"
)

// links returns what the links add to the flags of the changes. Over
// MaxLinks or the budget it follows none: notFollowed says what it
// returns then. The steps spent don't depend on the order of the input,
// so neither does running out of them.
func (c *checker) links(in Input, own []owned) found {
	b := &budget{limit: c.lim.linkSteps, spent: &c.steps.link}
	t := &linkPart{
		c: c, b: b, f: newFolder(b, &c.steps.folded),
		root: &linkNode{}, links: map[linkID]*link{}, blobs: map[string]blobRead{},
	}
	why := ""
	if done := b.run(func() { why = t.check(in, own) }); !done {
		why = fmt.Sprintf("the links cost more than %d steps", c.lim.linkSteps)
	}
	if why == "" {
		return t.found
	}
	return notFollowed(in, own, why)
}

// notFollowed returns the flags of a check that didn't follow the
// links, because of why. One RuleUnchecked flag says so. Each changed
// link is flagged with RuleLinkTarget, since nothing looked at its
// target. Each link of the tree at a name of a rule is flagged by that
// rule: a change below its target is visible at that name, and nothing
// matched it there. This reads each link's path once and has no
// budget.
func notFollowed(in Input, own []owned, why string) found {
	flags := []Flag{{Rule: RuleUnchecked, Detail: why + uncheckedLinks}}
	for _, o := range own {
		if o.ch.NewMode == ModeLink {
			flags = append(flags, newFlag(o.ch.Path, RuleLinkTarget, uncheckedLink))
		}
	}
	for _, e := range in.Tree {
		if e.Mode != ModeLink {
			continue
		}
		for _, r := range linkRules(nameKey(e.Path)) {
			flags = append(flags, newFlag(e.Path, r, linkNotFollowed))
		}
	}
	return found{flags: flags}
}

// check follows the links. It returns why it didn't, or "".
func (t *linkPart) check(in Input, own []owned) string {
	links, ok := t.collect(in, own)
	if !ok {
		return fmt.Sprintf("more than %d links", t.c.lim.links)
	}
	for _, l := range links {
		t.resolve(l)
	}
	t.connect(links)
	for _, o := range own {
		if !o.over {
			t.change(o)
		}
	}
	return ""
}

// collect returns the links of the changes and the tree, each path and
// ID once. It stops, and ok is false, at one more than MaxLinks, so it
// keeps no more than that of any input. Looking at an entry that isn't
// a link costs no steps.
func (t *linkPart) collect(in Input, own []owned) (links []*link, ok bool) {
	add := func(p, id string, changed bool) bool {
		l := t.links[linkID{p, id}]
		if l == nil {
			if len(links) == t.c.lim.links {
				return false
			}
			t.b.spend(stepsPerItem)
			l = &link{path: p, id: id}
			t.links[linkID{p, id}] = l
			links = append(links, l)
		}
		l.changed = l.changed || changed
		return true
	}
	for _, o := range own {
		if o.ch.NewMode == ModeLink && !add(o.ch.Path, o.ch.NewID, true) {
			return nil, false
		}
	}
	for _, e := range in.Tree {
		if e.Mode == ModeLink && !add(e.Path, e.ID, false) {
			return nil, false
		}
	}
	return links, true
}

// linkLimit returns why a link at path p isn't followed, or "".
func linkLimit(p string) string {
	if limit := pathLimit(p); limit != "" {
		return limit
	}
	if hasLongName(p) {
		return "path has " + longNameProblem
	}
	return ""
}

// resolve reads a link's target and flags a link of the tree that isn't
// one of the changes and that the flagger can't follow: a change below
// its target would be visible at its path unseen (S08-09-risky-changes,
// "Symbolic links"). A changed link is flagged by change.
func (t *linkPart) resolve(l *link) {
	if limit := linkLimit(l.path); limit != "" {
		l.skip = true
		if !l.changed {
			t.flag(l.path, RuleUnchecked, limit+": link not followed")
			for _, r := range linkRules(nameKey(l.path)) {
				t.flag(l.path, r, linkNotFollowed)
			}
		}
		return
	}
	l.key = t.f.path(l.path)
	b := t.target(l.id)
	switch {
	case b.problem != "":
		l.problem = "link target " + b.problem
	case hasEmptyComponent(l.key):
		l.problem = "link is at a path with an empty component"
	default:
		l.raw = b.content
		l.target, l.problem = t.resolveTarget(l.path, b.content)
	}
	if !l.changed && l.problem != "" {
		t.flag(l.path, RuleLinkTarget, "unchanged link: "+l.problem)
	}
}

// target reads the blob of a link target, once for each ID.
func (t *linkPart) target(id string) blobRead {
	b, ok := t.blobs[id]
	if !ok {
		t.b.spend(stepsPerRead)
		content, problem := t.c.blob(id, MaxLinkTarget)
		b = blobRead{content: string(content), problem: problem}
		t.blobs[id] = b
	}
	return b
}

// flag adds a flag of the links.
func (t *linkPart) flag(path string, r Rule, detail string) {
	t.b.spend(stepsPerItem)
	t.found.flags = append(t.found.flags, newFlag(path, r, detail))
}

// resolveTarget returns the key of the path a link at linkPath points
// to, or why it doesn't point inside the tree: targetPath refuses the
// target, or it is over MaxPath or MaxDepth.
func (t *linkPart) resolveTarget(linkPath, target string) (string, string) {
	if p := targetFormProblem(target); p != "" {
		return "", p
	}
	t.b.spend(len(linkPath) + len(target))
	dir, problem := targetPath(linkPath, target)
	if problem != "" || len(dir) == 0 {
		return "", problem
	}
	joined := strings.Join(dir, "/")
	if len(joined) > MaxPath || len(dir) > MaxDepth {
		return "", "link target is over the path limits"
	}
	k := t.f.path(joined)
	switch {
	case hasEmptyComponent(k):
		return "", "link target has a component of only dots and spaces"
	case len(k) > MaxPath:
		return "", "link target is over the path limits"
	}
	return k, ""
}

// targetPath returns the components of the path that a link at
// linkPath points to with target, read lexically. It is empty for the
// top of the tree. A ".." after a named component is refused, because
// the named component may itself be a link that leads elsewhere, and so
// are a target that leaves the tree, the forms a Windows host reads as
// another name (windowsForm), and a component over MaxName.
func targetPath(linkPath, target string) (dir []string, problem string) {
	dir = strings.Split(linkPath, "/")
	dir = dir[:len(dir)-1]
	descended := false
	for c := range strings.SplitSeq(target, "/") {
		switch c {
		case "", ".":
		case "..":
			if descended {
				return nil, "link target climbs after it descends"
			}
			if len(dir) == 0 {
				return nil, "link target leaves the repository"
			}
			dir = dir[:len(dir)-1]
		default:
			if p := targetNameProblem(c); p != "" {
				return nil, p
			}
			descended = true
			dir = append(dir, c)
		}
	}
	return dir, ""
}

// targetFormProblem returns why a link target can't point inside the
// tree whatever it names: it is empty, not a UTF-8 path, absolute, or
// in a Windows drive or separator form.
func targetFormProblem(target string) string {
	switch {
	case target == "":
		return "empty link target"
	case !utf8.ValidString(target) || strings.IndexByte(target, 0) >= 0:
		return "link target is not a UTF-8 path"
	case strings.HasPrefix(target, "/"):
		return "link target is absolute"
	case strings.ContainsRune(target, '\\') || (len(target) >= 2 && target[1] == ':'):
		return "link target has a Windows drive or separator"
	}
	return ""
}

// targetNameProblem returns why the flagger doesn't follow a link
// target through its component c: a Windows host may read c as another
// name, or no host opens it.
func targetNameProblem(c string) string {
	if form := windowsForm(c); form != "" {
		return "link target has " + form
	}
	if longName(c) {
		return "link target has " + longNameProblem
	}
	return ""
}

// connect puts the links in the index as edges, one for each key,
// target and problem. The order of the edges is fixed by the links, not
// by the order of the input.
func (t *linkPart) connect(links []*link) {
	var kept []*link
	size := 0
	for _, l := range links {
		if !l.skip {
			kept = append(kept, l)
			size += len(l.key) + len(l.target) + len(l.problem) + len(l.path) + stepsPerName
		}
	}
	// A sort compares each link about log2(n) times.
	t.b.spend(size * bits.Len(uint(len(kept))))
	sort.Slice(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c < 0
		}
		if c := strings.Compare(a.target, b.target); c != 0 {
			return c < 0
		}
		if a.problem != b.problem {
			return a.problem < b.problem
		}
		return a.path < b.path
	})
	var last *link
	for _, l := range kept {
		if last != nil && last.key == l.key && last.target == l.target && last.problem == l.problem {
			continue
		}
		last = l
		e := &edge{path: l.path, key: l.key, target: l.target, problem: l.problem, keyParts: parts(l.key), targetParts: parts(l.target)}
		t.edges = append(t.edges, e)
		from := t.insert(l.key, false)
		from.links = append(from.links, e)
		if l.problem == "" {
			to := t.insert(l.target, true)
			to.into = append(to.into, e)
		}
	}
}

// parts returns the number of components of a path in key form. The top
// of the tree, "", has none.
func parts(k string) int {
	if k == "" {
		return 0
	}
	return strings.Count(k, "/") + 1
}

// insert returns the node of a path in key form, and makes the nodes
// that are missing. target is whether a link points to the path.
func (t *linkPart) insert(k string, target bool) *linkNode {
	n := t.root
	n.deep = n.deep || target
	if k == "" {
		return n
	}
	for c := range strings.SplitSeq(k, "/") {
		n = t.child(n, c)
		n.deep = n.deep || target
	}
	return n
}

// child returns the node of key component c below n, and makes it when
// it is missing.
func (t *linkPart) child(n *linkNode, c string) *linkNode {
	t.b.spend(len(c) + stepsPerName)
	kid := n.kids[c]
	if kid == nil {
		t.b.spend(stepsPerNode)
		kid = &linkNode{}
		if n.kids == nil {
			n.kids = map[string]*linkNode{}
		}
		n.kids[c] = kid
		n.order = nil
		n.wide = n.wide || !isASCII(c)
		n.longest = max(n.longest, len(c))
	}
	return kid
}

// sorted returns the keys of the kids of n in sorted order.
func (t *linkPart) sorted(n *linkNode) []string {
	if n.order == nil && len(n.kids) > 0 {
		for c := range n.kids {
			t.b.spend(len(c) + stepsPerName)
			n.order = append(n.order, c)
		}
		slices.Sort(n.order)
	}
	return n.order
}

// linkNamed returns the rules that a link of the tree is at a name of,
// in the order of Rules.
func (t *linkPart) linkNamed() []Rule {
	if t.namedDone {
		return t.named
	}
	t.namedDone = true
	hit := map[Rule]bool{}
	for _, e := range t.edges {
		t.b.spend(2*len(e.key) + stepsPerItem)
		for _, r := range linkRules(e.key) {
			hit[r] = true
		}
	}
	for _, r := range Rules {
		if hit[r] {
			t.named = append(t.named, r)
		}
	}
	return t.named
}
