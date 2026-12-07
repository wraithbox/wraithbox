package riskpath

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// This file is a reference model of what the flagger is for
// (S08-09-risky-changes, "Symbolic links"). It is slow and has no
// index: it builds the base tree and the tip tree as a case-insensitive
// host would see them, resolves every visible path through the links
// the way a file system does, and asks one question. When a path that a
// rule names shows another file in the tip than in the base, does the
// result have a flag of that rule?
//
// The model says nothing about an input it can't resolve with
// certainty: a path the flagger flags as unparseable, two paths with
// one key, or a link target the flagger refuses to follow. The flagger
// flags those on their own, and other tests hold it to that.

// The caps of the model. It leaves out what is over one.
const (
	modelDepth = 12   // components of a visible path
	modelHops  = 16   // links followed for one path
	modelPaths = 4000 // visible paths listed for one tree
)

// modelKey is the key of a path with every component folded in full.
func modelKey(p string) string {
	comps := strings.Split(p, "/")
	for i, c := range comps {
		comps[i] = foldComp(c)
	}
	return strings.Join(comps, "/")
}

// modelBadName reports whether the model leaves out a tree with the
// component c in a path or a link target: the flagger flags it, or a
// host may read it as another name.
func modelBadName(c string) bool {
	if c == "" || c == "." || c == ".." || len(c) > 255 || foldComp(c) == "" {
		return true
	}
	if strings.ContainsAny(c, "\\:\x00") || !utf8.ValidString(c) {
		return true
	}
	for i := 0; i+1 < len(c); i++ {
		if c[i] == '~' && c[i+1] >= '0' && c[i+1] <= '9' {
			return true
		}
	}
	return false
}

// modelWorld is one tree as a case-insensitive host sees it.
type modelWorld struct {
	// entries are the files and links by the key of their path.
	entries map[string]Entry
	dirs    map[string]bool
	// kids are the names in each directory, as keys, sorted.
	kids map[string][]string
	read Reader
}

// newModelWorld returns the host's view of the files, by path. ok is
// false for a tree the model says nothing about.
func newModelWorld(files map[string]Entry, read Reader) (w *modelWorld, ok bool) {
	w = &modelWorld{entries: map[string]Entry{}, dirs: map[string]bool{"": true}, kids: map[string][]string{}, read: read}
	for p, e := range files {
		k := modelKey(p)
		if _, twice := w.entries[k]; twice || !modelEntry(e) {
			return nil, false
		}
		w.entries[k] = e
	}
	for k := range w.entries {
		w.addDirs(k)
	}
	for dir, names := range w.kids {
		// A file and a directory at one key is a collision too.
		if _, file := w.entries[dir]; file {
			return nil, false
		}
		slices.Sort(names)
	}
	return w, true
}

// modelEntry reports whether the model has a view of a tree with e: a
// file or a link at a path within the caps, whose components are names
// that every host reads alike.
func modelEntry(e Entry) bool {
	comps := strings.Split(e.Path, "/")
	if len(e.Path) > 1024 || len(comps) > modelDepth || slices.ContainsFunc(comps, modelBadName) {
		return false
	}
	return e.Mode == ModeFile || e.Mode == ModeExec || e.Mode == ModeLink
}

// addDirs adds the directories above the entry with key k, and its name
// to the directory it is in.
func (w *modelWorld) addDirs(k string) {
	for dir, name := modelSplit(k); ; dir, name = modelSplit(dir) {
		if !slices.Contains(w.kids[dir], name) {
			w.kids[dir] = append(w.kids[dir], name)
		}
		if w.dirs[dir] {
			return
		}
		w.dirs[dir] = true
	}
}

// modelSplit returns the directory and the last component of a key.
func modelSplit(k string) (dir, name string) {
	dir, name, found := strings.CutLast(k, "/")
	if !found {
		return "", k
	}
	return dir, name
}

// modelFound is what a visible path resolves to.
type modelFound struct {
	// what is "" for nothing, "dir", or the mode and ID of a file.
	what string
	id   string
	// real is the key of the path it is at with no link on the way.
	real string
	// hard is whether the model can't say what it resolves to.
	hard bool
	// links are the keys of the links followed, in order.
	links []string
}

// target returns the components of a link target as keys, with its
// leading ".." kept. ok is false for a target the flagger doesn't
// follow, and flags instead.
func (w *modelWorld) target(id string) (comps []string, ok bool) {
	b, err := w.read(id, MaxLinkTarget)
	if err != nil || len(b) == 0 || len(b) > MaxLinkTarget || b[0] == '/' {
		return nil, false
	}
	named := false
	for c := range strings.SplitSeq(string(b), "/") {
		switch {
		case c == "" || c == ".":
		case c == "..":
			if named {
				return nil, false
			}
			comps = append(comps, c)
		case modelBadName(c):
			return nil, false
		default:
			named = true
			comps = append(comps, foldComp(c))
		}
	}
	return comps, true
}

// resolve returns what the path with key v shows, as a file system
// resolves it: component by component, with each link replaced by its
// target.
func (w *modelWorld) resolve(v string) modelFound {
	var cur []string
	var found modelFound
	queue := strings.Split(v, "/")
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == ".." {
			if len(cur) == 0 {
				return modelFound{hard: true}
			}
			cur = cur[:len(cur)-1]
			continue
		}
		next := strings.Join(append(slices.Clone(cur), c), "/")
		e, isEntry := w.entries[next]
		switch {
		case isEntry && e.Mode == ModeLink:
			target, ok := w.target(e.ID)
			if !ok || len(found.links) == modelHops || len(cur)+len(target)+len(queue) > 4*modelDepth {
				return modelFound{hard: true}
			}
			found.links = append(found.links, next)
			queue = append(target, queue...)
		case isEntry && len(queue) > 0:
			return modelFound{links: found.links}
		case isEntry:
			found.what, found.id, found.real = fmt.Sprintf("%o %s", uint32(e.Mode), e.ID), e.ID, next
			return found
		case w.dirs[next]:
			cur = append(cur, c)
		default:
			return modelFound{links: found.links}
		}
	}
	found.what, found.real = "dir", strings.Join(cur, "/")
	return found
}

// visible adds the paths that show a file to out, as keys.
func (w *modelWorld) visible(out map[string]bool) {
	listed := 0
	var walk func(v, dir string, depth int)
	walk = func(v, dir string, depth int) {
		for _, name := range w.kids[dir] {
			if listed++; listed > modelPaths {
				return
			}
			p := name
			if v != "" {
				p = v + "/" + name
			}
			switch f := w.resolve(p); {
			case f.hard, f.what == "":
			case f.what != "dir":
				out[p] = true
			case depth < modelDepth:
				walk(p, f.real, depth+1)
			}
		}
	}
	walk("", "", 1)
}

// modelTrees returns the files of the tip and of the base of in, by
// path. The tip is in.Tree with the new side of each change, and the
// base is the tip with the old side of each change.
func modelTrees(in Input) (base, tip map[string]Entry) {
	base, tip = map[string]Entry{}, map[string]Entry{}
	for _, e := range in.Tree {
		tip[e.Path] = e
	}
	for _, ch := range in.Changes {
		delete(tip, ch.Path)
		if ch.NewMode != ModeNone {
			tip[ch.Path] = Entry{Path: ch.Path, Mode: ch.NewMode, ID: ch.NewID}
		}
	}
	maps.Copy(base, tip)
	for _, ch := range in.Changes {
		delete(base, ch.Path)
		if ch.OldMode != ModeNone {
			base[ch.Path] = Entry{Path: ch.Path, Mode: ch.OldMode, ID: ch.OldID}
		}
	}
	return base, tip
}

// modelInput returns in as the model reads it: each path once in the
// changes, and the tree that of the tip. Check gets this input, so the
// flagger and the model look at the same two trees.
func modelInput(in Input) Input {
	out := Input{Read: in.Read, Tree: []Entry{}}
	seen := map[string]bool{}
	for _, ch := range in.Changes {
		if !seen[ch.Path] {
			seen[ch.Path] = true
			out.Changes = append(out.Changes, ch)
		}
	}
	in.Changes = out.Changes
	_, tip := modelTrees(in)
	for _, e := range tip {
		out.Tree = append(out.Tree, e)
	}
	sort.Slice(out.Tree, func(i, j int) bool { return out.Tree[i].Path < out.Tree[j].Path })
	return out
}

// modelNamed returns the rules that name the key k: those it matches,
// those it is a leading part of, and that of a manifest's name.
func modelNamed(k string) []Rule {
	out := matchKey(k)
	for _, l := range leadingRules(k) {
		out = append(out, l.rule)
	}
	if r, ok := manifestRule(k); ok {
		out = append(out, r)
	}
	return out
}

// modelSaysNothing reports whether a result names a limit, or a link
// target that leads to too many paths or to one over the path limits.
// The flagger then didn't look at everything, and said so.
func modelSaysNothing(got []Group) bool {
	for _, g := range got {
		for _, f := range g.Flags {
			if f.Rule == RuleUnchecked || strings.Contains(f.Detail, "target leads to more than") || strings.Contains(f.Detail, "over the path limits") {
				return true
			}
		}
	}
	return false
}

// modelGaps returns what the model finds missing from got, the result
// of Check for in, which is in the form of modelInput: each visible path
// that a rule names and that shows another file in the tip than in the
// base, with no flag of that rule in got.
func modelGaps(in Input, got []Group) []string {
	if in.Read == nil || modelSaysNothing(got) {
		return nil
	}
	baseFiles, tipFiles := modelTrees(in)
	base, ok := newModelWorld(baseFiles, in.Read)
	if !ok {
		return nil
	}
	tip, ok := newModelWorld(tipFiles, in.Read)
	if !ok {
		return nil
	}
	paths := map[string]bool{}
	base.visible(paths)
	tip.visible(paths)
	flagged, links := modelFlagged(got)
	var gaps []string
	for _, v := range slices.Sorted(maps.Keys(paths)) {
		b, t := base.resolve(v), tip.resolve(v)
		for _, r := range modelRules(in.Read, v, b, t) {
			if !flagged[r] && !modelByLink(r, links, b, t) {
				gaps = append(gaps, fmt.Sprintf("%s shows %q in the base and %q in the tip, and nothing is flagged with %s", v, b.what, t.what, r))
			}
		}
	}
	return gaps
}

// modelFlagged returns the rules that got has a flag of, and the keys
// of the paths it flags RuleLink.
func modelFlagged(got []Group) (rules map[Rule]bool, links map[string]bool) {
	rules, links = map[Rule]bool{}, map[string]bool{}
	for _, g := range got {
		rules[g.Rule] = true
		if g.Rule != RuleLink {
			continue
		}
		for _, f := range g.Flags {
			links[modelKey(f.Path)] = true
		}
	}
	return rules, links
}

// modelRules returns the rules that a result has to have a flag of when
// the path with key v shows b in the base and t in the tip: none when
// the two are the same or the model can't say, and otherwise the rules
// that match v, and that of a manifest at v whose diff sees a change.
func modelRules(read Reader, v string, b, t modelFound) []Rule {
	if b.hard || t.hard || b.what == t.what {
		return nil
	}
	rules := matchKey(v)
	if r, isManifest := manifestRule(v); isManifest && modelManifestChanged(read, r, b, t) {
		rules = append(rules, r)
	}
	return rules
}

// modelByLink reports whether a RuleLink flag stands in for the rule r
// at a path that shows b in the base and t in the tip. The flagger
// flags every added, deleted or retargeted link and doesn't look below
// its targets for the names of rules (S08-09-risky-changes, "Symbolic
// links"). So the flag of a link on the way stands in for a rule that
// names what a side resolves to below its first link: the path it is
// really at, or a link after the first. A rule that names the first
// link itself still needs its own flag.
func modelByLink(r Rule, links map[string]bool, b, t modelFound) bool {
	files, flaggedLink := 0, false
	for _, f := range []modelFound{b, t} {
		for _, l := range f.links {
			flaggedLink = flaggedLink || links[l]
		}
		if f.what == "" || f.what == "dir" {
			continue
		}
		if !belowFirstLink(f, r) {
			return false
		}
		files++
	}
	return files > 0 && flaggedLink
}

// belowFirstLink reports whether the rule r names what f resolves to at
// a place below the first link on its way: the path it is really at, or
// a link followed after the first one.
func belowFirstLink(f modelFound, r Rule) bool {
	if len(f.links) == 0 {
		return false
	}
	if slices.Contains(modelNamed(f.real), r) {
		return true
	}
	for _, l := range f.links[1:] {
		if slices.Contains(modelNamed(l), r) {
			return true
		}
	}
	return false
}

// modelManifestChanged reports whether the rule's manifest diff sees a
// change between what a path shows in the base and in the tip. A side
// that isn't a file compares as no content. It is false when a side
// can't be read: the flagger flags that, and the model says nothing.
func modelManifestChanged(read Reader, r Rule, b, t modelFound) bool {
	var content [2][]byte
	for i, f := range []modelFound{b, t} {
		if f.what == "" || f.what == "dir" {
			continue
		}
		c, err := read(f.id, MaxManifest)
		if err != nil || len(c) > MaxManifest {
			return false
		}
		content[i] = c
	}
	_, changed := manifestDiffs[r](content[0], content[1])
	return changed
}
