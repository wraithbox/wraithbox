package riskpath

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// content flags what only a file's content shows (S08-09-risky-changes,
// "How the flagger reads a change"): the `scripts` and `bin` of a
// package.json, and the `go` and `toolchain` lines of a go.mod. A side
// that can't be read or parsed is flagged, never taken as unchanged.
func (c *checker) content(ch Change, add func(Rule, string)) {
	k := key(ch.Path)
	base := k[strings.LastIndexByte(k, '/')+1:]
	var rule Rule
	var diff func(old, cur []byte) (string, bool)
	switch base {
	case "package.json":
		rule, diff = RulePackageScripts, packageDiff
	case "go.mod":
		rule, diff = RuleToolchain, goModDiff
	default:
		return
	}
	var old []byte
	if ch.OldMode == ModeFile || ch.OldMode == ModeExec {
		b, problem := c.blob(ch.OldID, MaxManifest)
		if problem != "" {
			add(rule, "old content "+problem)
			return
		}
		old = b
	}
	cur, problem := c.blob(ch.NewID, MaxManifest)
	if problem != "" {
		add(rule, "content "+problem)
		return
	}
	if d, changed := diff(old, cur); changed {
		add(rule, d)
	}
}

// packageDiff names the changed `scripts` keys and a changed `bin`.
// npm reads the exact keys, and the last of duplicates, which is what a
// map of the top-level object gives. encoding/json's struct fields
// would match keys in any case.
func packageDiff(old, cur []byte) (string, bool) {
	a, okA := packageFields(old)
	b, okB := packageFields(cur)
	switch {
	case !okA:
		return "old package.json is not a JSON object with a scripts object", true
	case !okB:
		return "package.json is not a JSON object with a scripts object", true
	}
	var changed []string
	for name, v := range b.scripts {
		if w, ok := a.scripts[name]; !ok || w != v {
			changed = append(changed, "scripts."+name)
		}
	}
	for name := range a.scripts {
		if _, ok := b.scripts[name]; !ok {
			changed = append(changed, "scripts."+name+" (removed)")
		}
	}
	sort.Strings(changed)
	if a.bin != b.bin {
		changed = append(changed, "bin")
	}
	if len(changed) == 0 {
		return "", false
	}
	return "changed " + strings.Join(changed, ", "), true
}

type packageInfo struct {
	scripts map[string]string // compact JSON of each value
	bin     string            // compact JSON
}

// packageFields reads the scripts and bin of a package.json. Empty
// content is a file that doesn't exist on that side.
func packageFields(b []byte) (packageInfo, bool) {
	info := packageInfo{scripts: map[string]string{}}
	if len(b) == 0 {
		return info, true
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return info, false
	}
	info.bin = compact(top["bin"])
	raw, ok := top["scripts"]
	if !ok || string(raw) == "null" {
		return info, true
	}
	var scripts map[string]json.RawMessage
	if json.Unmarshal(raw, &scripts) != nil {
		return info, false
	}
	for name, v := range scripts {
		info.scripts[name] = compact(v)
	}
	return info, true
}

func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

// goModDiff shows the `go` and `toolchain` lines of both sides when they
// differ. A changed toolchain line makes the go command fetch and run
// that toolchain.
func goModDiff(old, cur []byte) (string, bool) {
	a, b := goLines(old), goLines(cur)
	if a == b {
		return "", false
	}
	return "go and toolchain lines " + quoteEmpty(a) + " -> " + quoteEmpty(b), true
}

// parens spaces out parentheses, which the go.mod lexer reads as tokens
// of their own.
var parens = strings.NewReplacer("(", " ( ", ")", " ) ")

// goLines returns the `go` and `toolchain` lines of a go.mod, with the
// lines of a block of either kind, should the go command ever accept
// one.
func goLines(b []byte) string {
	var keep []string
	inBlock := false
	for line := range strings.SplitSeq(string(b), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(parens.Replace(line))
		switch {
		case inBlock:
			keep = append(keep, strings.Join(f, " "))
			inBlock = len(f) == 0 || f[0] != ")"
		case len(f) > 0 && (f[0] == "go" || f[0] == "toolchain"):
			keep = append(keep, strings.Join(f, " "))
			inBlock = len(f) > 1 && f[1] == "("
		}
	}
	return strings.Join(keep, "; ")
}

func quoteEmpty(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
