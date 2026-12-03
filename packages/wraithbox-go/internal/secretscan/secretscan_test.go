package secretscan

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

const sampleTries = 400

func mustRules(t testing.TB) *ruleSet {
	t.Helper()
	set, err := defaultRules()
	if err != nil {
		t.Fatalf("the embedded rules don't load: %v", err)
	}
	return set
}

// only returns a rule set with one rule of set and the global
// allowlists, so a scan names that rule when it matches.
func only(set *ruleSet, r *rule) func() (*ruleSet, error) {
	one := &ruleSet{global: set.global, rules: []rule{*r}, keywords: set.keywords}
	return func() (*ruleSet, error) { return one, nil }
}

// ruleMatches runs one rule over text with its keywords, as a scan does.
func ruleMatches(set *ruleSet, r *rule, text []byte) bool {
	s := newScanState(context.Background(), set)
	s.findKeywords(text)
	if !s.keywordsPresent(r) {
		return false
	}
	ok, err := s.matchRule(r, text)
	return ok && err == nil
}

// sample builds a text from the rule's pattern that the rule matches,
// or returns "".
func sample(set *ruleSet, r *rule, rng *rand.Rand) string {
	for range sampleTries {
		s := withKeyword(set, r, generate(r.re.String(), genRandom, rng))
		if s != "" && ruleMatches(set, r, []byte(s)) {
			return s
		}
	}
	return ""
}

// nearMiss builds a text close to a match that the rule doesn't match:
// below the entropy threshold when the rule has one, or one character
// short.
func nearMiss(set *ruleSet, r *rule, rng *rand.Rand) string {
	if r.entropy > 0 {
		s := withKeyword(set, r, generate(r.re.String(), genLowEntropy, rng))
		if s != "" && r.re.MatchString(s) && !ruleMatches(set, r, []byte(s)) {
			return s
		}
	}
	for range sampleTries {
		s := withKeyword(set, r, generate(r.re.String(), genShort, rng))
		if s != "" && !ruleMatches(set, r, []byte(s)) {
			return s
		}
	}
	return ""
}

// withKeyword puts the rule's first keyword on a line before s when s
// holds none of them: a few rules have keywords their pattern doesn't
// match, such as airtable.
func withKeyword(set *ruleSet, r *rule, s string) string {
	if s == "" || len(r.keywords) == 0 {
		return s
	}
	lower := strings.ToLower(s)
	for _, k := range r.keywords {
		if strings.Contains(lower, string(set.keywords[k])) {
			return s
		}
	}
	return string(set.keywords[r.keywords[0]]) + "\n" + s
}

func family(id string) string {
	f, _, _ := strings.Cut(id, "-")
	return f
}

func scanString(ctx context.Context, load func() (*ruleSet, error), path, content string) (Result, error) {
	return scan(ctx, load, FileTimeout, Input{Path: path, Size: int64(len(content)), Content: strings.NewReader(content)})
}

// TestGeneratedSecrets is C08-git's first case for every content rule:
// a secret built from the rule's pattern matches with its rule ID, and
// a near miss of each family doesn't match. No result or error holds a
// byte run of the secret.
func TestGeneratedSecrets(t *testing.T) {
	set := mustRules(t)
	rng := rand.New(rand.NewPCG(946, 306))
	missed := map[string]bool{}
	for i := range set.rules {
		r := &set.rules[i]
		if r.re == nil {
			continue
		}
		if _, ok := missed[family(r.id)]; !ok {
			missed[family(r.id)] = true
		}
		checkSecretMatches(t, set, r, rng)
		if m := nearMiss(set, r, rng); m != "" {
			missed[family(r.id)] = false
			if res, err := scanString(context.Background(), only(set, r), "a.txt", m); err != nil || res.Matched {
				t.Errorf("%s: scan of a near miss = %+v, %v", r.id, res, err)
			}
		}
	}
	for f, m := range missed {
		if m {
			t.Errorf("family %s: no near miss could be built", f)
		}
	}
	t.Logf("%d families", len(missed))
}

// checkSecretMatches generates a secret for r and checks that a scan
// with r alone names r, and that a scan with every rule matches.
func checkSecretMatches(t *testing.T, set *ruleSet, r *rule, rng *rand.Rand) {
	t.Helper()
	s := sample(set, r, rng)
	if s == "" {
		t.Errorf("%s: no generated text matches", r.id)
		return
	}
	res, err := scanString(context.Background(), only(set, r), "a.txt", s)
	if err != nil || res.RuleID != r.id {
		t.Errorf("%s: scan of its secret = %+v, %v", r.id, res, err)
	}
	checkNoSecretBytes(t, r.secretOf([]byte(s)), r.re.String(), res, err)
	res, err = scanString(context.Background(), defaultRules, "a.txt", s)
	if err != nil || !res.Matched {
		t.Errorf("%s: scan with every rule = %+v, %v", r.id, res, err)
	}
	checkNoSecretBytes(t, r.secretOf([]byte(s)), r.re.String(), res, err)
}

// checkNoSecretBytes fails when a result or an error holds 6 bytes in
// a row of secret that the generator chose (SEC10-audit; C08-git). A
// run that is in the pattern itself, such as the literal prefix
// github_pat_, is the rule's and not the secret's.
func checkNoSecretBytes(t *testing.T, secret []byte, pattern string, res Result, err error) {
	t.Helper()
	texts := []string{res.RuleID}
	if err != nil {
		texts = append(texts, err.Error())
		if e, ok := errors.AsType[*Error](err); ok {
			texts = append(texts, e.Rule, e.Reason)
		}
	}
	const window = 6
	for _, text := range texts {
		for i := 0; i+window <= len(secret); i++ {
			run := secret[i : i+window]
			if bytes.Contains([]byte(text), run) && !strings.Contains(strings.ToLower(pattern), strings.ToLower(string(run))) {
				t.Errorf("%q holds %q of the secret", text, run)
			}
		}
	}
}
