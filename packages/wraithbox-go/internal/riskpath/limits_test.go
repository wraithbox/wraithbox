package riskpath

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The tests in this file hold the flagger to the bounds of
// S08-09-risky-changes, "Limits", on the inputs the second reviews of
// #966 used against it. They count steps and bytes of output, never
// time, so they give the same result on any machine.

// flagsPerChange is the most flags one change gets: each rule at most
// three times (its own name, a link's name, a link's target) and
// sixteen flags that aren't one per rule.
var flagsPerChange = 3*len(Rules) + 16

// flagsPerInput is the most flags with no path.
const flagsPerInput = 4

// bounded checks in with the limits lim and fails the test when the
// steps or the output are over what "Limits" states. It returns the
// groups and the steps.
func bounded(t *testing.T, in Input, lim limits) ([]Group, steps) {
	t.Helper()
	g, st := check(in, lim)
	if msg := overBounds(in, lim, g, st); msg != "" {
		t.Fatal(msg)
	}
	return g, st
}

// overBounds returns which bound of "Limits" a result is over, or "".
func overBounds(in Input, lim limits, g []Group, st steps) string {
	links, pathBytes := 0, int64(0)
	for _, ch := range in.Changes {
		pathBytes += 8*int64(len(ch.Path)) + 66
		if ch.NewMode == ModeLink {
			links++
		}
	}
	for _, e := range in.Tree {
		if e.Mode == ModeLink {
			links++
		}
	}
	flags := 0
	for _, gr := range g {
		for _, f := range gr.Flags {
			flags++
			if len(f.Detail) > MaxDetail {
				return fmt.Sprintf("detail of %d bytes, over %d: %q", len(f.Detail), MaxDetail, f.Detail)
			}
		}
	}
	switch {
	case flags > flagsPerChange*len(in.Changes)+links+flagsPerInput:
		return fmt.Sprintf("%d flags for %d changes and %d links", flags, len(in.Changes), links)
	case st.own > lim.foldSteps+pathBytes:
		return fmt.Sprintf("%d steps on the changes alone, over %d", st.own, lim.foldSteps+pathBytes)
	case st.tree > lim.treeSteps:
		return fmt.Sprintf("%d tree steps, over %d", st.tree, lim.treeSteps)
	case st.manifest > lim.manifestSteps+2*(MaxManifest+stepsPerName):
		return fmt.Sprintf("%d manifest steps, over %d by more than two blobs", st.manifest, lim.manifestSteps)
	}
	return ""
}

// caseVariants returns n spellings of one name that differ in case.
func caseVariants(name string, n int) []string {
	out := make([]string, n)
	for i := range out {
		b := []byte(name)
		for j := range b {
			if i>>j&1 == 1 {
				b[j] -= 'a' - 'A'
			}
		}
		out[i] = string(b)
	}
	return out
}

// Code finding 8 of the second review: links that share a key and
// have a problem gave each changed link below them one flag for each
// of them.
func TestSameKeyProblemLinks(t *testing.T) {
	const n = 4000
	in := Input{Tree: []Entry{}, Read: func(id string, _ int) ([]byte, error) { return []byte(id), nil }}
	names := caseVariants("aaaaaaaaaaaa", n)
	for _, name := range names {
		in.Tree = append(in.Tree, Entry{Path: name, Mode: ModeLink, ID: "/etc"})
	}
	for i := range n {
		in.Changes = append(in.Changes, addedLink(fmt.Sprintf("c/%d", i), "../aaaaaaaaaaaa/x"))
	}
	g, st := bounded(t, in, defaultLimits)
	var got []Flag
	for _, gr := range g {
		for _, f := range gr.Flags {
			if f.Path == "c/0" {
				got = append(got, f)
			}
		}
	}
	want := []Flag{{Path: "c/0", Rule: RuleLinkTarget, Detail: "target is reached through link " + slices.Min(names) + ": link target is absolute"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("flags of c/0: %v, want %v", got, want)
	}
	// Each link and each change costs a fixed number of steps for its
	// short path: none of them pays for the others.
	if limit := int64(2*n) * 2048; st.tree > limit {
		t.Errorf("%d tree steps for %d links and %d changes, over %d", st.tree, n, n, limit)
	}
}

// Code finding 9 and the reviewer's probe: links that share a key and a
// target are followed as one.
func TestSameKeyLinks(t *testing.T) {
	const links, changes = 8000, 20000
	in := Input{Read: blobs{"t": "d", "n": "x"}.read}
	for _, name := range caseVariants("aaaaaaaaaaaaa", links) {
		in.Tree = append(in.Tree, Entry{Path: name, Mode: ModeLink, ID: "t"})
	}
	in.Tree = append(in.Tree, Entry{Path: ".claude", Mode: ModeLink, ID: "t"})
	for i := range changes {
		in.Changes = append(in.Changes, added(fmt.Sprintf("d/x/y/z/%d", i)))
	}
	in.Changes = append(in.Changes, added("d/settings.json"))
	g, st := bounded(t, in, defaultLimits)
	if d := detailOf(g, "d/settings.json", RuleAgentConfig); d != "added through link .claude" {
		t.Errorf("d/settings.json: detail %q (%d groups)", d, len(g))
	}
	if limit := int64(links+changes) * 2048; st.tree > limit {
		t.Errorf("%d tree steps for %d links and %d changes, over %d", st.tree, links, changes, limit)
	}
}

// Code finding 10: a link that is a change and a tree entry is one
// link.
func TestLinkCountsOnce(t *testing.T) {
	lim := defaultLimits
	lim.links = 3
	in := Input{Read: blobs{"t": "docs"}.read}
	for i := range lim.links {
		p := fmt.Sprintf("l%d", i)
		in.Changes = append(in.Changes, addedLink(p, "t"))
		in.Tree = append(in.Tree, Entry{Path: p, Mode: ModeLink, ID: "t"})
	}
	if g, _ := bounded(t, in, lim); len(g) != 0 {
		t.Errorf("%d links, each a change and a tree entry, with a limit of %d: %v", lim.links, lim.links, g)
	}
	in.Tree = append(in.Tree, Entry{Path: "one-more", Mode: ModeLink, ID: "t"})
	g, _ := bounded(t, in, lim)
	if d := detailOf(g, "", RuleUnchecked); d != "4 links, over the limit of 3"+uncheckedTree {
		t.Errorf("one more link: %v", g)
	}
}

// Security finding 13, first shape: a link deep in the tree to the top
// of it makes every file beside it visible at ever longer paths.
func TestAncestorLink(t *testing.T) {
	for _, comp := range []string{"a", strings.Repeat("b", 30)} {
		dir := strings.Repeat(comp+"/", MaxDepth-2)
		in := Input{
			Tree: []Entry{{Path: dir + "L", Mode: ModeLink, ID: "t"}},
			Read: blobs{"t": strings.Repeat("../", MaxDepth-2)}.read,
		}
		const n = 50
		for i := range n {
			in.Changes = append(in.Changes, added(fmt.Sprintf("%sf%d", dir, i)))
		}
		g, st := bounded(t, in, defaultLimits)
		// The alias of dir/f0 is dir/L/dir/f0, which is over MaxDepth.
		want := "visible at a path over the path limits through link " + clip(dir+"L", maxVia)
		if d := detailOf(g, dir+"f0", RuleLinkTarget); d != want {
			t.Errorf("%d-byte components: detail %q, want %q", len(comp), d, want)
		}
		// A change walks its own path a fixed number of times and builds
		// no alias.
		if limit := int64(n) * int64(8*len(dir)+4*MaxDepth*stepsPerName); st.tree > limit {
			t.Errorf("%d-byte components: %d tree steps for %d changes, over %d", len(comp), st.tree, n, limit)
		}
	}
}

// A link to its own directory, where the aliases stay within the path
// limits, stops at maxAliases of them.
func TestAncestorLinkAliases(t *testing.T) {
	in := Input{
		Changes: []Change{added("d/f")},
		Tree:    []Entry{{Path: "d/loop", Mode: ModeLink, ID: "t"}},
		Read:    blobs{"t": "."}.read,
	}
	g, st := bounded(t, in, defaultLimits)
	if !flagged(g, "d/f", RuleLinkTarget) {
		t.Errorf("not flagged: %v", g)
	}
	// 65 keys, the longest of 65 components of at most 5 bytes.
	if limit := int64(65 * 65 * (2*stepsPerName + 16)); st.tree > limit {
		t.Errorf("%d tree steps, over %d", st.tree, limit)
	}
}

// Security finding 13, second shape: a link whose target passes
// through the link itself.
func TestTargetThroughItself(t *testing.T) {
	tests := []struct {
		reps   int
		detail string
	}{
		{60, "target leads to a path over the path limits through link d0/a"},
		{500, "link target is over the path limits"},
		{2000, "link target is over the path limits"},
	}
	for _, tt := range tests {
		target := "a/" + strings.Repeat("x/", tt.reps)
		in := Input{Tree: []Entry{}, Read: blobs{"t": target}.read}
		const n = 20
		for i := range n {
			in.Changes = append(in.Changes, addedLink(fmt.Sprintf("d%d/a", i), "t"))
		}
		g, st := bounded(t, in, defaultLimits)
		if d := detailOf(g, "d0/a", RuleLinkTarget); d != tt.detail {
			t.Errorf("%d components: detail %q, want %q", tt.reps, d, tt.detail)
		}
		// Each link reads its target a fixed number of times.
		if limit := int64(n) * int64(64*len(target)+16384); st.tree > limit {
			t.Errorf("%d components: %d tree steps for %d links, over %d", tt.reps, st.tree, n, limit)
		}
	}
}

// Security finding 13, third shape: deep paths outside ASCII, which
// cost the most to fold. Within MaxFoldSteps they are matched, and over
// it each one is flagged and none is folded.
func TestDeepPathsOutsideASCII(t *testing.T) {
	dir := strings.Repeat(strings.Repeat("\u00e9", 15)+"/", MaxDepth-1)
	deep := func(n int) Input {
		in := Input{Tree: []Entry{}}
		for i := range n {
			in.Changes = append(in.Changes, added(fmt.Sprintf("%sMake\ufb01le%d", dir, i)))
		}
		in.Changes = append(in.Changes, added(dir+"Make\ufb01le"), added("b/Makefile"))
		return in
	}
	in := deep(20)
	g, st := bounded(t, in, defaultLimits)
	if !flagged(g, dir+"Make\ufb01le", RuleBuildEntry) || flagged(g, dir+"Make\ufb01le", RuleUnchecked) {
		t.Errorf("within the budget: rules %v", rulesOf(g, dir+"Make\ufb01le"))
	}
	if st.own > MaxFoldSteps {
		t.Errorf("%d steps on %d changes, over %d", st.own, len(in.Changes), MaxFoldSteps)
	}

	n := MaxFoldSteps/(stepsPerFoldByte*(len(dir)-MaxDepth+1)) + 1
	in = deep(n)
	g, st = bounded(t, in, defaultLimits)
	for _, p := range []string{in.Changes[0].Path, dir + "Make\ufb01le"} {
		if got := rulesOf(g, p); !reflect.DeepEqual(got, []Rule{RuleUnchecked}) {
			t.Errorf("over the budget: rules %v, want %s", got, RuleUnchecked)
		}
	}
	if !flagged(g, "b/Makefile", RuleBuildEntry) {
		t.Errorf("over the budget, the ASCII path b/Makefile has rules %v", rulesOf(g, "b/Makefile"))
	}
	if d := detailOf(g, "", RuleUnchecked); !strings.HasSuffix(d, uncheckedTree) {
		t.Errorf("over the budget, the tree part is not flagged as dropped: %q", d)
	}
	// Nothing was folded: the steps are the bytes of the paths.
	var bytes int64
	for _, ch := range in.Changes {
		bytes += int64(len(ch.Path))
	}
	if limit := 2*bytes + int64(len(in.Changes))*2*stepsPerItem; st.own > limit {
		t.Errorf("over the budget: %d steps on %d bytes of paths, over %d", st.own, bytes, limit)
	}
}

// Security finding 14, first shape: many package.json files with one
// blob, whose one script name fills it.
func TestSharedManifest(t *testing.T) {
	big := `{"scripts":{"` + strings.Repeat("s", MaxManifest-40) + `":"x"}}`
	reads := 0
	in := Input{Tree: []Entry{}, Read: func(string, int) ([]byte, error) {
		reads++
		return []byte(big), nil
	}}
	const n = 200
	for i := range n {
		in.Changes = append(in.Changes, added(fmt.Sprintf("d%d/package.json", i)))
	}
	g, st := bounded(t, in, defaultLimits)
	if reads != 1 || st.manifest > int64(len(big))+stepsPerName {
		t.Errorf("%d reads and %d steps for %d changes with one blob", reads, st.manifest, n)
	}
	d := detailOf(g, "d0/package.json", RulePackageScripts)
	if !strings.HasPrefix(d, "changed scripts.sss") || !strings.HasSuffix(d, " more bytes)") {
		t.Errorf("detail %q", d)
	}
	if len(g) != 1 || len(g[0].Flags) != n {
		t.Errorf("%d groups, want %d flags of one rule", len(g), n)
	}
}

// Over the manifest budget no manifest is compared, each is flagged,
// and the order of the changes doesn't decide which.
func TestManifestBudget(t *testing.T) {
	lim := defaultLimits
	lim.manifestSteps = 100
	b := blobs{}
	in := Input{Tree: []Entry{}, Read: b.read}
	for i := range 6 {
		id := fmt.Sprint("n", i)
		b[id] = `{"scripts":{"a":"` + strings.Repeat("x", 30) + `"}}`
		in.Changes = append(in.Changes, Change{Path: fmt.Sprintf("d%d/package.json", i), NewMode: ModeFile, NewID: id})
	}
	g, _ := bounded(t, in, lim)
	for _, ch := range in.Changes {
		if d := detailOf(g, ch.Path, RulePackageScripts); d != "content not compared" {
			t.Errorf("%s: detail %q", ch.Path, d)
		}
	}
	if d := detailOf(g, "", RuleUnchecked); d != "manifests cost more than 100 steps: content not compared" {
		t.Errorf("input flag %q", d)
	}
	in.Changes = rotate(in.Changes, 3)
	if again, _ := bounded(t, in, lim); !reflect.DeepEqual(g, again) {
		t.Errorf("order changed the result:\n%v\n%v", g, again)
	}
	lim.manifestSteps = 6 * 100
	if g, _ := bounded(t, in, lim); detailOf(g, "d0/package.json", RulePackageScripts) != "changed scripts.a" {
		t.Errorf("within the budget: %v", g)
	}
}

// Security finding 14, second shape: many spellings in one long
// directory. The detail names the other spellings and not the
// directory.
func TestCollisionInLongDirectory(t *testing.T) {
	dir := ""
	for len(dir) < MaxPath-200 {
		dir += strings.Repeat("d", 30) + "/"
	}
	in := Input{Tree: []Entry{}}
	for i := range 100 {
		for _, name := range caseVariants("aaaa", 9) {
			in.Changes = append(in.Changes, added(fmt.Sprintf("%s%s%d", dir, name, i)))
		}
	}
	g, _ := bounded(t, in, defaultLimits)
	if len(g) != 1 || g[0].Rule != RuleCollision || len(g[0].Flags) != len(in.Changes) {
		t.Fatalf("want one collision flag for each of %d changes: %d groups", len(in.Changes), len(g))
	}
	want := "same file as AAAa0, AAaa0, AaAa0, Aaaa0, aAAa0, aAaa0, aaAa0, aaaA0"
	if d := detailOf(g, dir+"aaaa0", RuleCollision); d != want {
		t.Errorf("detail %q, want %q", d, want)
	}
}

// Many spellings of one name don't make every detail list all of them.
func TestCollisionDetailCap(t *testing.T) {
	in := Input{Tree: []Entry{}}
	for _, name := range caseVariants("readme", 20) {
		in.Changes = append(in.Changes, added("d/"+name))
	}
	g, _ := bounded(t, in, defaultLimits)
	d := detailOf(g, "d/readme", RuleCollision)
	if !strings.HasSuffix(d, " and 11 more") || strings.Count(d, ", ") != maxCollisionNames-1 || strings.Contains(d, "d/") {
		t.Errorf("detail %q", d)
	}
	long := strings.Repeat("N", 200)
	in = Input{Changes: []Change{added(long), added(strings.ToLower(long))}, Tree: []Entry{}}
	g, _ = bounded(t, in, defaultLimits)
	if d := detailOf(g, long, RuleCollision); !strings.HasPrefix(d, "same file as nnnn") || !strings.HasSuffix(d, "(168 more bytes)") {
		t.Errorf("long name: detail %q", d)
	}
}

// Security finding 15: over a count limit, the tree part is dropped
// and each change is still flagged by its own name.
func TestOverCountLimitNamesFiles(t *testing.T) {
	named := []Change{added(".envrc"), added("Makefile"), addedLink("ci", "t")}
	manyLinks := Input{Changes: named, Read: blobs{"t": "x"}.read}
	for i := range MaxLinks + 1 {
		manyLinks.Tree = append(manyLinks.Tree, Entry{Path: fmt.Sprintf("l/%d", i), Mode: ModeLink, ID: "t"})
	}
	manyChanges := Input{Changes: named, Tree: []Entry{}, Read: blobs{"t": "x"}.read}
	for i := range MaxChanges + 1 {
		manyChanges.Changes = append(manyChanges.Changes, added(fmt.Sprint("f", i)))
	}
	bigTree := Input{Changes: named, Tree: make([]Entry, MaxTree+1), Read: blobs{"t": "x"}.read}
	tests := []struct {
		name string
		in   Input
		why  string
	}{
		{"links", manyLinks, fmt.Sprintf("%d links, over the limit of %d", MaxLinks+2, MaxLinks)},
		{"changes", manyChanges, fmt.Sprintf("%d changes, over the limit of %d", MaxChanges+4, MaxChanges)},
		{"tree", bigTree, fmt.Sprintf("%d tree entries, over the limit of %d", MaxTree+1, MaxTree)},
	}
	for _, tt := range tests {
		g, _ := bounded(t, tt.in, defaultLimits)
		var got []Flag
		for _, gr := range g {
			got = append(got, gr.Flags...)
		}
		want := []Flag{
			{Path: ".envrc", Rule: RuleShellEnv, Detail: "added"},
			{Path: "Makefile", Rule: RuleBuildEntry, Detail: "added"},
			{Path: "ci", Rule: RuleLinkTarget, Detail: uncheckedLink},
			{Rule: RuleUnchecked, Detail: tt.why + uncheckedTree},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: flags %v, want %v", tt.name, got, want)
		}
	}
}

// A changed path over a path limit is flagged by its name, and left out
// of the tree part. A link of the tree over one is flagged and not
// followed. Any other path of the tree needs no limit: it gets no flag
// and still collides.
func TestPathLimits(t *testing.T) {
	long := strings.Repeat("a", MaxPath) + "/Makefile"
	deep := strings.Repeat("a/", MaxDepth) + ".claude/settings.json"
	ok := strings.Repeat("a/", MaxDepth-1) + "Makefile"
	link := strings.Repeat("a/", MaxDepth) + ".claude"
	in := Input{
		Changes: []Change{added(long), added(deep), added(ok), added("cfg/settings.json"), added("src/x")},
		Tree: []Entry{
			{Path: link, Mode: ModeLink, ID: "t"},
			{Path: "SRC/" + strings.Repeat("b/", 2*MaxDepth) + strings.Repeat("c", 2*MaxPath), Mode: ModeFile, ID: "x"},
		},
		Read: blobs{"t": strings.Repeat("../", MaxDepth) + "cfg"}.read,
	}
	g, _ := bounded(t, in, defaultLimits)
	want := map[string][]Rule{
		long: {RuleBuildEntry, RuleUnchecked},
		deep: {RuleAgentConfig, RuleUnchecked},
		ok:   {RuleBuildEntry},
		link: {RuleUnchecked},
		// The link over the limit is not followed, so nothing shows
		// that this file is visible below a .claude.
		"cfg/settings.json": nil,
		"src/x":             {RuleCollision},
	}
	for p, rules := range want {
		if got := rulesOf(g, p); !reflect.DeepEqual(got, rules) {
			t.Errorf("path of %d bytes, %d components: rules %v, want %v", len(p), strings.Count(p, "/")+1, got, rules)
		}
	}
	if d := detailOf(g, link, RuleUnchecked); d != fmt.Sprintf("path has more than %d components: link not followed", MaxDepth) {
		t.Errorf("link over the limit: detail %q", d)
	}
	if d := detailOf(g, "src/x", RuleCollision); d != "directory src is the same as SRC" {
		t.Errorf("collision with a long tree path: detail %q", d)
	}
	flags := 0
	for _, gr := range g {
		flags += len(gr.Flags)
	}
	if flags != 7 {
		t.Errorf("%d flags, want 7: %v", flags, g)
	}
}

// Over the tree budget the tree part is dropped as a whole, whatever
// the order of the input, and the changes keep the flags of their own
// names.
func TestTreeBudget(t *testing.T) {
	in := Input{
		Changes: []Change{added("cfg/settings.json"), added(".envrc"), addedLink("ci", "g"), added("Src/a")},
		Tree: []Entry{
			{Path: ".claude", Mode: ModeLink, ID: "t"},
			{Path: "src/b", Mode: ModeFile, ID: "x"},
			{Path: "bad", Mode: ModeLink, ID: "abs"},
		},
		Read: blobs{"t": "cfg", "g": ".github/workflows", "abs": "/etc"}.read,
	}
	full, st := bounded(t, in, defaultLimits)
	for p, r := range map[string]Rule{"cfg/settings.json": RuleAgentConfig, "ci": RuleCI, "Src/a": RuleCollision, "bad": RuleLinkTarget, ".envrc": RuleShellEnv} {
		if !flagged(full, p, r) {
			t.Fatalf("with the default budget, %s has rules %v, want %s", p, rulesOf(full, p), r)
		}
	}
	lim := defaultLimits
	why := ""
	for lim.treeSteps = 0; lim.treeSteps < st.tree; lim.treeSteps += 7 {
		g, _ := bounded(t, in, lim)
		var got []Flag
		for _, gr := range g {
			got = append(got, gr.Flags...)
		}
		why = fmt.Sprintf("the tree and its links cost more than %d steps", lim.treeSteps)
		want := []Flag{
			{Path: ".envrc", Rule: RuleShellEnv, Detail: "added"},
			{Path: "ci", Rule: RuleLinkTarget, Detail: uncheckedLink},
			{Rule: RuleUnchecked, Detail: why + uncheckedTree},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("budget of %d steps: flags %v, want %v", lim.treeSteps, got, want)
		}
		shuffled := in
		shuffled.Changes, shuffled.Tree = rotate(in.Changes, 1), rotate(in.Tree, 1)
		if again, _ := bounded(t, shuffled, lim); !reflect.DeepEqual(g, again) {
			t.Fatalf("budget of %d steps: order changed the result:\n%v\n%v", lim.treeSteps, g, again)
		}
	}
	lim.treeSteps = st.tree
	if g, _ := bounded(t, in, lim); !reflect.DeepEqual(g, full) {
		t.Errorf("budget of exactly the %d steps taken: %v, want %v", st.tree, g, full)
	}
}

// A problem on the way to a changed link's target is flagged for the
// first links, and the rest are counted.
func TestProblemLinksOnTheWay(t *testing.T) {
	in := Input{Changes: []Change{addedLink("x", "t")}, Tree: []Entry{}, Read: func(id string, _ int) ([]byte, error) { return []byte(id), nil }}
	for _, problem := range []string{"/abs", "a/../b", "C:/x", "../up", "bad\xff", ". /x"} {
		in.Tree = append(in.Tree, Entry{Path: "d", Mode: ModeLink, ID: problem})
	}
	in.Read = func(id string, _ int) ([]byte, error) {
		if id == "t" {
			return []byte("d/f"), nil
		}
		return []byte(id), nil
	}
	g, _ := bounded(t, in, defaultLimits)
	var got []string
	for _, gr := range g {
		for _, f := range gr.Flags {
			if f.Path == "x" {
				got = append(got, f.Detail)
			}
		}
	}
	want := []string{
		"target is reached through 3 more links with a problem",
		"target is reached through link d: link target climbs after it descends",
		"target is reached through link d: link target has a Windows drive or separator",
		"target is reached through link d: link target has a component of only dots and spaces",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("flags of x:\n%q\nwant\n%q", got, want)
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		s    string
		n    int
		want string
	}{
		{"short", 64, "short"},
		{strings.Repeat("a", 64), 64, strings.Repeat("a", 64)},
		{strings.Repeat("a", 65), 64, strings.Repeat("a", 32) + " ... (33 more bytes)"},
		// The cut is before the code point that byte 32 is inside.
		{strings.Repeat("a", 31) + strings.Repeat("\u00e9", 40), 64, strings.Repeat("a", 31) + " ... (80 more bytes)"},
		{strings.Repeat("\xbf", 100), 64, strings.Repeat("\xbf", 29) + " ... (71 more bytes)"},
	}
	for _, tt := range tests {
		got := clip(tt.s, tt.n)
		if got != tt.want || len(got) > tt.n {
			t.Errorf("clip(%q, %d) = %q, want %q", tt.s, tt.n, got, tt.want)
		}
	}
	// Every guest string that a detail holds is cut.
	long := strings.Repeat("\u00e9", 1500)
	in := Input{
		Changes: []Change{
			addedLink(long+"/.claude", "t"), added("cfg/package.json"), added("cfg/" + long),
			{Path: "sub", NewMode: ModeGitlink, NewID: long},
			addedLink("to", "to-long"),
			{Path: "go.mod", OldMode: ModeFile, NewMode: ModeFile, OldID: "old-mod", NewID: "new-mod"},
		},
		Tree: []Entry{{Path: "cfg/" + strings.ToUpper(long), Mode: ModeFile, ID: "x"}, {Path: long + "/package.json", Mode: ModeLink, ID: "p"}},
		Read: blobs{
			"t": "../cfg", "p": "../cfg/package.json", "n": `{"scripts":{"` + long + `":"x","b":"y"},"bin":"z"}`,
			"to-long": long + "/Makefile", "old-mod": "go 1." + long, "new-mod": "toolchain " + long,
		}.read,
	}
	g, _ := bounded(t, in, defaultLimits)
	for p, r := range map[string]Rule{
		"cfg/package.json": RulePackageScripts, "cfg/" + long: RuleCollision, "sub": RuleSubmodule,
		"to": RuleBuildEntry, "go.mod": RuleToolchain,
	} {
		if d := detailOf(g, p, r); !strings.Contains(d, " more bytes)") {
			t.Errorf("%s detail of %.20q isn't cut: %q", r, p, d)
		}
	}
	if d := detailOf(g, "cfg/package.json", RulePackageScripts); !strings.HasPrefix(d, "changed bin, scripts.b, scripts.") {
		t.Errorf("package.json detail %q", d)
	}
}

// keyComp's short way for ASCII gives what the full fold gives, and a
// key has the components of its path.
func TestKeyOfASCII(t *testing.T) {
	for _, c := range []string{"", "a", "Makefile", "MAKEFILE.", "a b ", "...", " ", "K", "x\x00y", "~1", "A.B. ."} {
		if got, _ := keyComp(c); got != foldComp(c) {
			t.Errorf("keyComp(%q) = %q, the full fold gives %q", c, got, foldComp(c))
		}
	}
	for _, p := range []string{"", "a/b", "A/b", "a./b", "a/b.", "a/ /b", "/", "a//b", "\u00e9/A./b", "x/\ufb01/.."} {
		k, cost := key(p)
		var want []string
		for c := range strings.SplitSeq(p, "/") {
			want = append(want, foldComp(c))
		}
		if k != strings.Join(want, "/") {
			t.Errorf("key(%q) = %q, want %q", p, k, strings.Join(want, "/"))
		}
		if cost <= int64(len(p)) || cost > foldCost(p)+2*int64(len(p))+1 {
			t.Errorf("key(%q) costs %d steps, fold cost %d", p, cost, foldCost(p))
		}
	}
}
