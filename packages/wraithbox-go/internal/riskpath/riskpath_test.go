package riskpath

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// blobs is a Reader over a map of ID to content that keeps the
// Reader's contract: ErrTooLarge over the limit.
type blobs map[string]string

func (b blobs) read(id string, limit int) ([]byte, error) {
	s, ok := b[id]
	switch {
	case !ok:
		return nil, errors.New("no such blob")
	case len(s) > limit:
		return nil, ErrTooLarge
	}
	return []byte(s), nil
}

// key returns the key of p with every component folded in full. It is
// the reference that the tests hold nameKey and the folder to.
func key(p string) string {
	comps := strings.Split(p, "/")
	for i, c := range comps {
		comps[i] = foldComp(c)
	}
	return strings.Join(comps, "/")
}

func added(p string) Change { return Change{Path: p, NewMode: ModeFile, NewID: "n"} }

// rulesOf returns the rules flagged for path p, sorted.
func rulesOf(groups []Group, p string) []Rule {
	var out []Rule
	for _, g := range groups {
		for _, f := range g.Flags {
			if f.Path == p && !slices.Contains(out, f.Rule) {
				out = append(out, f.Rule)
			}
		}
	}
	slices.Sort(out)
	return out
}

func flagged(groups []Group, p string, r Rule) bool {
	return slices.Contains(rulesOf(groups, p), r)
}

// hasFlag reports whether groups have the flag of rule r on path p with
// the detail given.
func hasFlag(groups []Group, p string, r Rule, detail string) bool {
	for _, g := range groups {
		if slices.Contains(g.Flags, Flag{Path: p, Rule: r, Detail: detail}) {
			return true
		}
	}
	return false
}

// without returns groups without the group of rule r, or nil when no
// other group is left.
func without(groups []Group, r Rule) []Group {
	var out []Group
	for _, g := range groups {
		if g.Rule != r {
			out = append(out, g)
		}
	}
	return out
}

// detailOf returns the detail of the first flag of rule r on path p.
func detailOf(groups []Group, p string, r Rule) string {
	for _, g := range groups {
		for _, f := range g.Flags {
			if f.Path == p && f.Rule == r {
				return f.Detail
			}
		}
	}
	return ""
}

// TestEveryNamedFile checks that every name, directory and glob of
// nameRules flags its rule, in its own case, upper case, and below a
// directory.
func TestEveryNamedFile(t *testing.T) {
	for _, r := range nameRules {
		for _, p := range examples(t, r) {
			for _, v := range []string{p, strings.ToUpper(p), "sub/dir/" + p} {
				if g := Check(Input{Changes: []Change{added(v)}}); !flagged(g, v, r.rule) {
					t.Errorf("%q: rules %v, want %s", v, rulesOf(g, v), r.rule)
				}
			}
		}
	}
}

// examples returns a path for each name, directory and glob of r.
func examples(t *testing.T, r nameRule) []string {
	globExample := map[string]string{
		".env.*": ".env.production", "*.mk": "rules.mk",
		"mise.*.toml": "mise.ci.toml", ".mise.*.toml": ".mise.dev.toml",
	}
	paths := slices.Clone(r.names)
	for _, d := range r.dirs {
		paths = append(paths, d+"/x", d)
	}
	for _, g := range r.globs {
		ex, ok := globExample[g]
		if !ok {
			t.Fatalf("no example for glob %q", g)
		}
		paths = append(paths, ex)
	}
	return paths
}

// TestRuleGroups pins the group of each file #70 named, and one
// example of each group.
func TestRuleGroups(t *testing.T) {
	tests := []struct {
		path string
		rule Rule
	}{
		{"mise.local.toml", RuleToolchain},
		{"mise.production.toml", RuleToolchain},
		{".config/mise.toml", RuleToolchain},
		{".yarnrc.yml", RuleBuildEntry},
		{".npmrc", RuleBuildEntry},
		{".cargo/config.toml", RuleBuildEntry},
		{"crates/x/.cargo/config.toml", RuleBuildEntry},
		{"go.work", RuleBuildEntry},
		{"action.yml", RuleCI},
		{".devcontainer.json", RuleAgentConfig},
		{".dir-locals.el", RuleAgentConfig},
		{"flake.nix", RuleShellEnv},
		{"shell.nix", RuleShellEnv},
		{"Gemfile", RuleBuildEntry},
		{"binding.gyp", RuleBuildEntry},
		{"native/Binding.GYP", RuleBuildEntry},
		{".husky/pre-commit", RuleHooks},
		{".envrc", RuleShellEnv},
		{"Makefile", RuleBuildEntry},
		{".claude/settings.json", RuleAgentConfig},
		{"AGENTS.md", RuleAgentConfig},
		{".wraithbox/policy.toml", RuleWraithBox},
		{".github/workflows/ci.yml", RuleCI},
		{".gitattributes", RuleGitBehavior},
		{".gitmodules", RuleGitBehavior},
		{".GIT/config", RuleGitBehavior},
		{"go.sum", RuleLockfile},
		// case and normalization variants (#70)
		{"MAKEFILE", RuleBuildEntry},
		{".Github/Workflows/x.yml", RuleCI},
		{"makefile.", RuleBuildEntry},
		{"Make\u200cfile", RuleBuildEntry},
		{"Makef\u0131le", RuleBuildEntry},
		{"\u212aeep/.envrc", RuleShellEnv},
	}
	for _, tt := range tests {
		g := Check(Input{Changes: []Change{added(tt.path)}})
		if got := rulesOf(g, tt.path); !slices.Contains(got, tt.rule) {
			t.Errorf("%q: rules %v, want %s", tt.path, got, tt.rule)
		}
	}
	for _, p := range []string{"README.md", "src/main.go", ".github/README.md", "docs/makefile.md"} {
		if g := Check(Input{Changes: []Change{added(p)}, Tree: []Entry{}}); len(g) != 0 {
			t.Errorf("%q flagged: %v", p, g)
		}
	}
}

func TestNormalizationVariants(t *testing.T) {
	// U+00E9 (NFC) and e + U+0301 (NFD) name one file on APFS.
	nfc, nfd := "caf\u00e9/.envrc", "cafe\u0301/.ENVRC"
	if a, b := key(nfc), key(nfd); a != b {
		t.Fatalf("key(%q) = %q, key(%q) = %q", nfc, a, nfd, b)
	}
	g := Check(Input{Changes: []Change{added(nfd)}})
	if !flagged(g, nfd, RuleShellEnv) {
		t.Errorf("NFD path not flagged: %v", g)
	}
}

func TestUnparseablePaths(t *testing.T) {
	for _, p := range []string{"", "a//b", "/abs", "a/", "./a", "a/../b", "a/\x00", "bad\xff/Makefile", "a/.../b", "a/ ./b"} {
		g := Check(Input{Changes: []Change{added(p)}})
		if !flagged(g, p, RuleUnparseablePath) {
			t.Errorf("%q: rules %v, want %s", p, rulesOf(g, p), RuleUnparseablePath)
		}
	}
	// The rest of an unparseable path is still matched.
	p := "bad\xff/Makefile"
	if g := Check(Input{Changes: []Change{added(p)}}); !flagged(g, p, RuleBuildEntry) {
		t.Errorf("%q: rules %v, want %s too", p, rulesOf(g, p), RuleBuildEntry)
	}
}

func TestModes(t *testing.T) {
	long := strings.Repeat("ab", 32)
	tests := []struct {
		name     string
		old, new Mode
		newID    string
		rule     Rule
		detail   string
	}{
		{"new executable", ModeNone, ModeExec, "n", RuleExecutable, "new executable"},
		{"bit set", ModeFile, ModeExec, "n", RuleExecutable, "mode 100644 -> 100755"},
		{"link to executable", ModeLink, ModeExec, "n", RuleExecutable, "mode 120000 -> 100755"},
		{"bit cleared", ModeExec, ModeFile, "n", RuleExecutable, "executable bit cleared"},
		{"gitlink, short ID", ModeNone, ModeGitlink, "ab", RuleSubmodule, "gitlink ab"},
		{"gitlink, empty ID", ModeNone, ModeGitlink, "", RuleSubmodule, "gitlink "},
		{"gitlink, long ID", ModeFile, ModeGitlink, long, RuleSubmodule, "gitlink " + long},
		{"odd new mode", ModeFile, 0o100664, "n", RuleMode, "mode 100664"},
		{"odd old mode", 0o040000, ModeFile, "n", RuleMode, "mode 040000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := Check(Input{Changes: []Change{{Path: "bin/x", OldMode: tt.old, NewMode: tt.new, OldID: "o", NewID: tt.newID}}})
			if d := detailOf(g, "bin/x", tt.rule); d != tt.detail {
				t.Errorf("%s detail %q, want %q (all: %v)", tt.rule, d, tt.detail, g)
			}
		})
	}
	g := Check(Input{Changes: []Change{{Path: "bin/x", OldMode: ModeExec, NewMode: ModeExec, OldID: "o", NewID: "n"}}, Tree: []Entry{}})
	if len(g) != 0 {
		t.Errorf("unchanged executable flagged: %v", g)
	}
}

func addedLink(p, id string) Change { return Change{Path: p, NewMode: ModeLink, NewID: id} }

// TestLinks covers the link cases of S08-09-risky-changes, "Symbolic
// links".
func TestLinks(t *testing.T) {
	tests := []struct {
		name    string
		changes []Change
		tree    []Entry
		blobs   blobs
		path    string
		rule    Rule
		detail  string
	}{
		{
			name:    "link at a directory rule's name",
			changes: []Change{addedLink(".claude", "t")},
			blobs:   blobs{"t": "cfg"},
			path:    ".claude", rule: RuleAgentConfig, detail: "added",
		},
		{
			name:    "change below a changed link's target",
			changes: []Change{addedLink(".claude", "t"), added("cfg/settings.json")},
			blobs:   blobs{"t": "cfg"},
			path:    "cfg/settings.json", rule: RuleAgentConfig, detail: "added through link .claude",
		},
		{
			name:    "change below an unchanged link's target",
			changes: []Change{added("cfg/settings.json")},
			tree:    []Entry{{Path: ".Claude", Mode: ModeLink, ID: "t"}, {Path: "cfg/settings.json", Mode: ModeFile, ID: "n"}},
			blobs:   blobs{"t": "./cfg/"},
			path:    "cfg/settings.json", rule: RuleAgentConfig, detail: "added through link .Claude",
		},
		{
			name:    "a chain of links",
			changes: []Change{added("y/cfg/settings.json")},
			tree:    []Entry{{Path: ".claude", Mode: ModeLink, ID: "t1"}, {Path: "x", Mode: ModeLink, ID: "t2"}},
			blobs:   blobs{"t1": "x/cfg", "t2": "y"},
			path:    "y/cfg/settings.json", rule: RuleAgentConfig, detail: "added through link .claude",
		},
		{
			name:    "link in a subdirectory climbing to the top",
			changes: []Change{added("hooks/pre-commit")},
			tree:    []Entry{{Path: "sub/.husky", Mode: ModeLink, ID: "t"}},
			blobs:   blobs{"t": "../hooks"},
			path:    "hooks/pre-commit", rule: RuleHooks, detail: "added through link sub/.husky",
		},
		{
			name:    "target matches a rule",
			changes: []Change{addedLink("ci", "t")},
			blobs:   blobs{"t": ".GitHub/workflows"},
			path:    "ci", rule: RuleCI, detail: "link to .GitHub/workflows",
		},
		{
			name:    "target is a link to a rule's path",
			changes: []Change{addedLink("a", "t1")},
			tree:    []Entry{{Path: "b", Mode: ModeLink, ID: "t2"}, {Path: "Makefile", Mode: ModeFile, ID: "m"}},
			blobs:   blobs{"t1": "b", "t2": "Makefile"},
			path:    "a", rule: RuleBuildEntry, detail: "link to b",
		},
		{
			name:    "target leaves through another link",
			changes: []Change{addedLink("a", "t1")},
			tree:    []Entry{{Path: "b", Mode: ModeLink, ID: "t2"}},
			blobs:   blobs{"t1": "b/x", "t2": "/etc"},
			path:    "a", rule: RuleLinkTarget, detail: "target is reached through link b: link target is absolute",
		},
		{
			name:    "loop of links",
			changes: []Change{addedLink("a", "t1")},
			tree:    []Entry{{Path: "b", Mode: ModeLink, ID: "t2"}},
			blobs:   blobs{"t1": "b", "t2": "a"},
			path:    "a", rule: RuleLinkTarget, detail: "target loops through link a",
		},
		{
			name:    "absolute target",
			changes: []Change{addedLink("x", "t")},
			blobs:   blobs{"t": "/etc/passwd"},
			path:    "x", rule: RuleLinkTarget, detail: "link target is absolute",
		},
		{
			name:    "target climbs out",
			changes: []Change{addedLink("a/x", "t")},
			blobs:   blobs{"t": "../../up"},
			path:    "a/x", rule: RuleLinkTarget, detail: "link target leaves the repository",
		},
		{
			name:    "target climbs after it descends",
			changes: []Change{addedLink("x", "t")},
			blobs:   blobs{"t": "d/../y"},
			path:    "x", rule: RuleLinkTarget, detail: "link target climbs after it descends",
		},
		{
			name:    "Windows drive",
			changes: []Change{addedLink("x", "t")},
			blobs:   blobs{"t": "C:/Windows"},
			path:    "x", rule: RuleLinkTarget, detail: "link target has a Windows drive or separator",
		},
		{
			name:    "empty target",
			changes: []Change{addedLink("x", "t")},
			blobs:   blobs{"t": ""},
			path:    "x", rule: RuleLinkTarget, detail: "empty link target",
		},
		{
			name:    "unreadable target",
			changes: []Change{addedLink("x", "missing")},
			blobs:   blobs{},
			path:    "x", rule: RuleLinkTarget, detail: "link target unreadable",
		},
		{
			name:    "oversized target",
			changes: []Change{addedLink("x", "t")},
			blobs:   blobs{"t": strings.Repeat("a", MaxLinkTarget+1)},
			path:    "x", rule: RuleLinkTarget, detail: fmt.Sprintf("link target larger than %d bytes", MaxLinkTarget),
		},
		{
			name:    "link to an ancestor",
			changes: []Change{added("d/f")},
			tree:    []Entry{{Path: "d/loop", Mode: ModeLink, ID: "t"}},
			blobs:   blobs{"t": "."},
			path:    "d/f", rule: RuleLinkTarget, detail: fmt.Sprintf("visible at more than %d paths through links", maxAliases),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := Check(Input{Changes: tt.changes, Tree: tt.tree, Read: tt.blobs.read})
			if d := detailOf(g, tt.path, tt.rule); d != tt.detail {
				t.Errorf("%s detail %q, want %q (all: %v)", tt.rule, d, tt.detail, g)
			}
		})
	}
}

// An in-tree link to a plain directory gets the flag of a new link and
// nothing else.
func TestHarmlessLink(t *testing.T) {
	g := Check(Input{Changes: []Change{addedLink("docs/latest", "t")}, Tree: []Entry{}, Read: blobs{"t": "v2"}.read})
	want := []Group{{Rule: RuleLink, Flags: []Flag{{Path: "docs/latest", Rule: RuleLink, Detail: "link added"}}}}
	if !slices.Equal(allFlags(g), allFlags(want)) {
		t.Errorf("in-tree link to a plain directory: %v, want %v", g, want)
	}
}

func TestNilReader(t *testing.T) {
	g := Check(Input{Changes: []Change{addedLink("x", "t"), added("package.json"), added("go.mod")}})
	for p, r := range map[string]Rule{"x": RuleLinkTarget, "package.json": RulePackageScripts, "go.mod": RuleToolchain} {
		if !flagged(g, p, r) {
			t.Errorf("%s: rules %v, want %s", p, rulesOf(g, p), r)
		}
	}
}

func TestCollisions(t *testing.T) {
	tests := []struct {
		name    string
		changes []Change
		tree    []Entry
		path    string
		detail  string
	}{
		{
			name:    "two changes differ in case",
			changes: []Change{added("src/Readme"), added("src/README")},
			path:    "src/Readme", detail: "same file as README",
		},
		{
			name:    "change and tree differ in form",
			changes: []Change{added("caf\u00e9")},
			tree:    []Entry{{Path: "cafe\u0301", Mode: ModeFile, ID: "x"}},
			path:    "caf\u00e9", detail: "same file as cafe\u0301",
		},
		{
			name:    "directory differs in case",
			changes: []Change{added("Src/a.go")},
			tree:    []Entry{{Path: "src/b.go", Mode: ModeFile, ID: "x"}},
			path:    "Src/a.go", detail: "directory Src is the same as src",
		},
		{
			name:    "trailing dot",
			changes: []Change{added("notes.")},
			tree:    []Entry{{Path: "notes", Mode: ModeFile, ID: "x"}},
			path:    "notes.", detail: "same file as notes",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := Check(Input{Changes: tt.changes, Tree: tt.tree})
			if d := detailOf(g, tt.path, RuleCollision); d != tt.detail {
				t.Errorf("detail %q, want %q (all: %v)", d, tt.detail, g)
			}
		})
	}
	tree := []Entry{{Path: "src/a.go", Mode: ModeFile, ID: "x"}}
	if g := Check(Input{Changes: []Change{added("src/a.go")}, Tree: tree}); len(g) != 0 {
		t.Errorf("a path listed in both the changes and the tree flagged: %v", g)
	}
	if g := Check(Input{Changes: []Change{{Path: "SRC/A.GO", OldMode: ModeFile, OldID: "o"}}, Tree: tree}); len(g) != 0 {
		t.Errorf("a deleted path flagged as a collision: %v", g)
	}
}

func TestPackageScripts(t *testing.T) {
	tests := []struct {
		name     string
		old, new string
		detail   string
	}{
		{"script added", `{"scripts":{"test":"t"}}`, `{"scripts":{"test":"t","postinstall":"x"}}`, "changed scripts.postinstall"},
		{"script changed", `{"scripts":{"test":"t"}}`, `{"scripts":{"test":"u"}}`, "changed scripts.test"},
		{"script removed", `{"scripts":{"test":"t"}}`, `{"scripts":{}}`, "changed scripts.test (removed)"},
		{"bin changed", `{"bin":"a.js"}`, `{"bin":{"x":"a.js"}}`, "changed bin"},
		{"packageManager added", `{}`, `{"packageManager":"pnpm@9.0.0"}`, "changed packageManager"},
		{"packageManager changed", `{"packageManager":"yarn@4.1.0"}`, `{"packageManager":"yarn@4.1.1+sha512.abc"}`, "changed packageManager"},
		{"packageManager removed", `{"packageManager":"npm@10.0.0"}`, `{}`, "changed packageManager"},
		{"packageManager first", `{"scripts":{"a":"x"},"bin":"a"}`, `{"scripts":{"a":"y"},"bin":"b","packageManager":"bun@1.0.0"}`, "changed packageManager, bin, scripts.a"},
		{"packageManager key case", `{}`, `{"PackageManager":"pnpm@9.0.0"}`, ""},
		{"other key", `{"version":"1"}`, `{"version":"2"}`, ""},
		{"whitespace only", `{"scripts":{"t":"x"}}`, "{ \"scripts\" : { \"t\" : \"x\" } }", ""},
		{"key case", `{"scripts":{"t":"x"}}`, `{"scripts":{"t":"x"},"Scripts":{"t":"evil"}}`, ""},
		{"exact key, last duplicate", `{"scripts":{"t":"x"}}`, `{"scripts":{"t":"x"},"scripts":{"t":"evil"}}`, "changed scripts.t"},
		{"not JSON", `{}`, `{`, "package.json is not a JSON object with a scripts object"},
		{"scripts not an object", `{}`, `{"scripts":[]}`, "package.json is not a JSON object with a scripts object"},
		{"old not JSON", `nope`, `{}`, "old package.json is not a JSON object with a scripts object"},
		{"oversized", `{}`, `{"x":"` + strings.Repeat("a", MaxManifest) + `"}`, fmt.Sprintf("content larger than %d bytes", MaxManifest)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := Change{Path: "web/Package.json", OldMode: ModeFile, NewMode: ModeFile, OldID: "o", NewID: "n"}
			g := Check(Input{Changes: []Change{ch}, Read: blobs{"o": tt.old, "n": tt.new}.read})
			if d := detailOf(g, ch.Path, RulePackageScripts); d != tt.detail {
				t.Errorf("detail %q, want %q", d, tt.detail)
			}
		})
	}
	g := Check(Input{Changes: []Change{added("package.json")}, Read: blobs{"n": `{"scripts":{"a":"b"}}`}.read})
	if d := detailOf(g, "package.json", RulePackageScripts); d != "changed scripts.a" {
		t.Errorf("new package.json: detail %q", d)
	}
}

func TestGoMod(t *testing.T) {
	tests := []struct {
		name     string
		old, new string
		detail   string
	}{
		{"go line", "module m\ngo 1.21\n", "module m\ngo 1.22\n", "go and toolchain lines go 1.21 -> go 1.22"},
		{"toolchain added", "module m\ngo 1.21\n", "module m\ngo 1.21\ntoolchain go1.22.1\n", "go and toolchain lines go 1.21 -> go 1.21; toolchain go1.22.1"},
		{"toolchain removed", "toolchain go1.22.1\r\n", "", "go and toolchain lines toolchain go1.22.1 -> (none)"},
		{"block", "go 1.21\n", "toolchain (\n go1.30\n)\n", "go and toolchain lines go 1.21 -> toolchain (; go1.30; )"},
		{"require only", "module m\ngo 1.21\nrequire a v1\n", "module m\ngo 1.21 // c\nrequire a v2\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ch := Change{Path: "go.mod", OldMode: ModeFile, NewMode: ModeFile, OldID: "o", NewID: "n"}
			g := Check(Input{Changes: []Change{ch}, Read: blobs{"o": tt.old, "n": tt.new}.read})
			if d := detailOf(g, "go.mod", RuleToolchain); d != tt.detail {
				t.Errorf("detail %q, want %q", d, tt.detail)
			}
		})
	}
	ch := Change{Path: "go.mod", OldMode: ModeFile, NewMode: ModeFile, OldID: "gone", NewID: "n"}
	g := Check(Input{Changes: []Change{ch}, Read: blobs{"n": "go 1.21"}.read})
	if d := detailOf(g, "go.mod", RuleToolchain); d != "old content unreadable" {
		t.Errorf("unreadable old side: detail %q", d)
	}
}

// A Reader that returns more than the limit is treated as over the cap.
func TestReaderOverLimit(t *testing.T) {
	read := func(string, int) ([]byte, error) { return []byte(strings.Repeat("a", MaxLinkTarget+1)), nil }
	g := Check(Input{Changes: []Change{addedLink("x", "t")}, Read: read})
	if d := detailOf(g, "x", RuleLinkTarget); d != fmt.Sprintf("link target larger than %d bytes", MaxLinkTarget) {
		t.Errorf("detail %q", d)
	}
}

func TestGroupOrder(t *testing.T) {
	g := Check(Input{Changes: []Change{added("go.sum"), added("Makefile"), added(".husky/x"), added("b/Makefile")}, Tree: []Entry{}})
	var got []string
	for _, gr := range g {
		for _, f := range gr.Flags {
			got = append(got, string(f.Rule)+":"+f.Path)
		}
	}
	want := []string{"hooks:.husky/x", "build-entry:Makefile", "build-entry:b/Makefile", "lockfile:go.sum"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
