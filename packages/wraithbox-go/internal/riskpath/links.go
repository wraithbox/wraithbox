package riskpath

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// maxAliases is how many other paths a file may be visible at through
// the tree's links, and how many paths a link target may lead to,
// before the flagger stops following them and flags the change with
// RuleLinkTarget. A link to one of its own ancestors reaches it.
const maxAliases = 64

// link is a symbolic link of the tree.
type link struct {
	path   string // as the guest wrote it, for the detail
	key    string
	target string // the target's key; "" is the top of the tree
	// problem is why the target isn't inside the tree, or "".
	problem string
	// changed is whether the link is one of the changes.
	changed bool
}

// alias is another path at which a file is visible, through link via.
type alias struct {
	key string
	via string
}

// resolveTarget returns the key of the path a link at linkPath points
// to, or why it doesn't point inside the tree. It reads the target
// lexically. A ".." after a named component is refused, because the
// named component may itself be a link that leads elsewhere, and so
// are absolute targets and Windows drive and separator forms.
func resolveTarget(linkPath, target string) (string, string) {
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
	k := key(strings.Join(dir, "/"))
	if hasEmptyComponent(k) {
		return "", "link target has a component of only dots and spaces"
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

// below returns the rest of k below p, one of the prefixes of k,
// starting with "/", or "" when k is p.
func below(k, p string) string {
	if p == "" {
		return "/" + k
	}
	return k[len(p):]
}

// prefixes returns the top of the tree (""), each directory of a path
// in key form, and the path itself, shortest first.
func prefixes(k string) []string {
	out := []string{""}
	for i := range len(k) {
		if k[i] == '/' {
			out = append(out, k[:i])
		}
	}
	return append(out, k)
}

// linkIndex is the tree's links, indexed so that finding the links on
// a path, or the links into it, costs a map lookup per component.
type linkIndex struct {
	all []link // sorted
	// byTarget are the links that resolve inside the tree, by target.
	byTarget map[string][]link
	// byKey are all links, by their own key.
	byKey map[string][]link
}

func newLinkIndex(links []link) *linkIndex {
	sortLinks(links)
	x := &linkIndex{all: links, byTarget: map[string][]link{}, byKey: map[string][]link{}}
	for _, l := range links {
		x.byKey[l.key] = append(x.byKey[l.key], l)
		if l.problem == "" {
			x.byTarget[l.target] = append(x.byTarget[l.target], l)
		}
	}
	return x
}

// aliases returns the other keys at which the file at key k is visible
// through links, in a fixed order for a fixed set of links. ok is false
// when there are more than maxAliases of them. A link whose target
// isn't known gives no alias: Check flags it on its own.
func (x *linkIndex) aliases(k string) (out []alias, ok bool) {
	seen := map[string]bool{k: true}
	queue := []string{k}
	for len(queue) > 0 {
		q := queue[0]
		queue = queue[1:]
		for _, t := range prefixes(q) {
			rest := below(q, t)
			for _, l := range x.byTarget[t] {
				a := l.key + rest
				if seen[a] {
					continue
				}
				if len(out) == maxAliases {
					return out, false
				}
				seen[a] = true
				out = append(out, alias{key: a, via: l.path})
				queue = append(queue, a)
			}
		}
	}
	return out, true
}

// follow returns the keys a path in key form leads to through the
// tree's links: k itself, then each path a link on the way resolves it
// to, along every link should two have one key. problems are why it
// doesn't end inside the tree: a link on the way points out of it or
// can't be read, the links loop, or they lead to more than maxAliases
// paths.
func (x *linkIndex) follow(k string) (keys, problems []string) {
	seen := map[string]bool{k: true}
	keys = []string{k}
	for i := 0; i < len(keys); i++ {
		for _, p := range prefixes(keys[i])[1:] {
			rest := below(keys[i], p)
			for _, l := range x.byKey[p] {
				if l.problem != "" {
					problems = append(problems, "target is reached through link "+l.path+": "+l.problem)
					continue
				}
				next := strings.TrimPrefix(l.target+rest, "/")
				switch {
				case seen[next]:
					problems = append(problems, "target loops through link "+l.path)
				case len(keys) > maxAliases:
					return keys, append(problems, fmt.Sprintf("target leads to more than %d paths through links", maxAliases))
				default:
					seen[next] = true
					keys = append(keys, next)
				}
			}
		}
	}
	return keys, problems
}

// sortLinks puts links in a fixed order, so aliases and so Check don't
// depend on the order of the input.
func sortLinks(links []link) {
	sort.Slice(links, func(i, j int) bool {
		a, b := links[i], links[j]
		if a.key != b.key {
			return a.key < b.key
		}
		if a.target != b.target {
			return a.target < b.target
		}
		if a.path != b.path {
			return a.path < b.path
		}
		return a.problem < b.problem
	})
}
