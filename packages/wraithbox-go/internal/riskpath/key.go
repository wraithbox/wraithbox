package riskpath

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// key returns p in the form the rules and the collision check compare
// (S08-09-risky-changes, "How paths are matched"). It is at least as
// broad as the name comparison of APFS, HFS+ and NTFS, so two paths
// that one of them opens as the same file get the same key. Each
// component is keyed on its own, by keyComp.
func key(p string) string {
	comps := strings.Split(p, "/")
	for i, c := range comps {
		comps[i] = keyComp(c)
	}
	return strings.Join(comps, "/")
}

// keyComp returns one path component in key form:
//
//   - invalid UTF-8 becomes U+FFFD, so the rest of the path still
//     matches;
//   - the code points HFS+ ignores in names are dropped (the list git's
//     is_hfs_dotgit uses);
//   - each code point of the NFD form is mapped to the lower case of
//     its upper case, so MAKEFILE, Makefile and Makefıle (dotless
//     i) compare alike;
//   - the result is fully case folded, as APFS compares names, so the
//     ligature in Makeﬁle becomes "fi" and ß becomes "ss",
//     and is then put in NFC;
//   - trailing dots and spaces are dropped, as Windows does.
func keyComp(c string) string {
	d := norm.NFD.String(strings.ToValidUTF8(c, string(utf8.RuneError)))
	var b strings.Builder
	b.Grow(len(d))
	for _, r := range d {
		if hfsIgnorable(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(unicode.ToUpper(r)))
	}
	folded := norm.NFC.String(cases.Fold().String(b.String()))
	return strings.TrimRight(folded, ". ")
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

// pathProblem returns why p is not a path git can put in a tree or is
// in a form a Windows host reads as another name, or "" when it is
// neither. A path with a problem is flagged with RuleUnparseablePath
// and still matched against the other rules.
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
		if problem := windowsForm(c); problem != "" {
			return problem
		}
	}
	if hasEmptyComponent(key(p)) {
		return "path has a component of only dots and spaces"
	}
	return ""
}

// windowsForm returns why NTFS may read component c as another name:
// a backslash separates components, a colon names a stream, and a
// tilde before a digit may be an 8.3 short name such as GITMOD~1. The
// key doesn't map these forms to the names they stand for, so they are
// flagged instead (S08-09-risky-changes, "How paths are matched").
func windowsForm(c string) string {
	switch {
	case strings.ContainsRune(c, '\\'):
		return "path has a backslash, a Windows separator"
	case strings.ContainsRune(c, ':'):
		return "path has a colon, a Windows stream separator"
	}
	for i := 0; i+1 < len(c); i++ {
		if c[i] == '~' && c[i+1] >= '0' && c[i+1] <= '9' {
			return "path has a tilde before a digit, a Windows short name"
		}
	}
	return ""
}

// hasEmptyComponent reports whether a path in key form has an empty
// component, which a component of only dots and spaces becomes.
func hasEmptyComponent(k string) bool {
	return slices.Contains(strings.Split(k, "/"), "")
}
