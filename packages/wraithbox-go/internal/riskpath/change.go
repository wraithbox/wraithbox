package riskpath

import "fmt"

// change adds what the links show about one change: the names a link
// makes it visible at, and the target of a changed link
// (S08-09-risky-changes, "Symbolic links"). Each rule flags the change
// once here, so its flags are a fixed number however many links lead to
// it.
func (t *linkPart) change(o owned) {
	ch := o.ch
	as := t.reach(spot{rest: "/" + ch.Path}, isLink(ch))
	if as.tooMany {
		t.tooMany(o)
	}
	if as.tooLong != "" {
		t.flag(ch.Path, RuleLinkTarget, "visible at a path over the path limits"+throughLink(as.tooLong))
	}
	names := make([]string, len(as.list))
	for i, a := range as.list {
		t.b.spend(2*(len(a.at.head)+len(a.at.rest)) + stepsPerItem)
		names[i] = a.at.name()
	}
	t.aliasNames(o, as.list, names)
	if isLink(ch) {
		t.aliasLinkNames(o, as.list, names)
	}
	if ch.NewMode == ModeLink {
		t.linkTarget(ch)
	}
	if isFile(ch.OldMode) || isFile(ch.NewMode) {
		t.aliasManifests(o, as.list, names)
	}
}

// tooMany flags a change that is visible at more than maxAliases paths.
// The flagger didn't look at the paths past that number, and the guest
// chooses which links sort first. So the change is also flagged with
// each rule that a link of the tree is at a name of: one of the paths
// not looked at may be below that link.
func (t *linkPart) tooMany(o owned) {
	detail := fmt.Sprintf("visible at more than %d paths through links", maxAliases)
	t.flag(o.ch.Path, RuleLinkTarget, detail)
	done := map[Rule]bool{}
	for _, r := range o.rules {
		done[r] = true
	}
	for _, r := range t.linkNamed() {
		if !done[r] {
			t.flag(o.ch.Path, r, detail+", and a link of the tree is at a name of this rule")
		}
	}
}

// aliasNames flags the name rules that a change matches at a path a
// link makes it visible at, and not at its own.
func (t *linkPart) aliasNames(o owned, as []alias, names []string) {
	done := map[Rule]bool{}
	for _, r := range o.rules {
		done[r] = true
	}
	for i, a := range as {
		for _, r := range matchKey(names[i]) {
			if !done[r] {
				done[r] = true
				t.flag(o.ch.Path, r, status(o.ch)+a.how)
			}
		}
	}
}

// aliasLinkNames flags what a change with a link on one side exposes by
// a name that another link makes it visible at, or by the name of a
// link whose target passes through it.
func (t *linkPart) aliasLinkNames(o owned, as []alias, names []string) {
	done := map[Rule]bool{}
	for _, n := range linkNames(o.name) {
		done[n.rule] = true
	}
	for i, a := range as {
		for _, n := range linkNames(names[i]) {
			if !done[n.rule] {
				done[n.rule] = true
				t.flag(o.ch.Path, n.rule, n.detail+a.how)
			}
		}
	}
}

// aliasManifests asks for the comparison of a changed file that a link
// makes visible at a manifest's name. A link whose target only passes
// through the change doesn't show the change's content, and
// aliasLinkNames flags it.
func (t *linkPart) aliasManifests(o owned, as []alias, names []string) {
	done := map[Rule]bool{}
	if r, ok := manifestRule(o.name); ok {
		done[r] = true
	}
	for i, a := range as {
		if a.onWay {
			continue
		}
		if r, ok := manifestRule(names[i]); ok && !done[r] {
			done[r] = true
			t.b.spend(stepsPerItem)
			t.found.manifests = append(t.found.manifests, manifest{ch: o.ch, rule: r, how: a.how})
		}
	}
}

// linkTarget flags a changed link whose target leaves the tree or
// can't be resolved, and the rules and manifest names its target and
// the links on the way match.
func (t *linkPart) linkTarget(ch Change) {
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
	for _, at := range f.at {
		k := at.head
		t.b.spend(2*len(k) + stepsPerItem)
		rules := matchKey(k)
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
