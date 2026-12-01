package riskpath

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// key returns p in the form the rules and the collision check compare
// (S08-09-risky-changes, "How paths are matched"). It is broader than
// any one file system, so two paths that one host file system sees as
// the same file always get the same key:
//
//   - invalid UTF-8 becomes U+FFFD, so the rest of the path still
//     matches;
//   - the code points HFS+ ignores in names are dropped (the list git's
//     is_hfs_dotgit uses);
//   - each code point of the NFD form is mapped to the lower case of
//     its upper case, so MAKEFILE, Makefile and Makef\u0131le (dotless i)
//     all compare alike, and the result is NFC;
//   - trailing dots and spaces of each component are dropped, as
//     Windows does.
func key(p string) string {
	d := norm.NFD.String(strings.ToValidUTF8(p, string(utf8.RuneError)))
	var b strings.Builder
	b.Grow(len(d))
	for _, r := range d {
		if hfsIgnorable(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(unicode.ToUpper(r)))
	}
	comps := strings.Split(norm.NFC.String(b.String()), "/")
	for i, c := range comps {
		comps[i] = strings.TrimRight(c, ". ")
	}
	return strings.Join(comps, "/")
}

// hfsIgnorable reports the code points HFS+ drops when it compares
// names, as git lists them in utf8.c (CVE-2014-9390).
func hfsIgnorable(r rune) bool {
	switch {
	case r >= 0x200c && r <= 0x200f,
		r >= 0x202a && r <= 0x202e,
		r >= 0x206a && r <= 0x206f,
		r == 0xfeff:
		return true
	}
	return false
}

// pathProblem returns why p is not a path git can put in a tree, or ""
// when it is one. A path with a problem is flagged with
// RuleUnparseablePath and still matched against the other rules.
func pathProblem(p string) string {
	switch {
	case p == "":
		return "empty path"
	case !utf8.ValidString(p):
		return "path is not UTF-8"
	case strings.IndexByte(p, 0) >= 0:
		return "path has a NUL byte"
	}
	for c := range strings.SplitSeq(p, "/") {
		if c == "" || c == "." || c == ".." {
			return "path has an empty, . or .. component"
		}
	}
	if hasEmptyComponent(key(p)) {
		return "path has a component of only dots and spaces"
	}
	return ""
}

// hasEmptyComponent reports whether a path in key form has an empty
// component, which a component of only dots and spaces becomes.
func hasEmptyComponent(k string) bool {
	return slices.Contains(strings.Split(k, "/"), "")
}
