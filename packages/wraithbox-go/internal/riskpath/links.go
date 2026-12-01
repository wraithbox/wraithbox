package riskpath

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// maxAliases is how many other paths a file may be visible at through
// the tree's links before the flagger stops following them and flags
// the change with RuleLinkTarget. A link to one of its own ancestors
// reaches it.
const maxAliases = 64

// link is a symbolic link of the tree.
type link struct {
	path   string // as the guest wrote it, for the detail
	key    string
	target string // the target's key; "" is the top of the tree
	// problem is why the target isn't inside the tree, or "".
	problem string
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

// under returns the rest of k below target, starting with "/", or ""
// when k is target. ok is false when k isn't target or below it.
func under(k, target string) (rest string, ok bool) {
	switch {
	case target == "":
		return "/" + k, true
	case k == target:
		return "", true
	case strings.HasPrefix(k, target+"/"):
		return k[len(target):], true
	}
	return "", false
}

// aliases returns the other keys at which the file at key k is visible
// through links, in a fixed order for a fixed set of links. ok is false
// when there are more than maxAliases of them.
func aliases(k string, links []link) (out []alias, ok bool) {
	seen := map[string]bool{k: true}
	queue := []string{k}
	for len(queue) > 0 {
		q := queue[0]
		queue = queue[1:]
		for _, l := range links {
			if l.problem != "" {
				continue
			}
			rest, below := under(q, l.target)
			if !below || seen[l.key+rest] {
				continue
			}
			if len(out) == maxAliases {
				return out, false
			}
			a := l.key + rest
			seen[a] = true
			out = append(out, alias{key: a, via: l.path})
			queue = append(queue, a)
		}
	}
	return out, true
}

// follow returns the keys a path in key form leads to through the
// tree's links: k itself, then the path each link on the way resolves
// it to. problem is why it doesn't end inside the tree: a link on the
// way points out of it, or there are more than maxAliases steps, as in
// a loop.
func follow(k string, links []link) (keys []string, problem string) {
	keys = []string{k}
	for range maxAliases {
		l, rest, found := linkOn(k, links)
		switch {
		case !found:
			return keys, ""
		case l.problem != "":
			return keys, "target is reached through link " + l.path + ": " + l.problem
		}
		k = strings.TrimPrefix(l.target+rest, "/")
		keys = append(keys, k)
	}
	return keys, fmt.Sprintf("target takes more than %d links to resolve", maxAliases)
}

// linkOn returns the first link that is k or one of its directories,
// and the rest of k below it.
func linkOn(k string, links []link) (link, string, bool) {
	if k == "" {
		return link{}, "", false
	}
	for _, l := range links {
		if rest, below := under(k, l.key); below {
			return l, rest, true
		}
	}
	return link{}, "", false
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
		return a.path < b.path
	})
}
