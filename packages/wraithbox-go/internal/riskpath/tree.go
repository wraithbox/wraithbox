package riskpath

import (
	"fmt"
	"math/bits"
	"slices"
	"sort"
	"strings"
)

// tree is the part of a check that looks at the tip's tree and its
// links. It indexes the changed paths and the links by the components
// of their keys, and walks every other path of the tree along that
// index, so a path costs its own bytes however many links there are.
// Every loop spends from the budget b before it works.
type tree struct {
	c    *checker
	b    *budget
	root *node
	// links are the links of the changes and the tree, by path and ID.
	links map[linkID]*link
	// blobs caches each link target read, by blob ID, so many links to
	// one blob cost one read.
	blobs map[string]blobRead
	found found
}

// found is what the tree part adds to a check.
type found struct {
	flags []Flag
	// manifests are the changed files that a link makes visible at a
	// manifest's name.
	manifests []manifest
}

// node is one directory or file of the index, by the keys of its
// components.
type node struct {
	kids map[string]*node
	// spelt is whether the new side of a change is at or below this
	// node. Only such a node keeps spellings.
	spelt bool
	// spellings are the components, as the guest wrote them, that have
	// this node's key in its parent.
	spellings map[string]struct{}
	// least are the first of the spellings in sorted order, one more
	// than a detail names. It is filled on first use.
	least []string
	// links are the links at this node, and into the links that point
	// to it. Both are in the order of connect.
	links []*edge
	into  []*edge
}

type linkID struct{ path, id string }

// link is a symbolic link of the changes or the tree.
type link struct {
	path string // as the guest wrote it
	id   string
	// changed is whether the link is one of the changes.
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

// The details of a check whose tree part was dropped.
const (
	uncheckedTree = ": links and collisions not checked"
	uncheckedLink = "link target not checked"
)

// inTree returns what the tree and the links add to the flags of the
// changes. Over a count limit or the budget it returns no part of that:
// one RuleUnchecked flag says why, and each changed link is flagged
// with RuleLinkTarget, since nothing looked at its target. The steps
// spent don't depend on the order of the input, so neither does running
// out of them.
func (c *checker) inTree(in Input, own []owned) found {
	t := &tree{
		c: c, b: &budget{limit: c.lim.treeSteps, spent: &c.steps.tree},
		root: &node{}, links: map[linkID]*link{}, blobs: map[string]blobRead{},
	}
	why := c.overCount(in)
	if why == "" {
		if done := t.b.run(func() { why = t.check(in, own) }); !done {
			why = fmt.Sprintf("the tree and its links cost more than %d steps", c.lim.treeSteps)
		}
	}
	if why == "" {
		return t.found
	}
	flags := []Flag{{Rule: RuleUnchecked, Detail: why + uncheckedTree}}
	for _, o := range own {
		if o.ch.NewMode == ModeLink {
			flags = append(flags, newFlag(o.ch.Path, RuleLinkTarget, uncheckedLink))
		}
	}
	return found{flags: flags}
}

// overCount returns which count limit the input is over, or "".
func (c *checker) overCount(in Input) string {
	switch {
	case c.unfolded:
		return fmt.Sprintf("the changed paths outside ASCII cost more than %d steps", c.lim.foldSteps)
	case len(in.Changes) > c.lim.changes:
		return fmt.Sprintf("%d changes, over the limit of %d", len(in.Changes), c.lim.changes)
	case len(in.Tree) > c.lim.tree:
		return fmt.Sprintf("%d tree entries, over the limit of %d", len(in.Tree), c.lim.tree)
	}
	return ""
}

// check runs the tree part. It returns why it stopped early, or "".
func (t *tree) check(in Input, own []owned) string {
	links := t.collect(in, own)
	if len(links) > t.c.lim.links {
		return fmt.Sprintf("%d links, over the limit of %d", len(links), t.c.lim.links)
	}
	for _, l := range links {
		t.resolve(l)
	}
	t.connect(links)
	for _, o := range own {
		if !o.over && o.ch.NewMode != ModeNone {
			t.spell(o.ch.Path, o.key)
		}
	}
	for _, e := range in.Tree {
		t.respell(e.Path)
	}
	for _, o := range own {
		if !o.over {
			t.change(o)
		}
	}
	return ""
}

// collect returns the links of the changes and the tree, each path and
// ID once.
func (t *tree) collect(in Input, own []owned) []*link {
	var links []*link
	add := func(p, id string, changed bool) {
		t.b.spend(len(p) + len(id) + stepsPerName)
		l := t.links[linkID{p, id}]
		if l == nil {
			l = &link{path: p, id: id}
			t.links[linkID{p, id}] = l
			links = append(links, l)
		}
		l.changed = l.changed || changed
	}
	for _, o := range own {
		if o.ch.NewMode == ModeLink {
			add(o.ch.Path, o.ch.NewID, true)
		}
	}
	for _, e := range in.Tree {
		t.b.spend(1)
		if e.Mode == ModeLink {
			add(e.Path, e.ID, false)
		}
	}
	return links
}

// resolve reads a link's target and flags a link of the tree that isn't
// one of the changes and that the flagger can't follow: a change below
// its target would be visible at its path unseen (S08-09-risky-changes,
// "Symbolic links"). A changed link is flagged by change.
func (t *tree) resolve(l *link) {
	if limit := pathLimit(l.path); limit != "" {
		l.skip = true
		if !l.changed {
			t.flag(l.path, RuleUnchecked, limit+": link not followed")
		}
		return
	}
	k, cost := key(l.path)
	t.b.spend(int(cost))
	l.key = k
	b := t.target(l.id)
	switch {
	case b.problem != "":
		l.problem = "link target " + b.problem
	case hasEmptyComponent(k):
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
func (t *tree) target(id string) blobRead {
	b, ok := t.blobs[id]
	if !ok {
		content, problem := t.c.blob(id, MaxLinkTarget)
		t.b.spend(len(content) + stepsPerName)
		b = blobRead{content: string(content), problem: problem}
		t.blobs[id] = b
	}
	return b
}

// flag adds a flag of the tree part.
func (t *tree) flag(path string, r Rule, detail string) {
	t.b.spend(stepsPerItem)
	t.found.flags = append(t.found.flags, newFlag(path, r, detail))
}

// connect puts the links in the index as edges, one for each key,
// target and problem. The order of the edges is fixed by the links, not
// by the order of the input.
func (t *tree) connect(links []*link) {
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
		from := t.insert(l.key)
		from.links = append(from.links, e)
		if l.problem == "" {
			to := t.insert(l.target)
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
// that are missing.
func (t *tree) insert(k string) *node {
	n := t.root
	if k == "" {
		return n
	}
	for c := range strings.SplitSeq(k, "/") {
		n = t.child(n, c)
	}
	return n
}

// child returns the node of key component c below n, and makes it when
// it is missing.
func (t *tree) child(n *node, c string) *node {
	t.b.spend(len(c) + stepsPerName)
	kid := n.kids[c]
	if kid == nil {
		t.b.spend(stepsPerNode)
		kid = &node{}
		if n.kids == nil {
			n.kids = map[string]*node{}
		}
		n.kids[c] = kid
	}
	return kid
}

// spell records the new side of a change at p, whose key is k: its
// nodes, and how the guest spelled each component.
func (t *tree) spell(p, k string) {
	n := t.root
	keys := strings.Split(k, "/")
	for i, c := range strings.Split(p, "/") {
		n = t.child(n, keys[i])
		n.spelt = true
		t.addSpelling(n, c)
	}
}

// respell records how a path of the tree spells the components it
// shares with a changed path. It stops at the first component that no
// changed path has, so the rest of the path costs nothing, and a path
// of the tree needs no limit on its length.
func (t *tree) respell(p string) {
	n := t.root
	for c := range strings.SplitSeq(p, "/") {
		k, cost := keyComp(c)
		t.b.spend(int(cost) + stepsPerName)
		n = n.kids[k]
		if n == nil || !n.spelt {
			return
		}
		t.addSpelling(n, c)
	}
}

func (t *tree) addSpelling(n *node, c string) {
	if _, ok := n.spellings[c]; ok {
		return
	}
	t.b.spend(len(c) + stepsPerItem)
	if n.spellings == nil {
		n.spellings = map[string]struct{}{}
	}
	n.spellings[c] = struct{}{}
}

// maxCollisionNames is the most other spellings a collision's detail
// names before it counts the rest.
const maxCollisionNames = 8

// collision returns the detail of a collision of p, whose key is k,
// with another path, or "". It looks at the first directory or file of
// p that has another spelling. Every directory above it has one
// spelling only, so the detail names the other spellings of that one
// component, and not their directory again. A path with one of them is
// the same file or directory as p on a case-insensitive host
// (S08-09-risky-changes, "Collisions").
func (t *tree) collision(p, k string) string {
	n := t.root
	keys := strings.Split(k, "/")
	comps := strings.Split(p, "/")
	for i, c := range comps {
		t.b.spend(len(keys[i]) + stepsPerName)
		n = n.kids[keys[i]]
		if n == nil {
			return ""
		}
		if len(n.spellings) < 2 {
			continue
		}
		head := "same file as "
		if i < len(comps)-1 {
			head = "directory " + clip(c, maxName) + " is the same as "
		}
		var others []string
		for _, s := range t.least(n) {
			if s != c && len(others) < maxCollisionNames {
				others = append(others, s)
			}
		}
		return list(head, others, len(n.spellings)-1, MaxDetail)
	}
	return ""
}

// least returns the first maxCollisionNames+1 spellings of n in sorted
// order, which has that many others for any one of them.
func (t *tree) least(n *node) []string {
	if n.least != nil {
		return n.least
	}
	for s := range n.spellings {
		t.b.spend(len(s) + stepsPerName)
		i, _ := slices.BinarySearch(n.least, s)
		if i > maxCollisionNames {
			continue
		}
		n.least = slices.Insert(n.least, i, s)
		n.least = n.least[:min(len(n.least), maxCollisionNames+1)]
	}
	return n.least
}
