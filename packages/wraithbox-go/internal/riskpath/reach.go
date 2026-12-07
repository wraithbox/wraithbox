package riskpath

import "strings"

// maxAliases is how many other paths a change may be visible at
// through the tree's links, and how many paths a link target may lead
// to, before the flagger stops following them and flags the change
// with RuleLinkTarget. A link to one of its own ancestors reaches it.
const maxAliases = 64

// maxProblems is how many links with a problem on the way to a changed
// link's target get a flag of their own. The rest are counted in one
// more flag.
const maxProblems = 3

// spot is a path that the flagger follows through the links. head is
// its first components in key form, which a link gave. rest is the
// other components as the guest wrote them in a changed path, each
// with a "/" in front. The flagger folds a component of rest only at a
// node of the index that may have it.
type spot struct{ head, rest string }

// parts returns the number of components of s.
func (s spot) parts() int {
	return parts(s.head) + strings.Count(s.rest, "/")
}

// name returns s in the form the rules match (nameKey).
func (s spot) name() string {
	if s.rest == "" {
		return s.head
	}
	return join(s.head, nameKey(s.rest[1:]))
}

// join returns the path of b below a. Either may be "".
func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "/" + b
}

// stop is one node on the way down a path of the index.
type stop struct {
	n *linkNode
	// below is the rest of the path below the node.
	below spot
	// parts is the number of components of below.
	parts int
}

// stops returns the top of the tree and then each directory of the path
// at, and the path itself, for as far as the index has nodes. A link
// can only be at, or point to, one of these. own is whether at is a
// changed path as the input has it. That walk reads the path once, so
// only its folds cost steps. Any other walk is of a path that a link
// gave, and costs steps for each component it looks up.
func (t *linkPart) stops(at spot, own bool) []stop {
	left := at.parts()
	out := []stop{{n: t.root, below: at, parts: left}}
	n := t.root
	head, rest := at.head, at.rest
	for head != "" {
		c, after, _ := strings.Cut(head, "/")
		if n = t.kid(n, c, own); n == nil {
			return out
		}
		head = after
		left--
		out = append(out, stop{n: n, below: spot{head, rest}, parts: left})
	}
	for rest != "" {
		c, _, _ := strings.Cut(rest[1:], "/")
		if n = t.rawKid(n, c, own); n == nil {
			return out
		}
		rest = rest[1+len(c):]
		left--
		out = append(out, stop{n: n, below: spot{rest: rest}, parts: left})
	}
	return out
}

// kid returns the node of key component c below n, or nil.
func (t *linkPart) kid(n *linkNode, c string, free bool) *linkNode {
	if len(c) > n.longest {
		return nil
	}
	if !free {
		t.b.spend(len(c) + stepsPerName)
	}
	return n.kids[c]
}

// rawKid returns the node below n of component c, which is as the
// guest wrote it, or nil. It folds c only when n has a kid whose key
// isn't ASCII: the key of c is ASCII when nameComp says so, and then
// nameComp has it.
func (t *linkPart) rawKid(n *linkNode, c string, free bool) *linkNode {
	if len(n.kids) == 0 || longName(c) {
		return nil
	}
	if !free {
		t.b.spend(len(c) + stepsPerName)
	}
	k, exact := nameComp(c)
	if !exact {
		if !n.wide {
			return nil
		}
		k = t.f.comp(c)
	}
	return t.kid(n, k, true)
}

// through returns the path that a link from or to head gives for the
// rest of a path below stop s. ok is false when that path is over
// MaxPath or MaxDepth, and then it isn't built. The rest of a changed
// path is shared and not copied, so it costs nothing here.
func (t *linkPart) through(head string, headParts int, s stop) (at spot, ok bool) {
	t.b.spend(stepsPerName)
	size := len(head) + len(s.below.head) + len(s.below.rest) + 1
	if size > MaxPath || headParts+s.parts > MaxDepth {
		return spot{}, false
	}
	t.b.spend(len(head) + len(s.below.head))
	return spot{head: join(head, s.below.head), rest: s.below.rest}, true
}

// alias is another path at which a change is visible, and how: through
// a link, or on the way to a link's target.
type alias struct {
	at  spot
	how string
	// onWay is whether a link's target passes through the change, so
	// the alias is that link and not the change's content.
	onWay bool
}

// reached are the other paths a change is visible at through links.
type reached struct {
	list []alias
	// tooMany is whether there are more than maxAliases of them.
	tooMany bool
	// tooLong is a link that makes the change visible at a path over
	// MaxPath or MaxDepth, which the flagger didn't follow, or "".
	tooLong string
	seen    map[spot]bool
}

// add records the path at, which link e gave. ok is whether the path is
// within the path limits. how gives the end of the detail from the
// link's path. It is called only for an alias that add keeps, so a
// dropped alias builds no string.
func (r *reached) add(t *linkPart, a alias, how func(via string) string, ok bool, e *edge) {
	switch {
	case !ok && r.tooLong == "":
		r.tooLong = e.path
	case !ok, r.seen[a.at]:
	case len(r.list) == maxAliases:
		r.tooMany = true
	default:
		t.b.spend(stepsPerItem)
		a.how = how(e.path)
		r.seen[a.at] = true
		r.list = append(r.list, a)
	}
}

// reach returns the other paths at which the change at start is
// visible, in a fixed order for a fixed set of links. A link whose
// target isn't known gives none: resolve flags it on its own.
//
// A link that points to the path, or to a directory above it, makes it
// visible below the link. When the change is itself a link, on one side
// or both, a link whose target passes through it shows something else
// than before as well: with .claude a link to x/cfg, a new target for
// the link x changes what .claude holds. below finds those links, and
// reach follows on from each path it found, since links chain
// (S08-09-risky-changes, "Symbolic links").
func (t *linkPart) reach(start spot, link bool) reached {
	r := reached{seen: map[spot]bool{start: true}}
	for i := -1; i < len(r.list) && !r.tooMany; i++ {
		at := start
		if i >= 0 {
			at = r.list[i].at
		}
		// A path that a link on the way gave is that link, and so is
		// each path it is visible at.
		onWay := i >= 0 && r.list[i].onWay
		stops := t.stops(at, i < 0)
		for _, s := range stops {
			for _, e := range s.n.into {
				to, ok := t.through(e.key, e.keyParts, s)
				r.add(t, alias{at: to, onWay: onWay}, throughLink, ok, e)
			}
		}
		if last := stops[len(stops)-1]; link && last.parts == 0 {
			t.below(last.n, &r)
		}
	}
	return r
}

// below adds the links whose target is below node n to r. It pays for
// each kid it looks at, and for each link into a kid, before the loop
// that looks at them, the kids that no link points below too, since
// each changed link at n walks them again (SEC13-bounded-resources;
// S08-09-risky-changes, "Limits").
func (t *linkPart) below(n *linkNode, r *reached) {
	if r.tooMany {
		return
	}
	kids := t.sorted(n)
	t.pay(stepsPerName * len(kids))
	for _, c := range kids {
		if r.tooMany {
			return
		}
		t.c.steps.walked++
		kid := n.kids[c]
		if !kid.deep {
			continue
		}
		cost := 0
		for _, e := range kid.into {
			cost += len(e.key) + stepsPerName
		}
		t.pay(cost)
		for _, e := range kid.into {
			t.c.steps.walked++
			r.add(t, alias{at: spot{head: e.key}, onWay: true}, onTheWay, true, e)
		}
		t.below(kid, r)
	}
}

// pay spends n steps for the walk below a changed link, and counts them
// in steps.belowPaid once they are spent.
func (t *linkPart) pay(n int) {
	t.b.spend(n)
	t.c.steps.belowPaid += int64(n)
}

// followed is where a path leads through the tree's links.
type followed struct {
	// at are the path itself, and then each path a link on the way
	// resolves it to, along every link should two have one key.
	at []spot
	// problems are why it doesn't end inside the tree, for the first
	// maxProblems links with a problem in the order they were met. more
	// is the number of the other links with one.
	problems []string
	more     int
	blamed   map[*edge]bool
	// tooMany is whether it leads to more than maxAliases paths.
	tooMany bool
}

// blame records that link e keeps the path from ending inside the tree,
// once for each link.
func (f *followed) blame(e *edge, before, after string) {
	switch {
	case f.blamed[e]:
	case len(f.problems) == maxProblems:
		f.blamed[e] = true
		f.more++
	default:
		f.blamed[e] = true
		f.problems = append(f.problems, before+clip(e.path, maxVia)+after)
	}
}

// follow returns the paths a path in key form leads to through the
// tree's links, and why it doesn't end inside the tree: a link on the
// way points out of it or can't be read, the links loop, or they lead
// to a path over the limits or to more than maxAliases paths.
func (t *linkPart) follow(k string) followed {
	start := spot{head: k}
	f := followed{at: []spot{start}, blamed: map[*edge]bool{}}
	seen := map[spot]bool{start: true}
	for i := 0; i < len(f.at); i++ {
		// The first stop is the top of the tree, which is no link.
		for _, s := range t.stops(f.at[i], false)[1:] {
			for _, e := range s.n.links {
				if t.step(&f, seen, s, e); f.tooMany {
					return f
				}
			}
		}
	}
	return f
}

// step follows link e, which is at stop s of a path that follow is on.
func (t *linkPart) step(f *followed, seen map[spot]bool, s stop, e *edge) {
	if e.problem != "" {
		t.b.spend(stepsPerName)
		f.blame(e, "target is reached through link ", ": "+e.problem)
		return
	}
	next, ok := t.through(e.target, e.targetParts, s)
	switch {
	case !ok:
		f.blame(e, "target leads to a path over the path limits through link ", "")
	case seen[next]:
		f.blame(e, "target loops through link ", "")
	case len(f.at) > maxAliases:
		f.tooMany = true
	default:
		seen[next] = true
		f.at = append(f.at, next)
	}
}
