package riskpath

import (
	"fmt"
	"sort"
	"strings"
)

// maxCollisionNames is how many other spellings a collision's detail
// names before it counts the rest.
const maxCollisionNames = 8

// dirNode is one directory or file of the tree, by the keys of its
// components. Each component is keyed once per directory, and the
// whole tree costs memory in proportion to its paths, however deep.
type dirNode struct {
	// spellings are the components, as the guest wrote them, that have
	// this node's key in its parent.
	spellings map[string]bool
	sorted    []string // spellings, sorted on first use
	children  map[string]*dirNode
}

func newDirNode() *dirNode {
	return &dirNode{spellings: map[string]bool{}, children: map[string]*dirNode{}}
}

// nameTree is every path of the tree, for the collision check.
type nameTree struct {
	root *dirNode
	// keys caches the key of each component seen.
	keys map[string]string
}

func newNameTree() *nameTree {
	return &nameTree{root: newDirNode(), keys: map[string]string{}}
}

func (t *nameTree) keyOf(c string) string {
	k, ok := t.keys[c]
	if !ok {
		k = keyComp(c)
		t.keys[c] = k
	}
	return k
}

// add records p and each of its directories.
func (t *nameTree) add(p string) {
	n := t.root
	for c := range strings.SplitSeq(p, "/") {
		k := t.keyOf(c)
		child := n.children[k]
		if child == nil {
			child = newDirNode()
			n.children[k] = child
		}
		child.spellings[c] = true
		n = child
	}
}

// collision returns the detail of a collision of p with another path
// of the tree, or "". It looks at the first directory or file of p
// that has another spelling. Every directory above it has one spelling
// only, so the other paths are p's directory and the other spelling.
// That one is the same file as p on a case-insensitive host
// (S08-09-risky-changes, "Collisions").
func (t *nameTree) collision(p string) string {
	n := t.root
	dir := ""
	for c := range strings.SplitSeq(p, "/") {
		n = n.children[t.keyOf(c)]
		if n == nil {
			return ""
		}
		if len(n.spellings) > 1 {
			return n.detail(dir, c)
		}
		dir += c + "/"
	}
	return ""
}

// detail names up to maxCollisionNames other spellings of c, in dir.
func (n *dirNode) detail(dir, c string) string {
	if n.sorted == nil {
		for s := range n.spellings {
			n.sorted = append(n.sorted, s)
		}
		sort.Strings(n.sorted)
	}
	var names []string
	for _, s := range n.sorted {
		if s == c {
			continue
		}
		if len(names) == maxCollisionNames {
			return fmt.Sprintf("same file as %s and %d more", strings.Join(names, ", "), len(n.sorted)-1-len(names))
		}
		names = append(names, dir+s)
	}
	return "same file as " + strings.Join(names, ", ")
}
