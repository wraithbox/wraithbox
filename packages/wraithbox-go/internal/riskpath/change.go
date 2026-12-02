package riskpath

import "fmt"

// change adds what the tree and its links show about one change: the
// names a link makes it visible at, the target of a changed link, and a
// collision (S08-09-risky-changes, "Symbolic links" and "Collisions").
// Each rule flags the change once here, so its flags are a fixed number
// however many links lead to it.
func (t *tree) change(o owned) {
	ch := o.ch
	as := t.aliases(o.key)
	if as.tooMany {
		t.flag(ch.Path, RuleLinkTarget, fmt.Sprintf("visible at more than %d paths through links", maxAliases))
	}
	if as.tooLong != "" {
		t.flag(ch.Path, RuleLinkTarget, "visible at a path over the path limits"+throughLink(as.tooLong))
	}
	t.aliasNames(o, as.list)
	if ch.NewMode == ModeLink {
		t.aliasLinkNames(o, as.list)
		t.linkTarget(ch)
	}
	if ch.NewMode != ModeNone {
		if d := t.collision(ch.Path, o.key); d != "" {
			t.flag(ch.Path, RuleCollision, d)
		}
	}
	if isFile(ch.NewMode) {
		t.aliasManifests(o, as.list)
	}
}

// match is matchKey for a path that a link gave.
func (t *tree) match(k string) []Rule {
	t.b.spend(2*len(k) + stepsPerItem)
	return matchKey(k)
}

// aliasNames flags the name rules that a change matches at a path a
// link makes it visible at, and not at its own.
func (t *tree) aliasNames(o owned, as []alias) {
	done := map[Rule]bool{}
	for _, r := range o.rules {
		done[r] = true
	}
	for _, a := range as {
		for _, r := range t.match(a.key) {
			if !done[r] {
				done[r] = true
				t.flag(o.ch.Path, r, status(o.ch)+throughLink(a.via))
			}
		}
	}
}

// aliasLinkNames flags what a changed link exposes by a name that
// another link makes it visible at.
func (t *tree) aliasLinkNames(o owned, as []alias) {
	done := map[Rule]bool{}
	for _, n := range linkNames(o.key) {
		done[n.rule] = true
	}
	for _, a := range as {
		t.b.spend(2*len(a.key) + stepsPerItem)
		for _, n := range linkNames(a.key) {
			if !done[n.rule] {
				done[n.rule] = true
				t.flag(o.ch.Path, n.rule, n.detail+throughLink(a.via))
			}
		}
	}
}

// aliasManifests asks for the comparison of a changed file that a link
// makes visible at a manifest's name.
func (t *tree) aliasManifests(o owned, as []alias) {
	done := map[Rule]bool{}
	if r, ok := manifestRule(o.key); ok {
		done[r] = true
	}
	for _, a := range as {
		t.b.spend(stepsPerName)
		if r, ok := manifestRule(a.key); ok && !done[r] {
			done[r] = true
			t.b.spend(stepsPerItem)
			t.found.manifests = append(t.found.manifests, manifest{ch: o.ch, rule: r, via: a.via})
		}
	}
}

// linkTarget flags a changed link whose target leaves the tree or
// can't be resolved, and the rules and manifest names its target and
// the links on the way match.
func (t *tree) linkTarget(ch Change) {
	l := t.links[linkID{ch.Path, ch.NewID}]
	if l == nil {
		// collect has every changed link, so this is a bug. Fail closed.
		t.flag(ch.Path, RuleLinkTarget, uncheckedLink)
		return
	}
	if l.problem != "" {
		t.flag(ch.Path, RuleLinkTarget, l.problem)
		return
	}
	f := t.follow(l.target)
	for _, p := range f.problems {
		t.flag(ch.Path, RuleLinkTarget, p)
	}
	if f.more > 0 {
		t.flag(ch.Path, RuleLinkTarget, fmt.Sprintf("target is reached through %d more links with a problem", f.more))
	}
	if f.tooMany {
		t.flag(ch.Path, RuleLinkTarget, fmt.Sprintf("target leads to more than %d paths through links", maxAliases))
	}
	done := map[Rule]bool{}
	for _, k := range f.keys {
		rules := t.match(k)
		if r, ok := manifestRule(k); ok {
			rules = append(rules, r)
		}
		for _, r := range rules {
			if !done[r] {
				done[r] = true
				t.flag(ch.Path, r, "link to "+clip(l.raw, maxTarget))
			}
		}
	}
}
