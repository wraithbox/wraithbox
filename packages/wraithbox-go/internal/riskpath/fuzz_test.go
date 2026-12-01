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
// fuzzer controls link targets and manifests through it.
func fuzzInput(data []byte) Input {
	var in Input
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
type capReader struct {
	t *testing.T
}

func (r *capReader) read(id string, limit int) ([]byte, error) {
	if limit > MaxManifest || limit <= 0 {
		r.t.Fatalf("read of %q with limit %d, over the cap %d", id, limit, MaxManifest)
	}
	switch {
	case strings.HasPrefix(id, "!"):
		return nil, errFuzzRead
	case strings.HasPrefix(id, "+"):
		return bytes.Repeat([]byte(id), limit/len(id)+1), nil
	case len(id) > limit:
		return nil, ErrTooLarge
	}
	return []byte(id), nil
}

var errFuzzRead = errors.New("fuzz read error")

// variant returns p with the case of each rune changed by the bits of
// sel, in NFC or NFD form. Invalid UTF-8 bytes are kept as they are.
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
	if sel&(1<<40) != 0 {
		return norm.NFD.String(b.String())
	}
	return norm.NFC.String(b.String())
}

// FuzzRiskPath checks the properties of #696: Check doesn't panic on any
// input, a case or normalization variant of a flagged path gets the
// same rules, the result doesn't depend on the order of the changes and
// the tree, and no content read asks for more than the size cap.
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
	f.Fuzz(func(t *testing.T, data []byte, sel uint64, rot uint8) {
		in := fuzzInput(data)
		r := &capReader{t: t}
		in.Read = r.read
		got := Check(in)

		// The result doesn't depend on the order of the input.
		shuffled := in
		shuffled.Changes = rotate(in.Changes, int(rot))
		shuffled.Tree = rotate(in.Tree, int(rot)/2)
		if again := Check(shuffled); !reflect.DeepEqual(got, again) {
			t.Fatalf("order changed the result:\n%v\n%v", got, again)
		}

		// A case or normalization variant of a single flagged path
		// gets the same rules (#70).
		if len(in.Changes) == 0 {
			return
		}
		one := Input{Changes: in.Changes[:1], Read: r.read}
		p := one.Changes[0].Path
		want := rulesOf(Check(one), p)
		if len(want) == 0 {
			return
		}
		v := variant(p, sel)
		one.Changes = []Change{one.Changes[0]}
		one.Changes[0].Path = v
		if g := rulesOf(Check(one), v); !reflect.DeepEqual(g, want) {
			t.Fatalf("%q has rules %v, its variant %q has %v", p, want, v, g)
		}
	})
}

// rotate returns a copy of s rotated by n, reversed when n is odd.
func rotate[T any](s []T, n int) []T {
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
