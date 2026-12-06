package riskpath

import (
	"testing"
)

// linkFlagCase is a change that adds, deletes or retargets a link, so
// that a name of a rule below its old or its new target shows another
// file. The flagger flags the link RuleLink and doesn't look below its
// targets (S08-09-risky-changes, "Symbolic links"; #989). The blob of a
// link is its target and that of a file its content (selfRead).
type linkFlagCase struct {
	name   string
	in     Input
	path   string
	detail string
}

func linkFlagCases() []linkFlagCase {
	makefiles := []Entry{
		{Path: "v1/Makefile", Mode: ModeFile, ID: "one"},
		{Path: "v2/Makefile", Mode: ModeFile, ID: "two"},
	}
	tree := func(e ...Entry) []Entry { return append(e, makefiles...) }
	return []linkFlagCase{
		{
			"retargeted",
			Input{Changes: []Change{relinked("tools", "v1", "v2")}, Tree: tree(treeLink("tools", "v2"))},
			"tools", "link retargeted",
		},
		{
			"added",
			Input{Changes: []Change{addedLink("tools", "v2")}, Tree: tree(treeLink("tools", "v2"))},
			"tools", "link added",
		},
		{
			"deleted",
			Input{Changes: []Change{{Path: "tools", OldMode: ModeLink, OldID: "v1"}}, Tree: tree()},
			"tools", "link deleted",
		},
		{
			"replaced by a link",
			Input{
				Changes: []Change{{Path: "tools", OldMode: ModeFile, OldID: "x", NewMode: ModeLink, NewID: "v2"}},
				Tree:    tree(treeLink("tools", "v2")),
			},
			"tools", "replaced by a link",
		},
		{
			"link replaced by a file",
			Input{
				Changes: []Change{{Path: "tools", OldMode: ModeLink, OldID: "v1", NewMode: ModeFile, NewID: "x"}},
				Tree:    tree(Entry{Path: "tools", Mode: ModeFile, ID: "x"}),
			},
			"tools", "link replaced",
		},
		{
			// v2/.claude is an unchanged link to cfg, so
			// tools/.claude/settings.json changes with tools.
			"a link below the target",
			Input{
				Changes: []Change{relinked("tools", "v1", "v2")},
				Tree: []Entry{
					treeLink("tools", "v2"),
					{Path: "v1/.claude/settings.json", Mode: ModeFile, ID: "one"},
					treeLink("v2/.claude", "cfg"),
					{Path: "v2/cfg/settings.json", Mode: ModeFile, ID: "two"},
				},
			},
			"tools", "link retargeted",
		},
		{
			// The target of the unchanged link tools passes through x,
			// and the name of the rule is below both.
			"a link on the way of another link's target",
			Input{
				Changes: []Change{relinked("x", "v1", "v2")},
				Tree: []Entry{
					treeLink("tools", "x/sub"), treeLink("x", "v2"),
					{Path: "v1/sub/Makefile", Mode: ModeFile, ID: "one"},
					{Path: "v2/sub/Makefile", Mode: ModeFile, ID: "two"},
				},
			},
			"x", "link retargeted",
		},
	}
}

func TestEveryChangedLinkIsFlagged(t *testing.T) {
	for _, tt := range linkFlagCases() {
		t.Run(tt.name, func(t *testing.T) {
			tt.in.Read = selfRead
			g, _ := bounded(t, tt.in, defaultLimits)
			if !hasFlag(g, tt.path, RuleLink, tt.detail) {
				t.Errorf("%s is not flagged %s %q: %v", tt.path, RuleLink, tt.detail, g)
			}
			// The model sees a change at a name of a rule, and the flag
			// of the link stands in for it.
			in := modelInput(tt.in)
			if gaps := modelGaps(in, nil); len(gaps) == 0 {
				t.Errorf("the model sees no change at a name of a rule")
			}
			if gaps := modelGaps(in, Check(in)); gaps != nil {
				t.Errorf("the model finds missing: %q", gaps)
			}
			// Without the flag of the link, the model finds the gap: the
			// result has nothing else for it.
			if gaps := modelGaps(in, without(Check(in), RuleLink)); len(gaps) == 0 {
				t.Errorf("the result covers the change without %s", RuleLink)
			}
		})
	}
}

// The flag of a changed link needs only its modes and IDs, so a limit
// of the links doesn't take it away (S08-09-risky-changes, "Limits").
func TestLinkFlagKeptOverLimits(t *testing.T) {
	in := linkFlagCases()[0].in
	in.Read = selfRead
	for name, lim := range map[string]limits{
		"no link steps": func() limits { l := defaultLimits; l.linkSteps = 0; return l }(),
		"no links":      func() limits { l := defaultLimits; l.links = 0; return l }(),
	} {
		g, _ := bounded(t, in, lim)
		if !hasFlag(g, "tools", RuleLink, "link retargeted") {
			t.Errorf("%s: tools is not flagged %s: %v", name, RuleLink, g)
		}
		if uncheckedDetails(g) == nil {
			t.Errorf("%s: no %s flag: %v", name, RuleUnchecked, g)
		}
	}
}

// The flag is in addition to the flags a link has by its name: .claude
// retargeted is still agent-config.
func TestLinkFlagKeepsNameRules(t *testing.T) {
	in := Input{
		Changes: []Change{relinked(".claude", "v1", "v2")},
		Tree:    []Entry{treeLink(".claude", "v2"), treeFile("v1/settings.json"), {Path: "v2/settings.json", Mode: ModeFile, ID: "other"}},
		Read:    selfRead,
	}
	g := Check(in)
	if !hasFlag(g, ".claude", RuleLink, "link retargeted") || !flagged(g, ".claude", RuleAgentConfig) {
		t.Errorf(".claude retargeted: %v, want %s and %s", g, RuleLink, RuleAgentConfig)
	}
	// A rule that names the link itself needs its own flag: the model
	// doesn't take the flag of the link for it.
	in = modelInput(in)
	if gaps := modelGaps(in, without(Check(in), RuleAgentConfig)); len(gaps) == 0 {
		t.Errorf("the model takes %s for %s at the link's own name", RuleLink, RuleAgentConfig)
	}
}

// A change that leaves a link as it was, or has no link on either side,
// gets no flag of a link.
func TestNoLinkFlag(t *testing.T) {
	for _, ch := range []Change{
		{Path: "tools", OldMode: ModeLink, NewMode: ModeLink, OldID: "v1", NewID: "v1"},
		{Path: "tools", OldMode: ModeFile, NewMode: ModeExec, OldID: "a", NewID: "b"},
		added("tools"),
	} {
		if g := Check(Input{Changes: []Change{ch}, Tree: []Entry{}, Read: selfRead}); flagged(g, "tools", RuleLink) {
			t.Errorf("%+v: flagged %s: %v", ch, RuleLink, g)
		}
	}
}
