package riskpath

import (
	"strings"
	"unicode/utf8"
)

// maxAliases is how many other paths a file may be visible at through
// the tree's links, and how many paths a link target may lead to,
// before the flagger stops following them and flags the change with
// RuleLinkTarget. A link to one of its own ancestors reaches it.
const maxAliases = 64

// maxProblems is how many links with a problem on the way to a changed
// link's target get a flag of their own. The rest are counted in one
// more flag.
const maxProblems = 3

// alias is another path at which a file is visible, through link via.
type alias struct {
	key string
	via string
}

// resolveTarget returns the key of the path a link at linkPath points
// to, or why it doesn't point inside the tree. It reads the target
// lexically. A ".." after a named component is refused, because the
// named component may itself be a link that leads elsewhere, and so
// are absolute targets, Windows drive and separator forms, and a target
// over MaxPath or MaxDepth.
func (t *tree) resolveTarget(linkPath, target string) (string, string) {
	t.b.spend(len(linkPath) + len(target))
	if p := targetFormProblem(target); p != "" {
		return "", p
	}
	dir := strings.Split(linkPath, "/")
	dir = dir[:len(dir)-1]
	descended := false
	for c := range strings.SplitSeq(target, "/") {
		switch c {
		case "", ".":
		case "..":
			if descended {
				return "", "link target climbs after it descends"
			}
			if len(dir) == 0 {
				return "", "link target leaves the repository"
			}
			dir = dir[:len(dir)-1]
		default:
			descended = true
			dir = append(dir, c)
		}
	}
	if len(dir) == 0 {
		return "", ""
	}
	k, cost := key(strings.Join(dir, "/"))
	t.b.spend(int(cost))
	switch {
	case hasEmptyComponent(k):
		return "", "link target has a component of only dots and spaces"
	case len(k) > MaxPath || len(dir) > MaxDepth:
		return "", "link target is over the path limits"
	}
	return k, ""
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

// stop is one node on the way down a path of the index.
type stop struct {
	n *node
	// below is the rest of the path below the node: "" at the path
	// itself, and otherwise the rest with a "/" in front.
	below string
	// parts is the number of components of below.
	parts int
}

// stops returns the top of the tree and then each directory of the path
// in key form k, and k itself, for as far as the index has nodes. A
// link can only be at, or point to, one of these.
func (t *tree) stops(k string) []stop {
	if k == "" {
		return []stop{{n: t.root}}
	}
	full := "/" + k
	left := strings.Count(full, "/")
	t.b.spend(len(full) + stepsPerName)
	out := []stop{{n: t.root, below: full, parts: left}}
	n := t.root
	for off := 0; off < len(full); {
		end := len(full)
		if i := strings.IndexByte(full[off+1:], '/'); i >= 0 {
			end = off + 1 + i
		}
		c := full[off+1 : end]
		t.b.spend(len(c) + stepsPerName)
		n = n.kids[c]
		if n == nil {
			break
		}
		left--
		out = append(out, stop{n: n, below: full[end:], parts: left})
		off = end
	}
	return out
}

// through returns the path that a link from or to head gives for the
// rest of a path below it. ok is false when that path is over MaxPath
// or MaxDepth, and then it isn't built.
func (t *tree) through(head string, headParts int, s stop) (path string, ok bool) {
	t.b.spend(stepsPerName)
	if len(head)+len(s.below) > MaxPath || headParts+s.parts > MaxDepth {
		return "", false
	}
	t.b.spend(len(head) + len(s.below))
	return strings.TrimPrefix(head+s.below, "/"), true
}

// aliases are the other paths a file is visible at through links.
type aliases struct {
	list []alias
	// tooMany is whether there are more than maxAliases of them.
	tooMany bool
	// tooLong is a link that makes the file visible at a path over
	// MaxPath or MaxDepth, which the flagger didn't follow, or "".
	tooLong string
}

// aliases returns the other keys at which the file at key k is visible
// through links, in a fixed order for a fixed set of links. A link
// whose target isn't known gives no alias: resolve flags it on its own.
func (t *tree) aliases(k string) aliases {
	var out aliases
	seen := map[string]bool{k: true}
	queue := []string{k}
	for i := 0; i < len(queue); i++ {
		for _, s := range t.stops(queue[i]) {
			for _, e := range s.n.into {
				a, ok := t.through(e.key, e.keyParts, s)
				switch {
				case !ok && out.tooLong == "":
					out.tooLong = e.path
				case !ok:
				case seen[a]:
				case len(out.list) == maxAliases:
					out.tooMany = true
					return out
				default:
					seen[a] = true
					out.list = append(out.list, alias{key: a, via: e.path})
					queue = append(queue, a)
				}
			}
		}
	}
	return out
}

// followed is where a path leads through the tree's links.
type followed struct {
	// keys are the path itself, and then each path a link on the way
	// resolves it to, along every link should two have one key.
	keys []string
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

// follow returns the keys a path in key form leads to through the
// tree's links, and why it doesn't end inside the tree: a link on the
// way points out of it or can't be read, the links loop, or they lead
// to a path over the limits or to more than maxAliases paths.
func (t *tree) follow(k string) followed {
	f := followed{keys: []string{k}, blamed: map[*edge]bool{}}
	seen := map[string]bool{k: true}
	for i := 0; i < len(f.keys); i++ {
		// The first stop is the top of the tree, which is no link.
		for _, s := range t.stops(f.keys[i])[1:] {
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
func (t *tree) step(f *followed, seen map[string]bool, s stop, e *edge) {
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
	case len(f.keys) > maxAliases:
		f.tooMany = true
	default:
		seen[next] = true
		f.keys = append(f.keys, next)
	}
}
