package riskpath

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The tests in this file hold the flagger to the order in which a limit
// takes work away (S08-09-risky-changes, "Limits"), on the inputs the
// third reviews of #966 used against it: a limit may cost the guest's
// own junk its checks, and never another file its flag.

func modified(p string) Change {
	return Change{Path: p, OldMode: ModeFile, NewMode: ModeFile, OldID: "o", NewID: "n"}
}

// linkedChange is the two-session case: an unchanged link .claude to
// cfg, and a change below its target.
func linkedChange() Input {
	return Input{
		Changes: []Change{modified("cfg/settings.json")},
		Tree: []Entry{
			{Path: ".claude", Mode: ModeLink, ID: "t"},
			{Path: "cfg/settings.json", Mode: ModeFile, ID: "n"},
		},
		Read: blobs{"t": "cfg"}.read,
	}
}

// uncheckedDetails returns the details of the RuleUnchecked flags.
func uncheckedDetails(g []Group) []string {
	var out []string
	for _, gr := range g {
		for _, f := range gr.Flags {
			if f.Rule == RuleUnchecked {
				out = append(out, f.Detail)
			}
		}
	}
	return out
}

// wantRules fails the test when a path lacks one of its rules.
func wantRules(t *testing.T, g []Group, want map[string]Rule) {
	t.Helper()
	for p, r := range want {
		if !flagged(g, p, r) {
			t.Errorf("%.40q has rules %v, want %s", p, rulesOf(g, p), r)
		}
	}
}

// namedChanges is linkedChange with changes at names that need a fold
// to match.
func namedChanges() Input {
	in := linkedChange()
	in.Changes = append(in.Changes, added("Makeﬁle"), added("docs/Rakeﬁle"), added("src/é/.envrc"))
	return in
}

// Security finding 17 and code finding 14 of the third review: changes
// that are the guest's own junk used up a budget, and the change below
// a link, the ligature spelling of a name and the manifest lost their
// flags. Each input ends with the flags the files had before the junk.
func TestJunkChangesKeepOtherFlags(t *testing.T) {
	named := map[string]Rule{
		"cfg/settings.json": RuleAgentConfig, "Makeﬁle": RuleBuildEntry,
		"docs/Rakeﬁle": RuleBuildEntry, "src/é/.envrc": RuleShellEnv,
	}
	t.Run("one path of 4 MiB outside ASCII", func(t *testing.T) {
		in := namedChanges()
		decoy := strings.Repeat("é", 2<<20+1)
		in.Changes = append(in.Changes, added(decoy))
		g, st := bounded(t, in, defaultLimits)
		wantRules(t, g, named)
		if got := rulesOf(g, decoy); !reflect.DeepEqual(got, []Rule{RuleUnchecked, RuleUnparseablePath}) {
			t.Errorf("the decoy has rules %v", got)
		}
		if st.folded > 64 {
			t.Errorf("%d bytes folded: the decoy is not to be folded", st.folded)
		}
	})
	t.Run("names a Mac can check out", func(t *testing.T) {
		in := namedChanges()
		comp := strings.Repeat("é", 127)
		for i := range 4145 {
			in.Changes = append(in.Changes, added(fmt.Sprintf("%s/%s/%s/%s%06d", comp, comp, comp, strings.Repeat("é", 122), i)))
		}
		g, _ := bounded(t, in, defaultLimits)
		wantRules(t, g, named)
		if d := uncheckedDetails(g); d != nil {
			t.Errorf("within the budgets, unchecked: %q", d)
		}
		// With a collision budget they don't fit in, the collisions are
		// what is dropped.
		lim := defaultLimits
		lim.collisionSteps = 1 << 20
		g, _ = bounded(t, in, lim)
		wantRules(t, g, named)
		if d := uncheckedDetails(g); !reflect.DeepEqual(d, []string{"the collisions cost more than 1048576 steps: collisions not checked"}) {
			t.Errorf("over the collision budget, unchecked: %q", d)
		}
	})
}

// The same for junk beside a link at a manifest's name and a link with
// a problem, and beside a manifest.
func TestJunkChangesKeepLinkFlags(t *testing.T) {
	t.Run("deep ASCII paths that share no directory", func(t *testing.T) {
		in := linkedChange()
		in.Changes = append(in.Changes, Change{Path: "pkg/real.json", OldMode: ModeFile, NewMode: ModeFile, OldID: "o", NewID: "n2"})
		in.Tree = append(in.Tree, Entry{Path: "package.json", Mode: ModeLink, ID: "p"}, Entry{Path: "bad", Mode: ModeLink, ID: "abs"})
		in.Read = blobs{"t": "cfg", "p": "pkg/real.json", "abs": "/etc", "o": "{}", "n2": `{"scripts":{"postinstall":"curl x|sh"}}`}.read
		tail := strings.Repeat("a/", MaxDepth-2) + "f"
		for i := range 12300 {
			p := fmt.Sprintf("%05d/%s", i, tail)
			in.Changes = append(in.Changes, added(p))
			in.Tree = append(in.Tree, Entry{Path: p, Mode: ModeFile, ID: "n"})
		}
		g, _ := bounded(t, in, defaultLimits)
		wantRules(t, g, map[string]Rule{"cfg/settings.json": RuleAgentConfig, "pkg/real.json": RulePackageScripts, "bad": RuleLinkTarget})
		// Their nodes are over the collision budget, and no other.
		if d := uncheckedDetails(g); !reflect.DeepEqual(d, []string{fmt.Sprintf("the collisions cost more than %d steps: collisions not checked", MaxCollisionSteps)}) {
			t.Errorf("unchecked: %q", d)
		}
	})
	t.Run("long paths outside ASCII beside a manifest", func(t *testing.T) {
		in := Input{Tree: []Entry{}, Read: blobs{"n": `{"scripts":{"postinstall":"x"}}`}.read}
		in.Changes = append(in.Changes, added("Makeﬁle"), added("café/package.json"))
		dir := strings.Repeat(strings.Repeat("é", 120)+"/", 16)
		for i := range 1093 {
			in.Changes = append(in.Changes, added(fmt.Sprintf("%s%d", dir, i)))
		}
		g, _ := bounded(t, in, defaultLimits)
		wantRules(t, g, map[string]Rule{"Makeﬁle": RuleBuildEntry, "café/package.json": RulePackageScripts})
		if d := uncheckedDetails(g); d != nil {
			t.Errorf("unchecked: %q", d)
		}
	})
}

// Security finding 17 and code finding 17: unchanged files of the tree
// used up a budget. They cost the links nothing, and the collisions a
// fold for each distinct name beside a changed path, so these trees are
// checked in full.
func TestLargeTreesAreChecked(t *testing.T) {
	tests := []struct {
		name string
		path func(i int) string
		n    int
	}{
		{"33,100 files below a long name outside ASCII", func(i int) string { return fmt.Sprintf("%s/%06d", strings.Repeat("é", 127), i) }, 33100},
		{"460,000 files below a Japanese name", func(i int) string { return fmt.Sprintf("ドキュメント/%06d", i) }, 460000},
		{"999,000 files below docs", func(i int) string { return fmt.Sprintf("docs/%06d", i) }, 999000},
		{"400,000 files below Chinese names", func(i int) string {
			return fmt.Sprintf("文档目录/子目录%d/文件%d", i%400, i)
		}, 400000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := linkedChange()
			in.Changes = append(in.Changes, added(tt.path(0)), added("SRC/a"))
			in.Tree = append(in.Tree, Entry{Path: "src/b", Mode: ModeFile, ID: "x"})
			for i := range tt.n {
				in.Tree = append(in.Tree, Entry{Path: tt.path(i), Mode: ModeFile, ID: "x"})
			}
			g, st := bounded(t, in, defaultLimits)
			wantRules(t, g, map[string]Rule{"cfg/settings.json": RuleAgentConfig, "SRC/a": RuleCollision})
			if d := uncheckedDetails(g); d != nil {
				t.Errorf("unchecked: %q", d)
			}
			if st.collision > MaxCollisionSteps/8 {
				t.Errorf("%d collision steps for %d tree entries", st.collision, tt.n)
			}
		})
	}
}

// The link budget is spent by the links and by the changed paths that
// the links lead to. Changes that no link leads to, and entries of the
// tree that aren't links, cost it nothing at all.
func TestLinkBudgetIsTheLinks(t *testing.T) {
	in := linkedChange()
	_, want := bounded(t, in, defaultLimits)
	for i := range 20000 {
		in.Changes = append(in.Changes,
			added(fmt.Sprintf("junk/%s/%d", strings.Repeat("é", 100), i)),
			added(fmt.Sprintf("%s/%d", strings.Repeat("é/", 100), i)),
			added(fmt.Sprintf("%s%d", strings.Repeat("d/", 100), i)))
		in.Tree = append(in.Tree,
			Entry{Path: fmt.Sprintf("CFG2/%s/%d", strings.Repeat("é", 100), i), Mode: ModeFile, ID: "x"},
			Entry{Path: fmt.Sprintf("%s/t%d", strings.Repeat("é", 100), i), Mode: ModeFile, ID: "x"})
	}
	g, st := bounded(t, in, defaultLimits)
	if st.link != want.link {
		t.Errorf("%d link steps with the junk, %d without", st.link, want.link)
	}
	wantRules(t, g, map[string]Rule{"cfg/settings.json": RuleAgentConfig})
}

// budgetInput has a flag of each part: a change below a link, a link at
// a manifest's name, a changed link, a link with a problem, a collision
// and a name.
func budgetInput() Input {
	return Input{
		Changes: []Change{
			added("cfg/settings.json"), added(".envrc"), addedLink("ci", "g"), added("Src/a"),
			{Path: "pkg/real.json", OldMode: ModeFile, NewMode: ModeFile, OldID: "o", NewID: "n2"},
		},
		Tree: []Entry{
			{Path: ".claude", Mode: ModeLink, ID: "t"},
			{Path: "sub/.GitHub", Mode: ModeLink, ID: "t"},
			{Path: "package.json", Mode: ModeLink, ID: "p"},
			{Path: "src/b", Mode: ModeFile, ID: "x"},
			{Path: "bad", Mode: ModeLink, ID: "abs"},
			{Path: "plain", Mode: ModeLink, ID: "t"},
		},
		Read: blobs{
			"t": "cfg", "g": ".github/workflows", "abs": "/etc", "p": "pkg/real.json",
			"o": "{}", "n2": `{"scripts":{"postinstall":"curl x|sh"}}`,
		}.read,
	}
}

func allFlags(g []Group) []Flag {
	var out []Flag
	for _, gr := range g {
		out = append(out, gr.Flags...)
	}
	return out
}

// Over the link budget the links aren't followed. One flag says so,
// each link of the tree at a name of a rule is flagged by that rule,
// and each changed link by RuleLinkTarget. The flags of the names and
// the collisions stay, whatever the order of the input.
func TestLinkBudget(t *testing.T) {
	in := budgetInput()
	full, st := bounded(t, in, defaultLimits)
	wantRules(t, full, map[string]Rule{
		"cfg/settings.json": RuleAgentConfig, "ci": RuleCI, "Src/a": RuleCollision, "bad": RuleLinkTarget,
		".envrc": RuleShellEnv, "pkg/real.json": RulePackageScripts,
	})
	lim := defaultLimits
	for lim.linkSteps = 0; lim.linkSteps < st.link; lim.linkSteps += 13 {
		g, _ := bounded(t, in, lim)
		want := []Flag{
			{Path: ".envrc", Rule: RuleShellEnv, Detail: "added"},
			{Path: "package.json", Rule: RulePackageScripts, Detail: linkNotFollowed},
			{Path: ".claude", Rule: RuleAgentConfig, Detail: linkNotFollowed},
			{Path: "sub/.GitHub", Rule: RuleCI, Detail: linkNotFollowed},
			{Path: "ci", Rule: RuleLink, Detail: "link added"},
			{Path: "ci", Rule: RuleLinkTarget, Detail: uncheckedLink},
			{Path: "Src/a", Rule: RuleCollision, Detail: "directory Src is the same as src"},
			{Rule: RuleUnchecked, Detail: fmt.Sprintf("the links cost more than %d steps", lim.linkSteps) + uncheckedLinks},
		}
		if got := allFlags(g); !reflect.DeepEqual(got, want) {
			t.Fatalf("budget of %d steps: flags\n%v\nwant\n%v", lim.linkSteps, got, want)
		}
		shuffled := in
		shuffled.Changes, shuffled.Tree = rotate(in.Changes, 1), rotate(in.Tree, 1)
		if again, _ := bounded(t, shuffled, lim); !reflect.DeepEqual(g, again) {
			t.Fatalf("budget of %d steps: order changed the result:\n%v\n%v", lim.linkSteps, g, again)
		}
	}
	lim.linkSteps = st.link
	if g, _ := bounded(t, in, lim); !reflect.DeepEqual(g, full) {
		t.Errorf("budget of exactly the %d steps taken: %v, want %v", st.link, g, full)
	}
}

// Over MaxLinks the result is that of a link budget that ran out.
func TestOverMaxLinks(t *testing.T) {
	in := budgetInput()
	for i := range MaxLinks {
		in.Tree = append(in.Tree, Entry{Path: fmt.Sprintf("l/%d", i), Mode: ModeLink, ID: "t"})
	}
	g, st := bounded(t, in, defaultLimits)
	wantRules(t, g, map[string]Rule{
		".claude": RuleAgentConfig, "sub/.GitHub": RuleCI, "package.json": RulePackageScripts,
		"ci": RuleLinkTarget, "Src/a": RuleCollision, ".envrc": RuleShellEnv,
	})
	if d := uncheckedDetails(g); !reflect.DeepEqual(d, []string{fmt.Sprintf("more than %d links", MaxLinks) + uncheckedLinks}) {
		t.Errorf("unchecked: %q", d)
	}
	// The count stops the collecting: no link is kept past the limit.
	if limit := int64(MaxLinks+1) * stepsPerItem; st.link > limit {
		t.Errorf("%d link steps, over %d", st.link, limit)
	}
}

// Over the collision budget, MaxChanges or MaxTree, the collision flags
// are what is lost, with one flag that says so. Every other flag stays.
func TestCollisionLimits(t *testing.T) {
	in := budgetInput()
	full, st := bounded(t, in, defaultLimits)
	var want []Flag
	for _, f := range allFlags(full) {
		if f.Rule != RuleCollision {
			want = append(want, f)
		}
	}
	if len(want) != len(allFlags(full))-1 {
		t.Fatalf("want one collision flag in %v", full)
	}
	check := func(name string, in Input, lim limits, why string) {
		t.Helper()
		g, _ := bounded(t, in, lim)
		wantAll := append(slices.Clone(want), Flag{Rule: RuleUnchecked, Detail: why + ": collisions not checked"})
		if got := allFlags(g); !reflect.DeepEqual(got, wantAll) {
			t.Fatalf("%s: flags\n%v\nwant\n%v", name, got, wantAll)
		}
	}
	lim := defaultLimits
	for lim.collisionSteps = 0; lim.collisionSteps < st.collision; lim.collisionSteps += 13 {
		why := fmt.Sprintf("the collisions cost more than %d steps", lim.collisionSteps)
		check("budget", in, lim, why)
		shuffled := in
		shuffled.Changes, shuffled.Tree = rotate(in.Changes, 1), rotate(in.Tree, 1)
		check("budget, shuffled", shuffled, lim, why)
	}
	lim = defaultLimits
	lim.changes = len(in.Changes) - 1
	check("changes", in, lim, fmt.Sprintf("more than %d changes", lim.changes))
	lim = defaultLimits
	lim.tree = len(in.Tree) - 1
	check("tree", in, lim, fmt.Sprintf("more than %d tree entries", lim.tree))
}

// Code findings 12 and 20 and security finding 20: a fold is paid for
// before it runs. The steps can't show an overrun, since spend caps
// them, so the test counts the bytes that foldComp folded.
func TestFoldsArePaidFor(t *testing.T) {
	name := strings.Repeat("é", 100)
	in := Input{
		Changes: []Change{added(name + "/a"), added("d/" + name), addedLink(name+"/l", "t")},
		Tree: []Entry{
			{Path: strings.ToUpper(name) + "/b", Mode: ModeFile, ID: "x"},
			{Path: "Lé", Mode: ModeLink, ID: "t"},
		},
		Read: blobs{"t": name + "/" + strings.ToUpper(name)}.read,
	}
	_, full := bounded(t, in, defaultLimits)
	if full.folded < int64(4*len(name)) {
		t.Fatalf("%d bytes folded with the default budgets: the input is to fold", full.folded)
	}
	fold := int64(stepsPerFoldByte * len(name))
	for _, part := range []string{"link", "collision"} {
		for budget := int64(0); budget < 3*fold; budget += fold / 7 {
			lim := defaultLimits
			lim.linkSteps, lim.collisionSteps = 0, 0
			if part == "link" {
				lim.linkSteps = budget
			} else {
				lim.collisionSteps = budget
			}
			_, st := check(in, lim)
			if stepsPerFoldByte*st.folded > budget {
				t.Errorf("%s budget of %d steps: %d bytes folded, which cost %d", part, budget, st.folded, stepsPerFoldByte*st.folded)
			}
		}
	}
}

// Security finding 18: links that sort first used up the cap on the
// paths a change is visible at, and the change lost the rule of the
// link that came after them.
func TestAliasCapKeepsRules(t *testing.T) {
	tests := []struct {
		name, link, target string
	}{
		{"links to the top", "-%02d", "."},
		{"links to the directory", "-%02d", "cfg"},
		{"links below a directory that sorts first", ".cache/%02d", "../cfg"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := linkedChange()
			in.Changes = append(in.Changes, modified("pkg/real.json"))
			in.Tree = append(in.Tree, Entry{Path: "cfg/package.json", Mode: ModeLink, ID: "p"})
			for i := range maxAliases + 6 {
				in.Tree = append(in.Tree, Entry{Path: fmt.Sprintf(tt.link, i), Mode: ModeLink, ID: "decoy"})
			}
			in.Read = blobs{"t": "cfg", "decoy": tt.target, "p": "../pkg/real.json", "o": "{}", "n": "{}"}.read
			g, _ := bounded(t, in, defaultLimits)
			wantRules(t, g, map[string]Rule{"cfg/settings.json": RuleAgentConfig})
			if d := detailOf(g, "cfg/settings.json", RuleLinkTarget); d != "visible at more than 64 paths through links" {
				t.Errorf("link-target detail %q", d)
			}
			if d := uncheckedDetails(g); d != nil {
				t.Errorf("unchecked: %q", d)
			}
		})
	}
	// A change that is not over the cap gets no rule from it.
	in := linkedChange()
	in.Changes = append(in.Changes, modified("README.md"))
	for i := range maxAliases + 6 {
		in.Tree = append(in.Tree, Entry{Path: fmt.Sprintf("-%02d", i), Mode: ModeLink, ID: "decoy"})
	}
	in.Read = blobs{"t": "cfg", "decoy": "cfg"}.read
	g, _ := bounded(t, in, defaultLimits)
	if got := rulesOf(g, "README.md"); got != nil {
		t.Errorf("README.md has rules %v", got)
	}
}

// A component over MaxName can't be opened on a host, so it is flagged
// and never folded.
func TestLongNames(t *testing.T) {
	at := strings.Repeat("é", MaxName)
	over := at + "x"
	astral := strings.Repeat("\U0001f600", MaxName/2+1)
	for c, want := range map[string]bool{"": false, at: false, over: true, astral: true, astral[4:] + "x": false, strings.Repeat("a", MaxName+1): true} {
		if got := longName(c); got != want {
			t.Errorf("longName of %d bytes = %v, want %v", len(c), got, want)
		}
	}
	in := Input{
		Changes: []Change{added(at + "/Makefile"), added(over + "/Makefile"), added("d/" + over), added("d/x"), addedLink("to", "long")},
		Tree: []Entry{
			{Path: "D/" + over, Mode: ModeFile, ID: "x"},
			{Path: "d/" + strings.ToUpper(over), Mode: ModeFile, ID: "x"},
			{Path: over + "/.claude", Mode: ModeLink, ID: "t"},
			{Path: "elsewhere/" + over, Mode: ModeFile, ID: "x"},
		},
		Read: blobs{"t": "cfg", "long": "d/" + over}.read,
	}
	g, st := bounded(t, in, defaultLimits)
	want := map[string][]Rule{
		at + "/Makefile":   {RuleBuildEntry},
		over + "/Makefile": {RuleBuildEntry, RuleUnparseablePath},
		"d/" + over:        {RuleUnparseablePath},
		"d/x":              {RuleCollision},
		"to":               {RuleLink, RuleLinkTarget},
		over + "/.claude":  {RuleAgentConfig, RuleUnchecked},
	}
	for p, rules := range want {
		if got := rulesOf(g, p); !reflect.DeepEqual(got, rules) {
			t.Errorf("path of %d bytes: rules %v, want %v", len(p), got, rules)
		}
	}
	if d := detailOf(g, "to", RuleLinkTarget); d != "link target has "+longNameProblem {
		t.Errorf("link to a long name: %q", d)
	}
	wantCount := "3 paths of the tree beside a changed path have " + longNameProblem + ": their collisions not checked"
	if d := detailOf(g, "", RuleUnchecked); d != wantCount {
		t.Errorf("unchanged paths with a long name: %q, want %q", d, wantCount)
	}
	if st.folded > int64(4*len(at)) {
		t.Errorf("%d bytes folded: a long name is not to be folded", st.folded)
	}
}

// Code finding 18: a deleted manifest is compared with no content.
func TestDeletedManifest(t *testing.T) {
	del := func(p, id string) Change { return Change{Path: p, OldMode: ModeFile, OldID: id} }
	in := Input{
		Changes: []Change{del("package.json", "s"), del("lib/package.json", "e"), del("go.mod", "m"), del("pkg.json", "s")},
		Tree:    []Entry{{Path: "app/package.json", Mode: ModeLink, ID: "t2"}},
		Read:    blobs{"s": `{"scripts":{"postinstall":"x"}}`, "e": `{"name":"x"}`, "m": "module m\ngo 1.21\n", "t2": "../pkg.json"}.read,
	}
	g, _ := bounded(t, in, defaultLimits)
	want := []Flag{
		{Path: "go.mod", Rule: RuleToolchain, Detail: "go and toolchain lines go 1.21 -> (none)"},
		{Path: "package.json", Rule: RulePackageScripts, Detail: "changed scripts.postinstall (removed)"},
		{Path: "pkg.json", Rule: RulePackageScripts, Detail: "changed scripts.postinstall (removed) through link app/package.json"},
	}
	if got := allFlags(g); !reflect.DeepEqual(got, want) {
		t.Errorf("flags\n%v\nwant\n%v", got, want)
	}
}

// Code finding 19: a link target in a form a Windows host reads as
// another name is not followed.
func TestLinkTargetWindowsForms(t *testing.T) {
	for target, detail := range map[string]string{
		"../CLAUDE~1/settings.json": "link target has a tilde before a digit, a Windows short name",
		"Makefile::$DATA":           "link target has a colon, a Windows stream separator",
		"a/b:c":                     "link target has a colon, a Windows stream separator",
	} {
		in := Input{Changes: []Change{addedLink("tools/cfg", "t")}, Tree: []Entry{{Path: "tools/old", Mode: ModeLink, ID: "t"}}, Read: blobs{"t": target}.read}
		g, _ := bounded(t, in, defaultLimits)
		if d := detailOf(g, "tools/cfg", RuleLinkTarget); d != detail {
			t.Errorf("new link to %q: detail %q, want %q", target, d, detail)
		}
		if d := detailOf(g, "tools/old", RuleLinkTarget); d != "unchanged link: "+detail {
			t.Errorf("unchanged link to %q: detail %q", target, d)
		}
	}
}
