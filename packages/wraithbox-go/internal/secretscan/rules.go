package secretscan

import (
	_ "embed" // the vendored rules and the overrides
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"
)

// The vendored rule file, byte-equal to the pin in rules/gitleaks.pin,
// and Wraith Box's overrides (S10-01-libraries, "Secret scanner rules").
var (
	//go:embed rules/gitleaks.toml
	upstreamRules []byte
	//go:embed rules/overrides.toml
	overrideRules []byte
)

// defaultRules loads the embedded rules once, at the first scan
// (S06-18-secret-scanner, "Rules and features"). A failure is kept, so
// every scan fails with it.
var defaultRules = sync.OnceValues(func() (*ruleSet, error) {
	return loadRules(upstreamRules, overrideRules)
})

// ruleSet is the compiled rules: the global allowlists, and the rules
// in the order of the vendored file.
type ruleSet struct {
	global []allowlist
	rules  []rule
	// keywords are the distinct keywords of every rule, lower case.
	// rule.keywords index into it.
	keywords [][]byte
	// counts records what loaded, for the compile test.
	counts loadCounts
}

// loadCounts is what the compile test checks against S06-18: the rules
// that loaded, and the patterns that compiled.
type loadCounts struct {
	rules, contentPatterns, pathPatterns, allowlistPatterns int
}

type rule struct {
	id string
	// re is the content pattern, nil for a rule that only matches a
	// path.
	re *regexp.Regexp
	// path is the path pattern of a rule without a content pattern. The
	// path scope of a content rule isn't applied (S06-18, "Rules and
	// features"), so it is nil for those.
	path        *regexp.Regexp
	entropy     float64
	secretGroup int
	// keywords index into ruleSet.keywords. A rule runs on a text only
	// when one is in it, ignoring case. A rule with none, or with a
	// keyword outside ASCII, runs on every text.
	keywords   []int
	allowlists []allowlist
}

// regexTarget is what an allowlist pattern reads: the secret, or the
// whole match.
type regexTarget int

const (
	targetSecret regexTarget = iota
	targetMatch
)

type allowlist struct {
	target    regexTarget
	all       bool // condition = "AND"
	regexes   []*regexp.Regexp
	stopwords [][]byte // lower case
}

// rulesInvalid is the error of a load that failed. Its reason names the
// rule ID or key, and the text of the rule file at most.
func rulesInvalid(format string, args ...any) *Error {
	return &Error{Rule: RuleRulesInvalid, Reason: fmt.Sprintf(format, args...)}
}

// loadRules parses the vendored file and the overrides, and compiles
// every pattern. It fails closed: a parse error, an unknown key or
// value, a pattern that doesn't compile, an empty rule set, and an
// override for a rule whose upstream patterns compile each fail it
// (S06-18-secret-scanner, "Rules and features").
func loadRules(upstream, overrides []byte) (*ruleSet, error) {
	var file map[string]any
	if err := toml.Unmarshal(upstream, &file); err != nil {
		return nil, rulesInvalid("the rule file doesn't parse: %v", err)
	}
	cfg, err := readRuleFile(file)
	if err != nil {
		return nil, err
	}
	var ovFile map[string]any
	if err := toml.Unmarshal(overrides, &ovFile); err != nil {
		return nil, rulesInvalid("the overrides don't parse: %v", err)
	}
	ovs, err := readOverrides(ovFile)
	if err != nil {
		return nil, err
	}
	if len(cfg.rules) == 0 {
		return nil, rulesInvalid("the rule file has no rules")
	}
	return compileRules(cfg, ovs)
}

// compileRules compiles the parsed rules with their overrides.
func compileRules(cfg ruleFile, ovs map[string]overrideConfig) (*ruleSet, error) {
	set := &ruleSet{}
	kw := map[string]int{}
	global, n, err := compileAllowlist(cfg.global, "the global allowlist")
	if err != nil {
		return nil, err
	}
	set.counts.allowlistPatterns += n
	if global != nil {
		set.global = append(set.global, *global)
	}
	seen := map[string]bool{}
	for i := range cfg.rules {
		rc := &cfg.rules[i]
		if seen[rc.id] {
			return nil, rulesInvalid("rule %s: the ID is there twice", rc.id)
		}
		seen[rc.id] = true
		r, err := compileRule(rc, ovs, &set.counts)
		if err != nil {
			return nil, err
		}
		r.keywords = keywordIndexes(rc.keywords, kw, &set.keywords)
		set.rules = append(set.rules, r)
	}
	for id := range ovs {
		if !seen[id] {
			return nil, rulesInvalid("override %s: the rule file has no rule with this ID", id)
		}
	}
	set.counts.rules = len(set.rules)
	return set, nil
}

// compileRule compiles one rule, applying its override.
func compileRule(rc *ruleConfig, ovs map[string]overrideConfig, counts *loadCounts) (rule, error) {
	r := rule{id: rc.id, entropy: rc.entropy, secretGroup: rc.secretGroup}
	ov := ovs[rc.id]
	re, err := rulePattern(rc.id, "pattern", rc.regex, ov.regex)
	if err != nil {
		return rule{}, err
	}
	path, err := rulePattern(rc.id, "path pattern", rc.path, ov.path)
	if err != nil {
		return rule{}, err
	}
	if err := checkRuleShape(rc, re, path); err != nil {
		return rule{}, err
	}
	countPattern(re, &counts.contentPatterns)
	countPattern(path, &counts.pathPatterns)
	r.re = re
	if re == nil {
		r.path = path
	}
	for j := range rc.allowlists {
		a, n, err := compileAllowlist(&rc.allowlists[j], "rule "+rc.id)
		if err != nil {
			return rule{}, err
		}
		counts.allowlistPatterns += n
		if a != nil {
			r.allowlists = append(r.allowlists, *a)
		}
	}
	return r, nil
}

// checkRuleShape checks what the vendored file can get wrong in a rule
// that compiles.
func checkRuleShape(rc *ruleConfig, re, path *regexp.Regexp) error {
	switch {
	case re == nil && path == nil:
		return rulesInvalid("rule %s: it has neither a pattern nor a path", rc.id)
	case rc.entropy < 0:
		return rulesInvalid("rule %s: the entropy is negative", rc.id)
	case rc.secretGroup < 0:
		return rulesInvalid("rule %s: the secret group is negative", rc.id)
	case rc.secretGroup > 0 && (re == nil || rc.secretGroup > re.NumSubexp()):
		return rulesInvalid("rule %s: the secret group %d isn't in the pattern", rc.id, rc.secretGroup)
	}
	return nil
}

func countPattern(re *regexp.Regexp, n *int) {
	if re != nil {
		*n++
	}
}

// compileOptional compiles a pattern that may be absent.
func compileOptional(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil //nolint:nilnil // an absent pattern is no pattern and no error
	}
	return regexp.Compile(pattern)
}

// rulePattern compiles one pattern of a rule, the upstream one or its
// replacement in an override. An override may replace a pattern only
// when the upstream one doesn't compile, and each pattern of a rule is
// checked on its own (S06-18-secret-scanner, "Rules and features").
func rulePattern(id, kind, upstream, replacement string) (*regexp.Regexp, error) {
	re, err := compileOptional(upstream)
	switch {
	case replacement == "" && err != nil:
		return nil, rulesInvalid("rule %s: the %s doesn't compile: %v", id, kind, err)
	case replacement == "":
		return re, nil
	case upstream == "":
		return nil, rulesInvalid("override %s: the rule has no %s to replace", id, kind)
	case err == nil:
		return nil, rulesInvalid("override %s: the upstream %s compiles, so the override isn't allowed", id, kind)
	}
	re, err = regexp.Compile(replacement)
	if err != nil {
		return nil, rulesInvalid("override %s: the %s doesn't compile: %v", id, kind, err)
	}
	return re, nil
}

// compileAllowlist compiles one allowlist and returns it with the count
// of its patterns. Every pattern is compiled, also those the matcher
// leaves out, so the count is the one S06-18 records. It returns nil
// for an allowlist the matcher leaves out: one whose regexTarget is
// line, and one with paths under condition AND. Of any other allowlist
// it drops the paths (S06-18-secret-scanner, "Rules and features").
func compileAllowlist(ac *allowlistConfig, where string) (*allowlist, int, error) {
	if ac == nil {
		return nil, 0, nil
	}
	a := allowlist{all: ac.condition == "AND"}
	for _, p := range ac.paths {
		if _, err := regexp.Compile(p); err != nil {
			return nil, 0, rulesInvalid("%s: an allowlist path doesn't compile: %v", where, err)
		}
	}
	for _, p := range ac.regexes {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, 0, rulesInvalid("%s: an allowlist pattern doesn't compile: %v", where, err)
		}
		a.regexes = append(a.regexes, re)
	}
	for _, w := range ac.stopwords {
		a.stopwords = append(a.stopwords, []byte(strings.ToLower(w)))
	}
	n := len(ac.paths) + len(ac.regexes)
	if ac.regexTarget == "line" || (a.all && len(ac.paths) > 0) {
		return nil, n, nil
	}
	if ac.regexTarget == "match" {
		a.target = targetMatch
	}
	if len(a.regexes) == 0 && len(a.stopwords) == 0 {
		return nil, n, nil
	}
	return &a, n, nil
}

// keywordIndexes adds a rule's keywords to the distinct list and
// returns their indexes. A keyword outside ASCII, or an empty one, makes
// the rule run on every text: the text is lowered as ASCII, so such a
// keyword could miss.
func keywordIndexes(words []string, index map[string]int, list *[][]byte) []int {
	var out []int
	for _, w := range words {
		if w == "" || !isASCII(w) {
			return nil
		}
		w = strings.ToLower(w)
		i, ok := index[w]
		if !ok {
			i = len(*list)
			index[w] = i
			*list = append(*list, []byte(w))
		}
		out = append(out, i)
	}
	return out
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// matchPath returns the ID of the first rule that matches a file by its
// path alone, or "".
func (set *ruleSet) matchPath(path string) string {
	for i := range set.rules {
		r := &set.rules[i]
		if r.path != nil && r.path.MatchString(path) {
			return r.id
		}
	}
	return ""
}
