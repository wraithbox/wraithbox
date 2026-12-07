package riskpath

import (
	"fmt"
	"slices"
	"strings"
)

// collidePart is the part of a check that finds collisions: two paths
// that a case-insensitive host sees as one (S08-09-risky-changes,
// "Collisions"). It indexes the new side of each change by the keys of
// its components, with how the guest spelled each one, and then adds
// the spellings of the tree's paths for the components they share with
// a change. It runs last of the parts that look at the tree, and what a
// limit takes from it is the collision flags and nothing else.
type collidePart struct {
	b    *budget
	f    *folder
	root *spellNode
	// long is the number of paths of the tree that the walk left at a
	// component that is a longName.
	long int
}

// spellNode is one directory or file of the changes, by the keys of its
// components.
type spellNode struct {
	kids map[string]*spellNode
	// wide is whether the key of a kid isn't ASCII. A component whose
	// key is, by nameComp, isn't one of the others, and one whose key
	// isn't is none of the kids when wide is false. Neither needs a fold.
	wide bool
	// first is one spelling of the component, and more the others. Most
	// nodes have one spelling, and then more is nil.
	first string
	more  map[string]struct{}
	// least is the first spellings in sorted order. It is filled on
	// first use.
	least []string
}

// spellings returns the number of spellings of n.
func (n *spellNode) spellings() int { return 1 + len(n.more) }

// collisions returns the collision flags of the changes. Over
// MaxChanges, MaxTree or MaxCollisionSteps it returns one RuleUnchecked
// flag in their place.
func (c *checker) collisions(in Input, own []owned) []Flag {
	const unchecked = ": collisions not checked"
	switch {
	case len(in.Changes) > c.lim.changes:
		return []Flag{{Rule: RuleUnchecked, Detail: fmt.Sprintf("more than %d changes", c.lim.changes) + unchecked}}
	case len(in.Tree) > c.lim.tree:
		return []Flag{{Rule: RuleUnchecked, Detail: fmt.Sprintf("more than %d tree entries", c.lim.tree) + unchecked}}
	}
	b := &budget{limit: c.lim.collisionSteps, spent: &c.steps.collision}
	t := &collidePart{b: b, f: newFolder(b, &c.steps.folded), root: &spellNode{}}
	var flags []Flag
	if done := b.run(func() { flags = t.check(in, own) }); !done {
		return []Flag{{Rule: RuleUnchecked, Detail: fmt.Sprintf("the collisions cost more than %d steps", c.lim.collisionSteps) + unchecked}}
	}
	return flags
}

// check returns the collision flags. The steps it spends don't depend
// on the order of the input.
func (t *collidePart) check(in Input, own []owned) []Flag {
	var with []owned
	for _, o := range own {
		if !o.over && o.ch.NewMode != ModeNone {
			with = append(with, o)
			t.spell(o.ch.Path)
		}
	}
	for _, e := range in.Tree {
		t.respell(e.Path)
	}
	var flags []Flag
	for _, o := range with {
		if d := t.collision(o.ch.Path); d != "" {
			t.b.spend(stepsPerItem)
			flags = append(flags, newFlag(o.ch.Path, RuleCollision, d))
		}
	}
	if t.long > 0 {
		flags = append(flags, Flag{Rule: RuleUnchecked, Detail: fmt.Sprintf(
			"%d paths of the tree beside a changed path have %s: their collisions not checked", t.long, longNameProblem)})
	}
	return flags
}

// spell records the new side of a change at p, which has no longName:
// its nodes, and how the guest spelled each component.
func (t *collidePart) spell(p string) {
	n := t.root
	for c := range strings.SplitSeq(p, "/") {
		k := t.f.comp(c)
		kid := n.kids[k]
		if kid == nil {
			// The first spelling costs what addSpelling charges for each
			// other one, so the steps are the same whichever spelling
			// comes first (S08-09-risky-changes, "Limits").
			t.b.spend(len(k) + stepsPerNode + len(c) + stepsPerItem)
			kid = &spellNode{first: c}
			if n.kids == nil {
				n.kids = map[string]*spellNode{}
			}
			n.kids[k] = kid
			n.wide = n.wide || !isASCII(k)
		}
		t.addSpelling(kid, c)
		n = kid
	}
}

// respell records how a path of the tree spells the components it
// shares with a changed path. It stops at the first component that no
// changed path has, so the rest of the path is not read, and a path of
// the tree needs no limit on its length. A component is folded only
// where a changed path has a component whose key isn't ASCII beside it,
// and each distinct one once.
func (t *collidePart) respell(p string) {
	n := t.root
	for len(n.kids) > 0 {
		c, rest, more := strings.Cut(p, "/")
		if longName(c) {
			t.long++
			return
		}
		k, exact := nameComp(c)
		if !exact {
			if !n.wide {
				return
			}
			k = t.f.comp(c)
		}
		if n = n.kids[k]; n == nil {
			return
		}
		t.addSpelling(n, c)
		if !more {
			return
		}
		p = rest
	}
}

func (t *collidePart) addSpelling(n *spellNode, c string) {
	if c == n.first {
		return
	}
	if _, ok := n.more[c]; ok {
		return
	}
	t.b.spend(len(c) + stepsPerItem)
	if n.more == nil {
		n.more = map[string]struct{}{}
	}
	n.more[c] = struct{}{}
}

// maxCollisionNames is the most other spellings a collision's detail
// names before it counts the rest.
const maxCollisionNames = 8

// collision returns the detail of a collision of the changed path p
// with another path, or "". It looks at the first directory or file of
// p that has another spelling. Every directory above it has one
// spelling only, so the detail names the other spellings of that one
// component, and not their directory again. A path with one of them is
// the same file or directory as p on a case-insensitive host
// (S08-09-risky-changes, "Collisions").
func (t *collidePart) collision(p string) string {
	n := t.root
	comps := strings.Split(p, "/")
	for i, c := range comps {
		// spell folded c, so this comes from the folder's memo.
		n = n.kids[t.f.comp(c)]
		if n == nil {
			return ""
		}
		if n.spellings() < 2 {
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
		return list(head, others, n.spellings()-1, MaxDetail)
	}
	return ""
}

// least returns the first maxCollisionNames+1 spellings of n in sorted
// order, which has that many others for any one of them.
func (t *collidePart) least(n *spellNode) []string {
	if n.least != nil {
		return n.least
	}
	// The first spelling costs the same as the others, so the steps
	// don't depend on which one spell met first.
	t.b.spend(len(n.first) + stepsPerName)
	n.least = []string{n.first}
	for s := range n.more {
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
