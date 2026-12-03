package secretscan

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// TestEmbeddedRulesLoad is the compile test of S06-18-secret-scanner,
// "Rules and features" (C08-git): the embedded rules load, and the
// counts are those that I306 recorded at the pin. A refresh that drops
// a rule or a pattern fails it.
func TestEmbeddedRulesLoad(t *testing.T) {
	set, err := defaultRules()
	if err != nil {
		t.Fatalf("the embedded rules don't load: %v", err)
	}
	want := loadCounts{rules: 222, contentPatterns: 221, pathPatterns: 5, allowlistPatterns: 80}
	if set.counts != want {
		t.Errorf("loaded %+v, S06-18-secret-scanner records %+v", set.counts, want)
	}
	t.Logf("loaded %d rules: %d content patterns, %d path patterns, %d allowlist patterns",
		set.counts.rules, set.counts.contentPatterns, set.counts.pathPatterns, set.counts.allowlistPatterns)
	ids, err := RuleIDs()
	if err != nil || len(ids) != want.rules {
		t.Errorf("RuleIDs() = %d IDs, %v; want %d", len(ids), err, want.rules)
	}
}

// TestPinMatchesVendoredFile checks that rules/gitleaks.toml has the
// SHA-256 that rules/gitleaks.pin records (S10-01-libraries, "Secret
// scanner rules"). The pin's form is three lines: the release tag, the
// commit, and the SHA-256.
func TestPinMatchesVendoredFile(t *testing.T) {
	pin, err := os.ReadFile("rules/gitleaks.pin")
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(pin))
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "v") || len(lines[1]) != 40 || len(lines[2]) != 64 {
		t.Fatalf("the pin isn't three lines of tag, commit and SHA-256: %q", lines)
	}
	sum := sha256.Sum256(upstreamRules)
	if got := hex.EncodeToString(sum[:]); got != lines[2] {
		t.Errorf("the vendored rule file has SHA-256 %s, the pin records %s", got, lines[2])
	}
}

// ov returns an override file with one override of rule r, with a
// reason and the given keys.
func ov(keys string) string {
	return "[[overrides]]\nid = \"r\"\nreason = \"RE2\"\n" + keys + "\n"
}

// TestBrokenRulesFailEveryScan feeds the loader broken rule files and
// checks that every scan then fails with secret-scan-rules-invalid
// (S06-18-secret-scanner, "Rules and features"; C08-git).
func TestBrokenRulesFailEveryScan(t *testing.T) {
	const goodRule = "[[rules]]\nid = \"r\"\nregex = '''x[0-9]{4}'''\nkeywords = [\"x\"]\n"
	cases := []struct {
		name, upstream, overrides, want string
	}{
		{"parse error", "[[rules]\n", "", "the rule file doesn't parse"},
		{"pattern RE2 rejects", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", "", "the pattern doesn't compile"},
		{"empty", "title = \"t\"\n", "", "has no rules"},
		{"no file", "", "", "has no rules"},
		{"unknown key at the top", "targetRules = [\"r\"]\n" + goodRule, "", "the rule file: unknown key \"targetRules\""},
		{"unknown table at the top", goodRule + "[extend]\nuseDefault = true\n", "", "the rule file: unknown key \"extend\""},
		{"unknown key in a rule", "[[rules]]\nid = \"r\"\nregex = '''x'''\ntags = [\"t\"]\n", "", "unknown key \"tags\""},
		{"unknown key in an allowlist", goodRule + "[[rules.allowlists]]\ncommits = [\"abc\"]\n", "", "allowlist: unknown key \"commits\""},
		{"unknown key in the global allowlist", "[allowlist]\nfiles = [\"a\"]\n" + goodRule, "", "the global allowlist, allowlist: unknown key"},
		{"unknown regexTarget", goodRule + "[[rules.allowlists]]\nregexTarget = \"file\"\nregexes = ['''a''']\n", "", "unknown allowlist regexTarget"},
		{"unknown condition", goodRule + "[[rules.allowlists]]\ncondition = \"XOR\"\nregexes = ['''a''']\n", "", "unknown allowlist condition"},
		{"allowlist pattern RE2 rejects", goodRule + "[[rules.allowlists]]\nregexes = ['''(?<=a)b''']\n", "", "an allowlist pattern doesn't compile"},
		{"path pattern RE2 rejects", "[[rules]]\nid = \"r\"\npath = '''(?!a)'''\n", "", "the path pattern doesn't compile"},
		{"rule without a pattern", "[[rules]]\nid = \"r\"\n", "", "neither a pattern nor a path"},
		{"rule without an id", "[[rules]]\nregex = '''x'''\n", "", "has no id"},
		{"same id twice", goodRule + goodRule, "", "the ID is there twice"},
		{"secret group out of range", "[[rules]]\nid = \"r\"\nregex = '''(x)'''\nsecretGroup = 2\n", "", "secret group 2 isn't in the pattern"},
		{"wrong type", "[[rules]]\nid = \"r\"\nregex = 5\n", "", "regex isn't a string"},
		{"override of a rule that compiles", goodRule, ov("regex = '''y'''"), "the upstream pattern compiles"},
		{"override of a path that compiles", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\npath = '''a'''\n", ov("regex = '''x'''\npath = '''b'''"), "the upstream path pattern compiles"},
		{"override of a pattern that compiles", "[[rules]]\nid = \"r\"\nregex = '''x'''\npath = '''(?!a)'''\n", ov("regex = '''y'''\npath = '''b'''"), "the upstream pattern compiles"},
		{"override of a missing path", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", ov("regex = '''x'''\npath = '''b'''"), "the rule has no path pattern to replace"},
		{"override without a reason", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", "[[overrides]]\nid = \"r\"\nregex = '''x'''\n", "override r: it has no reason"},
		{"override with a blank reason", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", "[[overrides]]\nid = \"r\"\nreason = \" \"\nregex = '''x'''\n", "override r: it has no reason"},
		{"override of no rule", goodRule, "[[overrides]]\nid = \"other\"\nreason = \"r\"\nregex = '''y'''\n", "has no rule with this ID"},
		{"override that doesn't compile", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", ov("regex = '''(?=y)'''"), "override r: the pattern doesn't compile"},
		{"unknown key in an override", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", ov("regex = '''x'''\nflags = \"i\""), "override r: unknown key"},
		{"override sets nothing", "[[rules]]\nid = \"r\"\nregex = '''(?=x)'''\n", ov(""), "sets neither regex nor path"},
		{"overrides don't parse", goodRule, "[[overrides]\n", "the overrides don't parse"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			load := func() (*ruleSet, error) {
				calls++
				return loadRules([]byte(tc.upstream), []byte(tc.overrides))
			}
			for range 2 {
				_, err := scan(context.Background(), load, FileTimeout, Input{Content: strings.NewReader("x1234")})
				if RuleOf(err) != RuleRulesInvalid || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("scan with broken rules: %v, want %s with %q", err, RuleRulesInvalid, tc.want)
				}
			}
			if calls != 2 {
				t.Errorf("the loader ran %d times, want once per scan", calls)
			}
		})
	}
}

// TestOverrideReplacesRule checks that an override of a rule RE2 can't
// compile loads, and that the rewritten pattern matches.
func TestOverrideReplacesRule(t *testing.T) {
	set, err := loadRules(
		[]byte("[[rules]]\nid = \"r\"\nregex = '''x(?=[0-9]{4})'''\n"),
		[]byte("[[overrides]]\nid = \"r\"\nreason = \"lookahead\"\nregex = '''x[0-9]{4}'''\n"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	load := func() (*ruleSet, error) { return set, nil }
	res, err := scan(context.Background(), load, FileTimeout, Input{Content: strings.NewReader("x1234")})
	if err != nil || !res.Matched || res.RuleID != "r" {
		t.Errorf("scan = %+v, %v; want a match of r", res, err)
	}
}
