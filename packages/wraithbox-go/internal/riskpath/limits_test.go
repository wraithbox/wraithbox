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
// four times (its own name, a link's name, a link's target, and the
// links of the tree that are at a name of the rule when the change is
// visible at too many paths) and sixteen flags that aren't one per
// rule.
var flagsPerChange = 4*len(Rules) + 16

// flagsPerLink is the most flags a link of the tree gets: one, or one
// for each rule and one more when it isn't followed.
var flagsPerLink = len(Rules) + 1

// flagsPerInput is the most flags with no path.
const flagsPerInput = 6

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
	links := 0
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
	case flags > flagsPerChange*len(in.Changes)+flagsPerLink*links+flagsPerInput:
		return fmt.Sprintf("%d flags for %d changes and %d links", flags, len(in.Changes), links)
	case stepsPerFoldByte*st.folded > st.link+st.collision:
		// budget.spend caps the steps at the budget, so they can't show an
		// overrun. The bytes folded can: each is counted where it is
		// folded, and has to be paid for before.
		return fmt.Sprintf("%d bytes folded for %d link steps and %d collision steps", st.folded, st.link, st.collision)
	case stepsPerName*st.walked > st.belowPaid:
		// The same for the kids and links that the walk below a changed
		// link looked at, against the steps that walk paid (code finding
		// F23 of #966).
		return fmt.Sprintf("%d kids and links walked for %d steps paid below changed links", st.walked, st.belowPaid)
	case st.manifest > lim.manifestSteps+2*(MaxManifest+stepsPerRead):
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
	want := []Flag{{Path: "c/0", Rule: RuleLink, Detail: "link added"}, {Path: "c/0", Rule: RuleLinkTarget, Detail: "target is reached through link " + slices.Min(names) + ": link target is absolute"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("flags of c/0: %v, want %v", got, want)
	}
	// Each link and each change costs a fixed number of steps for its
	// short path: none of them pays for the others.
	if limit := int64(2*n) * 2048; st.link > limit {
		t.Errorf("%d link steps for %d links and %d changes, over %d", st.link, n, n, limit)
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
	if limit := int64(links+changes) * 2048; st.link > limit {
		t.Errorf("%d link steps for %d links and %d changes, over %d", st.link, links, changes, limit)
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
	var want []Flag
	for i := range lim.links {
		want = append(want, Flag{Path: fmt.Sprintf("l%d", i), Rule: RuleLink, Detail: "link added"})
	}
	if g, _ := bounded(t, in, lim); !reflect.DeepEqual(allFlags(g), want) {
		t.Errorf("%d links, each a change and a tree entry, with a limit of %d: %v, want only %v", lim.links, lim.links, g, want)
	}
	in.Tree = append(in.Tree, Entry{Path: "one-more", Mode: ModeLink, ID: "t"})
	g, _ := bounded(t, in, lim)
	if d := detailOf(g, "", RuleUnchecked); d != "more than 3 links"+uncheckedLinks {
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
		if limit := int64(n) * int64(8*len(dir)+4*MaxDepth*stepsPerName); st.link > limit {
			t.Errorf("%d-byte components: %d link steps for %d changes, over %d", len(comp), st.link, n, limit)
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
	if limit := int64(65 * 65 * (2*stepsPerName + 16)); st.link > limit {
		t.Errorf("%d link steps, over %d", st.link, limit)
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
		// Each link reads its target a fixed number of times, and a target
		// within the path limits gets a node for each component.
		if limit := int64(n) * int64(64*len(target)+16384+MaxDepth*(stepsPerNode+64)); st.link > limit {
			t.Errorf("%d components: %d link steps for %d links, over %d", tt.reps, st.link, n, limit)
		}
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
	if reads != 1 || st.manifest > int64(len(big))+stepsPerRead {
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
	lim.manifestSteps = 1000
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
	if d := detailOf(g, "", RuleUnchecked); d != "manifests cost more than 1000 steps: content not compared" {
		t.Errorf("input flag %q", d)
	}
	in.Changes = rotate(in.Changes, 3)
	if again, _ := bounded(t, in, lim); !reflect.DeepEqual(g, again) {
		t.Errorf("order changed the result:\n%v\n%v", g, again)
	}
	lim.manifestSteps = 6 * (100 + stepsPerRead)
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

// A changed path over a path limit is flagged by its name, and left out
// of the links and the collisions. A link of the tree over one is flagged and not
// followed. Any other path of the tree needs no limit: it gets no flag
// and still collides.
func TestPathLimits(t *testing.T) {
	long := strings.Repeat(strings.Repeat("a", 200)+"/", MaxPath/200+1) + "Makefile"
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
		// The link over the limit is not followed, so nothing shows that
		// cfg/settings.json is visible below a .claude. The link gets the
		// rule of its name in its place.
		link:                {RuleAgentConfig, RuleUnchecked},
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
	if d := detailOf(g, link, RuleAgentConfig); d != linkNotFollowed {
		t.Errorf("link over the limit: detail %q", d)
	}
	if d := detailOf(g, "src/x", RuleCollision); d != "directory src is the same as SRC" {
		t.Errorf("collision with a long tree path: detail %q", d)
	}
	flags := 0
	for _, gr := range g {
		flags += len(gr.Flags)
	}
	if flags != 8 {
		t.Errorf("%d flags, want 8: %v", flags, g)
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
		"link added",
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
	long := strings.Repeat("\u00e9", MaxName-5)
	in := Input{
		Changes: []Change{
			addedLink(long+"/.claude", "t"), added("cfg/package.json"), added("cfg/" + long),
			{Path: "sub", NewMode: ModeGitlink, NewID: long},
			addedLink("to", "to-long"),
			{Path: "go.mod", OldMode: ModeFile, NewMode: ModeFile, OldID: "old-mod", NewID: "new-mod"},
		},
		Tree: []Entry{{Path: "cfg/" + strings.ToUpper(long), Mode: ModeFile, ID: "x"}, {Path: long + "/package.json", Mode: ModeLink, ID: "p"}},
		Read: blobs{
			"t": "../cfg", "p": "../cfg/package.json", "n": `{"scripts":{"` + long + long + long + `":"x","b":"y"},"bin":"z"}`,
			"to-long": long + "/Makefile", "old-mod": "go 1." + long + long, "new-mod": "toolchain " + long + long,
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
