package riskpath

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// packageDiff names a changed `packageManager`, a changed `bin` and the
// changed `scripts` keys, as many as fit in the detail, with the number
// of the rest. corepack fetches and runs the package manager that
// `packageManager` names, as the go command does a go.mod `toolchain`
// line (SEC03-no-host-exec). npm reads the
// exact keys, and the last of duplicates, which is what a map of the
// top-level object gives. encoding/json's struct fields would match
// keys in any case.
func packageDiff(old, cur []byte) (string, bool) {
	a, okA := packageFields(old)
	b, okB := packageFields(cur)
	switch {
	case !okA:
		return "old package.json is not a JSON object with a scripts object", true
	case !okB:
		return "package.json is not a JSON object with a scripts object", true
	}
	var scripts []string
	for name, v := range b.scripts {
		if w, ok := a.scripts[name]; !ok || w != v {
			scripts = append(scripts, "scripts."+name)
		}
	}
	for name := range a.scripts {
		if _, ok := b.scripts[name]; !ok {
			scripts = append(scripts, "scripts."+name+" (removed)")
		}
	}
	sort.Strings(scripts)
	var changed []string
	// packageManager and bin come first, so no number of scripts pushes
	// them out.
	if a.packageManager != b.packageManager {
		changed = append(changed, "packageManager")
	}
	if a.bin != b.bin {
		changed = append(changed, "bin")
	}
	changed = append(changed, scripts...)
	if len(changed) == 0 {
		return "", false
	}
	return list("changed ", changed, len(changed), maxBody), true
}

type packageInfo struct {
	scripts        map[string]string // compact JSON of each value
	bin            string            // compact JSON
	packageManager string            // compact JSON
}

// packageFields reads the scripts, bin and packageManager of a
// package.json. Empty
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
	info.packageManager = compact(top["packageManager"])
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

// maxGoLines is the cap of each side of a go.mod detail. Two sides and
// the words around them fit in maxBody.
const maxGoLines = 56

// goModDiff shows the `go` and `toolchain` lines of both sides when they
// differ. A changed toolchain line makes the go command fetch and run
// that toolchain.
func goModDiff(old, cur []byte) (string, bool) {
	a, b := goLines(old), goLines(cur)
	if a == b {
		return "", false
	}
	return "go and toolchain lines " + clip(quoteEmpty(a), maxGoLines) + " -> " + clip(quoteEmpty(b), maxGoLines), true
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
