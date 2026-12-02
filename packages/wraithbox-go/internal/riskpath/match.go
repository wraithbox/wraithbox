package riskpath

import (
	"path"
	"slices"
	"strings"
)

// pattern is one name or directory of a nameRule, split into
// components.
type pattern struct {
	rule  Rule
	text  string
	comps []string
}

// matcher indexes nameRules, so matching a path costs a map lookup per
// component and not a pass over every name.
type matcher struct {
	// dirs are the directories by their first component.
	dirs map[string][]pattern
	// names are the names by their last component.
	names map[string][]pattern
	globs []pattern
	// leading are the names and directories of more than one
	// component by each of their leading parts, as a key.
	leading map[string][]pattern
	// maxLead is the most components a leading part has.
	maxLead int
}

var rules = newMatcher(nameRules)

func newMatcher(list []nameRule) *matcher {
	m := &matcher{dirs: map[string][]pattern{}, names: map[string][]pattern{}, leading: map[string][]pattern{}}
	add := func(r Rule, text string, index map[string][]pattern, at func([]string) string) {
		p := pattern{rule: r, text: text, comps: strings.Split(text, "/")}
		index[at(p.comps)] = append(index[at(p.comps)], p)
		for j := 1; j < len(p.comps); j++ {
			lead := strings.Join(p.comps[:j], "/")
			m.leading[lead] = append(m.leading[lead], p)
			m.maxLead = max(m.maxLead, j)
		}
	}
	first := func(c []string) string { return c[0] }
	last := func(c []string) string { return c[len(c)-1] }
	for _, r := range list {
		for _, d := range r.dirs {
			add(r.rule, d, m.dirs, first)
		}
		for _, n := range r.names {
			add(r.rule, n, m.names, last)
		}
		for _, g := range r.globs {
			m.globs = append(m.globs, pattern{rule: r.rule, text: g})
		}
	}
	return m
}

// matchKey returns the name rules a path in key form matches, in the
// order of nameRules.
func matchKey(k string) []Rule {
	comps := strings.Split(k, "/")
	hit := map[Rule]bool{}
	for i, c := range comps {
		for _, p := range rules.dirs[c] {
			hit[p.rule] = hit[p.rule] || p.at(comps, i)
		}
	}
	last := comps[len(comps)-1]
	for _, p := range rules.names[last] {
		hit[p.rule] = hit[p.rule] || p.at(comps, len(comps)-len(p.comps))
	}
	for _, p := range rules.globs {
		if ok, _ := path.Match(p.text, last); ok { // the globs are constants and valid
			hit[p.rule] = true
		}
	}
	var out []Rule
	for _, r := range nameRules {
		if hit[r.rule] {
			hit[r.rule] = false
			out = append(out, r.rule)
		}
	}
	return out
}

// leading is a rule and its names of more than one component whose
// leading part a path ends with.
type leading struct {
	rule  Rule
	names []string // sorted
}

// leadingRules returns the names and directories of more than one
// component whose leading part a path in key form ends with, such as
// .github/workflows for .github, by rule in the order of nameRules. A
// link at such a path puts its target's content under the rest of the
// name.
func leadingRules(k string) []leading {
	comps := strings.Split(k, "/")
	names := map[Rule][]string{}
	for j := 1; j <= rules.maxLead && j <= len(comps); j++ {
		for _, p := range rules.leading[strings.Join(comps[len(comps)-j:], "/")] {
			names[p.rule] = append(names[p.rule], p.text)
		}
	}
	var out []leading
	for _, r := range nameRules {
		if n := names[r.rule]; n != nil {
			delete(names, r.rule)
			slices.Sort(n)
			out = append(out, leading{rule: r.rule, names: n})
		}
	}
	return out
}

// at reports whether the components of p are those of comps from i.
func (p pattern) at(comps []string, i int) bool {
	return i >= 0 && i+len(p.comps) <= len(comps) && slices.Equal(comps[i:i+len(p.comps)], p.comps)
}
