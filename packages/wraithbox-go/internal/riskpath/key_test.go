package riskpath

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// asciiFold has to agree with foldComp on every code point: where it
// gives a fold, foldComp gives that fold, and where it gives none,
// foldComp gives something outside ASCII. A dot composes with no code
// point that follows it, which the globs of the rules rely on
// (TestNameKeyMatchesAsKey).
func TestASCIIFoldIsFoldComp(t *testing.T) {
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		s, ok := asciiFold(r)
		got := foldComp("a" + string(r) + "a")
		switch {
		case ok && got != "a"+s+"a":
			t.Errorf("asciiFold(%U) = %q, and foldComp gives %q", r, s, got)
		case !ok && isASCII(got):
			t.Errorf("asciiFold(%U) gives no fold, and foldComp gives the ASCII %q", r, got)
		}
		if dotted := foldComp("." + string(r) + "a"); !strings.HasPrefix(dotted, ".") && dotted != "a" {
			t.Errorf("a dot before %U folds to %q", r, dotted)
		}
	}
}

// nameKey replaces what is outside ASCII, and the rules still match as
// they match the key. That holds for a name, which is ASCII and
// compared as a whole. For a glob it needs the star to have a dot, or
// nothing, on each side: a letter beside the star could be the start of
// a letter with an accent in the key and a plain letter in nameKey.
func TestNameKeyMatchesAsKey(t *testing.T) {
	for _, r := range nameRules {
		for _, n := range slices.Concat(r.names, r.dirs, r.globs) {
			if !isASCII(n) {
				t.Errorf("%s: the name %q is not ASCII", r.rule, n)
			}
		}
		for _, g := range r.globs {
			if !dottedStar(g) {
				t.Errorf("%s: the glob %q is not one star with a dot or nothing on each side", r.rule, g)
			}
		}
	}
	for _, p := range []string{
		"Makeﬁle", "MAKEFILE", "makefile.", "Makefıle", "café/Makefile", "café/.ENVRC", "x/.env.é",
		".env.́", "é.mk", "x.mḱ", "x.ḿk", "mise.é.toml", "misé.x.toml", ".github\u200d/workflows/a",
		".git\u200chub/workflows/a", "Kubernetes/RaKefile", "straße/JUſTFILE", "bad\xff/.envrc", "\xff.mk", ". /Makefile",
	} {
		nameKeyAgrees(t, p)
	}
}

// dottedStar reports whether a glob is literals around one star that
// has a dot or nothing on each side.
func dottedStar(g string) bool {
	before, after, found := strings.Cut(g, "*")
	if !found || strings.ContainsAny(before+after, "*?[\\") {
		return false
	}
	return (before == "" || strings.HasSuffix(before, ".")) && (after == "" || strings.HasPrefix(after, "."))
}

// nameKeyAgrees fails the test when the rules give nameKey(p) another
// result than the key of p, or nameComp is wrong about a component.
func nameKeyAgrees(t *testing.T, p string) {
	t.Helper()
	k, n := key(p), nameKey(p)
	if a, b := matchKey(k), matchKey(n); !reflect.DeepEqual(a, b) {
		t.Fatalf("%q: rules %v by its key %q, and %v by nameKey %q", p, a, k, b, n)
	}
	if a, b := leadingRules(k), leadingRules(n); !reflect.DeepEqual(a, b) {
		t.Fatalf("%q: leading rules %v by its key %q, and %v by nameKey %q", p, a, k, b, n)
	}
	ra, oka := manifestRule(k)
	rb, okb := manifestRule(n)
	if ra != rb || oka != okb {
		t.Fatalf("%q: manifest rule %q by its key, and %q by nameKey", p, ra, rb)
	}
	if hasEmptyComponent(k) != hasEmptyComponent(n) {
		t.Fatalf("%q: empty component in one of its key %q and nameKey %q", p, k, n)
	}
	for c := range strings.SplitSeq(p, "/") {
		got, exact := nameComp(c)
		switch full := foldComp(c); {
		case exact && got != full:
			t.Fatalf("component %q: nameComp gives %q as its key, and foldComp %q", c, got, full)
		case !exact && isASCII(full):
			t.Fatalf("component %q: nameComp says its key is not ASCII, and foldComp gives %q", c, full)
		}
	}
}

// FuzzNameKey is the differential property of the fast match
// (S08-09-risky-changes, "Limits"): for any path, the rules give
// nameKey, which costs one pass and no budget, the result they give the
// key with every component folded in full.
func FuzzNameKey(f *testing.F) {
	for _, r := range nameRules {
		for _, n := range slices.Concat(r.names, r.dirs, r.globs) {
			f.Add("d/" + strings.ToUpper(n) + "/x")
			f.Add(ligatures.Replace(n) + "́")
			f.Add(strings.ReplaceAll(n, "*", "é\u200d"))
		}
	}
	f.Add("Kſıǅᾳͅ/café/.envrc. ")
	f.Add("package.json\u200c/GO.MOD ./\xff")
	f.Fuzz(func(t *testing.T, p string) {
		if len(p) > 4*MaxPath {
			return
		}
		nameKeyAgrees(t, p)
	})
}
