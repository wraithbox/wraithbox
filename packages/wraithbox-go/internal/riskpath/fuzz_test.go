package riskpath

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// fuzzModes are the modes a fuzzed change picks from, by a byte.
var fuzzModes = []Mode{ModeNone, ModeFile, ModeExec, ModeLink, ModeGitlink, 0o100664, 0o040000}

// fuzzInput decodes a list of changes and tree entries from data. Each
// record is a mode byte pair and three NUL-terminated fields: the path,
// the old ID and the new ID. A record whose first mode byte is odd is a
// tree entry instead. An ID is also its own blob content, so the
// fuzzer controls link targets and manifests through it. The tree is
// never nil, so the fuzzer explores what a tree adds.
func fuzzInput(data []byte) Input {
	in := Input{Tree: []Entry{}}
	for len(data) >= 2 {
		m0, m1 := data[0], data[1]
		data = data[2:]
		var f [3]string
		for i := range f {
			field, rest, _ := bytes.Cut(data, []byte{0})
			f[i], data = string(field), rest
		}
		oldMode := fuzzModes[int(m0>>1)%len(fuzzModes)]
		newMode := fuzzModes[int(m1)%len(fuzzModes)]
		if m0&1 == 1 {
			in.Tree = append(in.Tree, Entry{Path: f[0], Mode: newMode, ID: f[2]})
			continue
		}
		in.Changes = append(in.Changes, Change{Path: f[0], OldMode: oldMode, NewMode: newMode, OldID: f[1], NewID: f[2]})
	}
	return in
}

// capReader is a Reader whose blob is its ID. It fails the test when
// asked for more than the larger cap, and returns errors for IDs that
// start with "!" and too much for IDs that start with "+", against the
// Reader's contract, to check that the flagger enforces the cap itself.
// failed records that a read returned no usable content.
type capReader struct {
	t      *testing.T
	failed bool
}

func (r *capReader) read(id string, limit int) ([]byte, error) {
	if limit > MaxManifest || limit <= 0 {
		r.t.Fatalf("read of %q with limit %d, over the cap %d", id, limit, MaxManifest)
	}
	switch {
	case strings.HasPrefix(id, "!"):
		r.failed = true
		return nil, errFuzzRead
	case strings.HasPrefix(id, "+"):
		r.failed = true
		return bytes.Repeat([]byte(id), limit/len(id)+1), nil
	case len(id) > limit:
		r.failed = true
		return nil, ErrTooLarge
	}
	return []byte(id), nil
}

var errFuzzRead = errors.New("fuzz read error")

// ligatures are letter pairs and the code point that APFS's full case
// folding turns into them.
var ligatures = strings.NewReplacer("fi", "\ufb01", "fl", "\ufb02", "ss", "\u00df", "st", "\ufb06")

// variant returns p with the case of each rune changed by the bits of
// sel, with letter pairs written as ligatures when bit 41 is set, in
// NFC or NFD form. Invalid UTF-8 bytes are kept as they are.
func variant(p string, sel uint64) string {
	var b strings.Builder
	for i, w := 0, 0; i < len(p); i += w {
		r, n := utf8.DecodeRuneInString(p[i:])
		w = n
		if r == utf8.RuneError && n == 1 {
			b.WriteByte(p[i])
			continue
		}
		switch sel & 3 {
		case 1:
			r = unicode.ToUpper(r)
		case 2:
			r = unicode.ToLower(r)
		}
		sel = sel>>2 | sel<<62
		b.WriteRune(r)
	}
	s := b.String()
	if sel&(1<<41) != 0 {
		s = ligatures.Replace(s)
	}
	if sel&(1<<40) != 0 {
		return norm.NFD.String(s)
	}
	return norm.NFC.String(s)
}

// FuzzRiskPath checks the properties of #696 and of the first review
// of #966:
//
//   - Check doesn't panic on any input, and no content read asks for
//     more than the size cap;
//   - the result doesn't depend on the order of the changes and the
//     tree;
//   - a read that fails, and a path that isn't UTF-8, always gives a
//     flag;
//   - one more tree entry never takes a (path, rule) flag away, short
//     of a cap on following links;
//   - a case, ligature or normalization variant of a flagged path gets
//     the same rules.
func FuzzRiskPath(f *testing.F) {
	rec := func(m0, m1 byte, fields ...string) []byte {
		return append([]byte{m0, m1}, []byte(strings.Join(fields, "\x00")+"\x00")...)
	}
	f.Add(rec(2, 1, "Makefile", "", "a"), uint64(1), uint8(0))
	f.Add(rec(0, 3, ".claude", "", "cfg"), uint64(0x5555), uint8(1))
	f.Add(append(rec(1, 3, ".claude", "", "cfg"), rec(0, 1, "cfg/settings.json", "", "x")...), uint64(7), uint8(2))
	f.Add(rec(0, 4, "sub", "", "ab"), uint64(0), uint8(0))
	f.Add(rec(0, 4, "sub", "", ""), uint64(0), uint8(0))
	f.Add(rec(2, 1, "package.json", `{"scripts":{"a":"b"}}`, `{"scripts":{"a":"c"}}`), uint64(2), uint8(0))
	f.Add(rec(2, 1, "go.mod", "go 1.21", "+go 1.22"), uint64(2), uint8(0))
	f.Add(rec(0, 3, "a/x", "", "../../up"), uint64(0), uint8(0))
	f.Add(rec(0, 1, "\u212a\u017f\u0131\u01c5\u1fb3\u0345/caf\u00e9/.envrc", "", "x"), uint64(0x9a5f), uint8(0))
	f.Add(rec(0, 1, "bad\xff/.GITHUB/workflows/x", "", "x"), uint64(9), uint8(0))
	f.Add(append(rec(0, 1, "Src/a", "", "x"), rec(0, 1, "src/b", "", "y")...), uint64(9), uint8(3))
	f.Add(rec(0, 1, ".cargo/config.toml", "", "x"), uint64(1<<41), uint8(0))
	f.Add(append(rec(1, 3, "package.json", "", "!x"), rec(2, 1, "data/pkg", "", "+n")...), uint64(1<<41|1<<40), uint8(5))
	f.Add(append(rec(0, 3, ".github", "", "gh"), rec(1, 1, "gh/workflows/x.yml", "", "y")...), uint64(3), uint8(6))
	f.Fuzz(func(t *testing.T, data []byte, sel uint64, rot uint8) {
		in := fuzzInput(data)
		r := &capReader{t: t}
		in.Read = r.read
		got := Check(in)

		failClosed(t, in, got, r.failed)
		sameForOrder(t, in, got, rot)
		if len(in.Changes) == 0 {
			return
		}
		moreTree(t, in, got, Entry{Path: variant(in.Changes[0].Path, sel>>3), Mode: fuzzModes[int(rot)%len(fuzzModes)], ID: in.Changes[0].NewID})
		sameForVariant(t, in.Changes[0], sel, r.read)
	})
}

// failClosed checks that a failed read, and a path that isn't UTF-8,
// give a flag.
func failClosed(t *testing.T, in Input, got []Group, failed bool) {
	t.Helper()
	if failed && len(got) == 0 {
		t.Fatalf("a read failed and nothing is flagged: %v", in)
	}
	for _, ch := range in.Changes {
		if !utf8.ValidString(ch.Path) && len(rulesOf(got, ch.Path)) == 0 && !overAll(got) {
			t.Fatalf("%q isn't UTF-8 and isn't flagged: %v", ch.Path, got)
		}
	}
}

// overAll reports whether Check flagged the whole input as over a
// limit, with no flag for any one path.
func overAll(got []Group) bool {
	return len(got) == 1 && len(got[0].Flags) == 1 && got[0].Flags[0].Path == ""
}

// sameForOrder checks that the result doesn't depend on the order of
// the input.
func sameForOrder(t *testing.T, in Input, got []Group, rot uint8) {
	t.Helper()
	shuffled := in
	shuffled.Changes = rotate(in.Changes, int(rot))
	shuffled.Tree = rotate(in.Tree, int(rot)/2)
	if again := Check(shuffled); !reflect.DeepEqual(got, again) {
		t.Fatalf("order changed the result:\n%v\n%v", got, again)
	}
}

// moreTree checks that adding e to the tree keeps every (path, rule)
// flag, unless the larger input hits the cap on following links, which
// stops matching early and is flagged itself.
func moreTree(t *testing.T, in Input, got []Group, e Entry) {
	t.Helper()
	more := in
	more.Tree = append(append([]Entry{}, in.Tree...), e)
	bigger := Check(more)
	for _, g := range bigger {
		for _, f := range g.Flags {
			if strings.Contains(f.Detail, "more than") {
				return
			}
		}
	}
	for _, g := range got {
		for _, f := range g.Flags {
			if !flagged(bigger, f.Path, f.Rule) {
				t.Fatalf("tree entry %+v took away %s on %q:\n%v\n%v", e, f.Rule, f.Path, got, bigger)
			}
		}
	}
}

// sameForVariant checks that a case, ligature or normalization variant
// of a single flagged path gets the same rules (#70).
func sameForVariant(t *testing.T, ch Change, sel uint64, read Reader) {
	t.Helper()
	one := Input{Changes: []Change{ch}, Tree: []Entry{}, Read: read}
	want := rulesOf(Check(one), ch.Path)
	v := variant(ch.Path, sel)
	if len(want) == 0 || len(ch.Path) > MaxPath/2 || len(v) > MaxPath/2 {
		return
	}
	one.Changes[0].Path = v
	if g := rulesOf(Check(one), v); !reflect.DeepEqual(g, want) {
		t.Fatalf("%q has rules %v, its variant %q has %v", ch.Path, want, v, g)
	}
}

// rotate returns a copy of s rotated by n, reversed when n is odd. A nil
// s stays nil.
func rotate[T any](s []T, n int) []T {
	if s == nil {
		return nil
	}
	out := make([]T, len(s))
	if len(s) == 0 {
		return out
	}
	for i := range s {
		j := (i + n) % len(s)
		if n%2 == 1 {
			j = len(s) - 1 - j
		}
		out[j] = s[i]
	}
	return out
}
