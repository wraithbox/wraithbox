package riskpath

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// The flagger compares paths in key form (S08-09-risky-changes, "How
// paths are matched"). The key of a path is the key of each of its
// components, so it has as many components as the path. foldComp gives
// the key of a component of any bytes, and is slow. nameComp gives the
// same key in one pass for a component that folds to ASCII, which every
// name of the rules does, so matching a path against the rules never
// folds (nameKey).

// nameKey returns p in the form the rules match: each component is its
// key where that is ASCII, and otherwise its key with every code point
// outside ASCII replaced by U+FFFD. The rules give the two forms the
// same result, since every name of a rule is ASCII, and a glob has
// only ASCII around its star (TestNameKeyMatchesAsKey, FuzzNameKey).
// The cost is one pass over p.
func nameKey(p string) string {
	if isPlain(p) {
		return p
	}
	comps := strings.Split(p, "/")
	for i, c := range comps {
		comps[i], _ = nameComp(c)
	}
	return strings.Join(comps, "/")
}

// isPlain reports whether p is its own key: ASCII with no upper case
// letter and no component that ends in a dot or a space.
func isPlain(p string) bool {
	last := byte('/')
	for i := range len(p) {
		c := p[i]
		switch {
		case c >= utf8.RuneSelf, c >= 'A' && c <= 'Z':
			return false
		case c == '/' && (last == '.' || last == ' '):
			return false
		}
		last = c
	}
	return last != '.' && last != ' '
}

// nameComp returns the key of component c when every code point of c
// folds to ASCII or to nothing, and exact is then true. For any other
// component it returns the form nameKey describes, which is not a key.
func nameComp(c string) (k string, exact bool) {
	if isASCII(c) {
		return strings.TrimRight(strings.ToLower(c), ". "), true
	}
	var b strings.Builder
	b.Grow(len(c))
	exact = true
	// A byte that isn't UTF-8 ranges as U+FFFD, which is what foldComp
	// makes of it.
	for _, r := range c {
		s, ok := asciiFold(r)
		if !ok {
			exact = false
			s = string(utf8.RuneError)
		}
		b.WriteString(s)
	}
	return strings.TrimRight(b.String(), ". "), exact
}

// asciiFold returns what foldComp makes of r when that is ASCII or
// nothing. TestASCIIFoldIsFoldComp checks the list against foldComp for
// every code point.
func asciiFold(r rune) (string, bool) {
	switch {
	case r >= 'A' && r <= 'Z':
		return string(r + 'a' - 'A'), true
	case r < utf8.RuneSelf:
		return string(r), true
	case hfsIgnorable(r):
		return "", true
	}
	s, ok := asciiFolds[r]
	return s, ok
}

// asciiFolds are the code points outside ASCII that foldComp turns into
// ASCII.
var asciiFolds = map[rune]string{
	'\u00df': "ss", '\u1e9e': "ss", // sharp s
	'\u0131': "i", // dotless i
	'\u017f': "s", // long s
	'\u212a': "k", // Kelvin sign
	'\u037e': ";", // Greek question mark
	'\u1fef': "`", // Greek varia
	'\ufb00': "ff", '\ufb01': "fi", '\ufb02': "fl", '\ufb03': "ffi", '\ufb04': "ffl",
	'\ufb05': "st", '\ufb06': "st",
}

func isASCII(c string) bool {
	for i := range len(c) {
		if c[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// foldComp returns the key of one path component. It is at least as
// broad as the name comparison of APFS, HFS+ and NTFS, so two names
// that one of them opens as the same file get the same key.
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
//
// It costs stepsPerFoldByte for each byte of c, so the callers fold
// through a folder, which has a budget, and only components that
// longName passes.
func foldComp(c string) string {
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

// MaxName is the most UTF-16 code units a path component has on a
// host: the limit of HFS+ and NTFS, and APFS allows fewer. A longer
// component can't be opened on any of them, so the flagger doesn't
// fold it: it flags the path instead (S08-09-risky-changes, "Limits").
const MaxName = 255

// longName reports whether component c has more than MaxName UTF-16
// code units. It reads at most the first MaxName+1 code points.
func longName(c string) bool {
	if len(c) <= MaxName {
		return false
	}
	units := 0
	for _, r := range c {
		units++
		if r >= 0x10000 {
			units++
		}
		if units > MaxName {
			return true
		}
	}
	return false
}

// hasLongName reports whether a component of p is a longName.
func hasLongName(p string) bool {
	if len(p) <= MaxName {
		return false
	}
	for c := range strings.SplitSeq(p, "/") {
		if longName(c) {
			return true
		}
	}
	return false
}

// longNameProblem is the detail of a path with a longName.
const longNameProblem = "a component longer than 255 UTF-16 units, which no host opens"

// pathProblem returns why p, whose nameKey is name, is not a path git
// can put in a tree or is in a form a Windows host reads as another
// name, or "" when it is neither. A path with a problem is flagged with
// RuleUnparseablePath and still matched against the other rules.
func pathProblem(p, name string) string {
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
		if form := windowsForm(c); form != "" {
			return "path has " + form
		}
	}
	if hasEmptyComponent(name) {
		return "path has a component of only dots and spaces"
	}
	return ""
}

// windowsForm returns how NTFS may read component c as another name:
// a backslash separates components, a colon names a stream, and a
// tilde before a digit may be an 8.3 short name such as GITMOD~1. The
// key doesn't map these forms to the names they stand for, so they are
// flagged instead (S08-09-risky-changes, "How paths are matched").
func windowsForm(c string) string {
	switch {
	case strings.ContainsRune(c, '\\'):
		return "a backslash, a Windows separator"
	case strings.ContainsRune(c, ':'):
		return "a colon, a Windows stream separator"
	}
	for i := 0; i+1 < len(c); i++ {
		if c[i] == '~' && c[i+1] >= '0' && c[i+1] <= '9' {
			return "a tilde before a digit, a Windows short name"
		}
	}
	return ""
}

// hasEmptyComponent reports whether a path in key form, or in the form
// of nameKey, has an empty component, which a component of only dots
// and spaces becomes.
func hasEmptyComponent(k string) bool {
	return slices.Contains(strings.Split(k, "/"), "")
}
