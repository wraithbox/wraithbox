package secretscan

import (
	"slices"
	"sort"
	"strings"
)

// The parsed rule file. readRuleFile reads the TOML document as a map
// and checks each key against these lists exactly, at every level, so
// a key the matcher doesn't know fails loading rather than being
// ignored (S06-18-secret-scanner, "Rules and features"). A new key in a
// refresh, such as gitleaks' [extend] or targetRules, needs a change to
// the matcher first.
type ruleFile struct {
	global *allowlistConfig
	rules  []ruleConfig
}

type ruleConfig struct {
	id, regex, path string
	entropy         float64
	secretGroup     int
	keywords        []string
	allowlists      []allowlistConfig
}

type allowlistConfig struct {
	condition, regexTarget    string
	regexes, paths, stopwords []string
}

type overrideConfig struct {
	regex, path string
}

var (
	topKeys       = []string{"title", "minVersion", "allowlist", "rules"}
	ruleKeys      = []string{"id", "description", "regex", "path", "entropy", "secretGroup", "keywords", "allowlists"}
	allowlistKeys = []string{"description", "condition", "regexTarget", "regexes", "paths", "stopwords"}
	overrideKeys  = []string{"id", "reason", "regex", "path"}
	// The values of an allowlist's condition and regexTarget that the
	// matcher knows. "" is the default of each: OR, and the secret.
	conditions   = []string{"", "OR", "AND"}
	regexTargets = []string{"", "secret", "match", "line"}
)

// checkKeys fails on the first key of table that isn't in known, in
// sorted order so the error is stable.
func checkKeys(table map[string]any, known []string, where string) error {
	keys := make([]string, 0, len(table))
	for k := range table {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(known, k) {
			return rulesInvalid("%s: unknown key %q", where, k)
		}
	}
	return nil
}

func readRuleFile(doc map[string]any) (ruleFile, error) {
	var out ruleFile
	if err := checkKeys(doc, topKeys, "the rule file"); err != nil {
		return out, err
	}
	for _, k := range []string{"title", "minVersion"} {
		if _, err := optString(doc, k, "the rule file"); err != nil {
			return out, err
		}
	}
	if raw, ok := doc["allowlist"]; ok {
		t, ok := raw.(map[string]any)
		if !ok {
			return out, rulesInvalid("the rule file: allowlist isn't a table")
		}
		a, err := readAllowlist(t, "the global allowlist")
		if err != nil {
			return out, err
		}
		out.global = &a
	}
	tables, err := optTables(doc, "rules", "the rule file")
	if err != nil {
		return out, err
	}
	for i, t := range tables {
		r, err := readRule(t, i)
		if err != nil {
			return out, err
		}
		out.rules = append(out.rules, r)
	}
	return out, nil
}

func readRule(t map[string]any, index int) (ruleConfig, error) {
	var r ruleConfig
	id, err := optString(t, "id", "a rule")
	if err != nil {
		return r, err
	}
	if id == "" {
		return r, rulesInvalid("rule %d of the file has no id", index+1)
	}
	where := "rule " + id
	r.id = id
	if err := checkKeys(t, ruleKeys, where); err != nil {
		return r, err
	}
	if _, err := optString(t, "description", where); err != nil {
		return r, err
	}
	if r.regex, err = optString(t, "regex", where); err != nil {
		return r, err
	}
	if r.path, err = optString(t, "path", where); err != nil {
		return r, err
	}
	if r.entropy, err = optFloat(t, "entropy", where); err != nil {
		return r, err
	}
	if r.secretGroup, err = optInt(t, "secretGroup", where); err != nil {
		return r, err
	}
	if r.keywords, err = optStrings(t, "keywords", where); err != nil {
		return r, err
	}
	tables, err := optTables(t, "allowlists", where)
	if err != nil {
		return r, err
	}
	for _, at := range tables {
		a, err := readAllowlist(at, where)
		if err != nil {
			return r, err
		}
		r.allowlists = append(r.allowlists, a)
	}
	return r, nil
}

func readAllowlist(t map[string]any, where string) (allowlistConfig, error) {
	var a allowlistConfig
	var err error
	if err = checkKeys(t, allowlistKeys, where+", allowlist"); err != nil {
		return a, err
	}
	if _, err = optString(t, "description", where); err != nil {
		return a, err
	}
	if a.condition, err = optString(t, "condition", where); err != nil {
		return a, err
	}
	if !slices.Contains(conditions, a.condition) {
		return a, rulesInvalid("%s: unknown allowlist condition %q", where, a.condition)
	}
	if a.regexTarget, err = optString(t, "regexTarget", where); err != nil {
		return a, err
	}
	if !slices.Contains(regexTargets, a.regexTarget) {
		return a, rulesInvalid("%s: unknown allowlist regexTarget %q", where, a.regexTarget)
	}
	if a.regexes, err = optStrings(t, "regexes", where); err != nil {
		return a, err
	}
	if a.paths, err = optStrings(t, "paths", where); err != nil {
		return a, err
	}
	if a.stopwords, err = optStrings(t, "stopwords", where); err != nil {
		return a, err
	}
	return a, nil
}

// readOverrides reads overrides.toml: a list of [[overrides]], keyed by
// rule ID.
func readOverrides(doc map[string]any) (map[string]overrideConfig, error) {
	if err := checkKeys(doc, []string{"overrides"}, "the overrides"); err != nil {
		return nil, err
	}
	tables, err := optTables(doc, "overrides", "the overrides")
	if err != nil {
		return nil, err
	}
	out := map[string]overrideConfig{}
	for _, t := range tables {
		id, ov, err := readOverride(t)
		if err != nil {
			return nil, err
		}
		if _, dup := out[id]; dup {
			return nil, rulesInvalid("override %s: the ID is there twice", id)
		}
		out[id] = ov
	}
	return out, nil
}

func readOverride(t map[string]any) (string, overrideConfig, error) {
	var ov overrideConfig
	id, err := optString(t, "id", "an override")
	if err != nil {
		return "", ov, err
	}
	if id == "" {
		return "", ov, rulesInvalid("an override has no id")
	}
	where := "override " + id
	if err := checkKeys(t, overrideKeys, where); err != nil {
		return "", ov, err
	}
	reason, err := optString(t, "reason", where)
	if err != nil {
		return "", ov, err
	}
	if strings.TrimSpace(reason) == "" {
		return "", ov, rulesInvalid("%s: it has no reason", where)
	}
	if ov.regex, err = optString(t, "regex", where); err != nil {
		return "", ov, err
	}
	if ov.path, err = optString(t, "path", where); err != nil {
		return "", ov, err
	}
	if ov.regex == "" && ov.path == "" {
		return "", ov, rulesInvalid("%s: it sets neither regex nor path", where)
	}
	return id, ov, nil
}

func optString(t map[string]any, key, where string) (string, error) {
	raw, ok := t[key]
	if !ok {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", rulesInvalid("%s: %s isn't a string", where, key)
	}
	return s, nil
}

func optFloat(t map[string]any, key, where string) (float64, error) {
	switch v := t[key].(type) {
	case nil:
		return 0, nil
	case float64:
		return v, nil
	case int64:
		return float64(v), nil
	default:
		return 0, rulesInvalid("%s: %s isn't a number", where, key)
	}
}

func optInt(t map[string]any, key, where string) (int, error) {
	switch v := t[key].(type) {
	case nil:
		return 0, nil
	case int64:
		if v < 0 || v > 1<<16 {
			return 0, rulesInvalid("%s: %s is out of range", where, key)
		}
		return int(v), nil
	default:
		return 0, rulesInvalid("%s: %s isn't an integer", where, key)
	}
}

func optStrings(t map[string]any, key, where string) ([]string, error) {
	raw, ok := t[key]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, rulesInvalid("%s: %s isn't a list", where, key)
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		s, ok := v.(string)
		if !ok {
			return nil, rulesInvalid("%s: %s holds a value that isn't a string", where, key)
		}
		out = append(out, s)
	}
	return out, nil
}

func optTables(t map[string]any, key, where string) ([]map[string]any, error) {
	raw, ok := t[key]
	if !ok {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, rulesInvalid("%s: %s isn't a list of tables", where, key)
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, rulesInvalid("%s: %s holds a value that isn't a table", where, key)
		}
		out = append(out, m)
	}
	return out, nil
}
