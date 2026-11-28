package hwkey

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
)

// The tests of checkWrapped. They are pure Go and call no key store:
// every changed form goes to the reader only.

// generatedHex is a wrapped form that Generate gave on the maintainer's
// Mac on 2026-11-28, of a throwaway key that was never restored, used or
// saved.
const generatedHex = "048201403182013c3081f50c02726b3181ee300b0c0362696404042b833e6b" +
	"30480c037075620441045c2394b6722013a94ae22f14fd150ca33c1bdd504402be6a" +
	"80191e2218df7fb9d9f87439a1807adb74c85f4515dfa80a08b151047030b44118b8" +
	"e950273b2edd30080c03726b6f02010030070c026b74020104302e0c02776b0428af" +
	"9715ab76116c129ff2c3b5132b2663db537e8cfbdec4b92af3abba3b7e60b988d0db" +
	"4d1551e7f130070c02626302010930070c026b7602010230170c036b696404105bc6" +
	"db4b9ea846378bd4dcc8b11efb9830270c03726b6d0420f331dba2e40c3e22ccd160" +
	"beef1ffc7fa97039f217449d571ebf4ad6ba8ab02b30420c026564313c303a0c0361" +
	"636c313330080c036f636b01010130090c046f64656c01010130090c046f73676e01" +
	"010130070c026f6101010130080c036f6b64010101"

// generated returns a new copy of the wrapped form of generatedHex.
func generated(tb testing.TB) []byte {
	tb.Helper()
	b, err := hex.DecodeString(generatedHex)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// The offsets of the generated form: where ed starts, and the content
// of each field of rk that holds key bytes, which any key may change.
const edOffset = 256

var keyBytes = [][2]int{
	{27, 31},   // bid
	{40, 105},  // pub
	{132, 172}, // wk
	{199, 215}, // kid
	{224, 256}, // rkm
}

// testField is a field of rk as a test builds it.
type testField struct {
	name  string
	tag   byte
	value []byte
	// long encodes the value's length in a long form that isn't minimal.
	long bool
}

// tlv encodes one DER element with a minimal length.
func tlv(tag byte, parts ...[]byte) []byte {
	content := slices.Concat(parts...)
	n := len(content)
	switch {
	case n < 0x80:
		return slices.Concat([]byte{tag, byte(n)}, content)
	case n < 0x100:
		return slices.Concat([]byte{tag, 0x81, byte(n)}, content)
	default:
		return slices.Concat([]byte{tag, 0x82, byte(n >> 8), byte(n)}, content)
	}
}

// tlvLong encodes one DER element of less than 256 bytes with a length
// one byte longer than its minimal form.
func tlvLong(tag byte, parts ...[]byte) []byte {
	content := slices.Concat(parts...)
	if len(content) < 0x80 {
		return slices.Concat([]byte{tag, 0x81, byte(len(content))}, content)
	}
	return slices.Concat([]byte{tag, 0x82, 0, byte(len(content))}, content)
}

// field encodes f as the SEQUENCE of a field of rk.
func (f testField) encode() []byte {
	value := tlv(f.tag, f.value)
	if f.long {
		value = tlvLong(f.tag, f.value)
	}
	return tlv(tagSequence, tlv(tagUTF8String, []byte(f.name)), value)
}

// form is a wrapped form as a test builds it, from its parts. extra
// bytes go after the last element at their level.
type form struct {
	fields     []testField
	ed         []byte
	fieldsTail []byte
	rkTail     []byte
	setTail    []byte
	outerTail  []byte
}

// generatedForm returns the parts of the generated form.
func generatedForm(tb testing.TB) form {
	tb.Helper()
	g := generated(tb)
	r := derReader{rest: g[18:edOffset]}
	var fields []testField
	for _, f := range rkFields {
		v, err := r.named(f.name, f.tag)
		if err != nil {
			tb.Fatalf("field %s of the generated form: %v", f.name, err)
		}
		fields = append(fields, testField{name: f.name, tag: f.tag, value: slices.Clone(v)})
	}
	return form{fields: fields, ed: slices.Clone(g[edOffset:])}
}

// encode returns the form's bytes.
func (f form) encode() []byte {
	var fields [][]byte
	for _, fd := range f.fields {
		fields = append(fields, fd.encode())
	}
	fields = append(fields, f.fieldsTail)
	rk := tlv(tagSequence, tlv(tagUTF8String, []byte("rk")), tlv(tagSet, fields...), f.rkTail)
	return tlv(tagOctetString, tlv(tagSet, rk, f.ed, f.setTail), f.outerTail)
}

// withField returns a copy of f whose field name is replaced by fd.
func (f form) withField(name string, fd testField) form {
	f.fields = slices.Clone(f.fields)
	for i := range f.fields {
		if f.fields[i].name == name {
			f.fields[i] = fd
		}
	}
	return f
}

// fieldValue returns a copy of the generated field name with value v.
func (f form) fieldValue(name string, v []byte) form {
	i := slices.IndexFunc(f.fields, func(fd testField) bool { return fd.name == name })
	fd := f.fields[i]
	fd.value = v
	return f.withField(name, fd)
}

// TestWrappedGenerated: the reader takes the generated form, and the
// test's encoder gives the same bytes from its parts, so the cases that
// change one part change nothing else.
func TestWrappedGenerated(t *testing.T) {
	g := generated(t)
	if err := checkWrapped(g); err != nil {
		t.Fatalf("checkWrapped of the generated form: %v", err)
	}
	if got := generatedForm(t).encode(); !bytes.Equal(got, g) {
		t.Fatalf("the parts encode to\n%x\nwant\n%x", got, g)
	}
	if !bytes.Equal(g[edOffset:], edForm) {
		t.Fatalf("the generated form's ed is\n%x\nwant edForm\n%x", g[edOffset:], edForm)
	}
}

// changedByte returns a copy of b with the byte at i set to v.
func changedByte(b []byte, i int, v byte) []byte {
	c := slices.Clone(b)
	c[i] = v
	return c
}

// wrappedCase is one form that checkWrapped must refuse.
type wrappedCase struct {
	name    string
	wrapped []byte
}

// lengthCases changes the length byte of an element at each level by
// one each way: the outer octet string, the set, rk, its name and its
// set, a field, its name and its value, ed, its set, and the set of acl.
func lengthCases(g []byte) []wrappedCase {
	var cases []wrappedCase
	for _, l := range []struct {
		name   string
		offset int
	}{
		{"outer", 3},
		{"set", 7},
		{"rk", 10},
		{"rk name", 12},
		{"rk set", 17},
		{"bid", 19},
		{"bid name", 21},
		{"bid value", 26},
		{"pub value", 39},
		{"rkm value", 223},
		{"ed", 257},
		{"ed set", 263},
		{"acl set", 272},
	} {
		cases = append(cases,
			wrappedCase{"length of " + l.name + " short", changedByte(g, l.offset, g[l.offset]-1)},
			wrappedCase{"length of " + l.name + " long", changedByte(g, l.offset, g[l.offset]+1)})
	}
	return cases
}

// encodingCases are forms that a DER reader that isn't strict would
// take: a length that isn't minimal or isn't definite, and a wrong tag.
func encodingCases(g []byte, f form) []wrappedCase {
	bid := f.fields[0]
	bidLong := bid
	bidLong.long = true
	bidTag := bid
	bidTag.tag = tagUTF8String
	edLong := f
	edLong.ed = tlvLong(tagSequence, edForm[2:])
	edIndefinite := f
	edIndefinite.ed = slices.Concat([]byte{tagSequence, 0x80}, edForm[2:], []byte{0, 0})
	return []wrappedCase{
		{"long-form length of ed", edLong.encode()},
		{"indefinite length of ed", edIndefinite.encode()},
		{"long-form length of bid", f.withField("bid", bidLong).encode()},
		{"long-form length of the outer octet string", slices.Concat([]byte{tagOctetString, 0x83, 0, 0x01, 0x40}, g[4:])},
		// rk's length 0xf5 as 0x82 0x00 0xf5, with its parents' lengths
		// one longer to match.
		{"long-form length of rk", slices.Concat([]byte{
			tagOctetString, 0x82, 0x01, 0x41,
			tagSet, 0x82, 0x01, 0x3d,
			tagSequence, 0x82, 0x00, 0xf5,
		}, g[11:])},
		{"tag of the outer octet string", changedByte(g, 0, tagSequence)},
		{"tag of the set", changedByte(g, 4, tagSequence)},
		{"tag of rk", changedByte(g, 8, tagSet)},
		{"tag of rk's name", changedByte(g, 11, 0x13)},
		{"tag of bid", f.withField("bid", bidTag).encode()},
		{"tag of ed", changedByte(g, edOffset, tagSet)},
	}
}

// fieldCases change the fields of rk: a name, the order, a field more
// or less, a size and a fixed value.
func fieldCases(f form) []wrappedCase {
	swapped := f
	swapped.fields = slices.Clone(f.fields)
	swapped.fields[0], swapped.fields[1] = swapped.fields[1], swapped.fields[0]
	extra := f
	extra.fields = append(slices.Clone(f.fields), testField{name: "ext", tag: tagOctetString, value: []byte{1}})
	repeated := f
	repeated.fields = append(slices.Clone(f.fields), f.fields[len(f.fields)-1])
	noKid := f
	noKid.fields = slices.DeleteFunc(slices.Clone(f.fields), func(fd testField) bool { return fd.name == "kid" })
	noRkm := f
	noRkm.fields = slices.Clone(f.fields[:len(f.fields)-1])
	renamed := f.fields[0]
	renamed.name = "bix"
	return []wrappedCase{
		{"name of bid", f.withField("bid", renamed).encode()},
		{"name of rk", changedByte(f.encode(), 14, 'x')},
		{"bid and pub swapped", swapped.encode()},
		{"a field after rkm", extra.encode()},
		{"rkm twice", repeated.encode()},
		{"no kid", noKid.encode()},
		{"no rkm", noRkm.encode()},
		{"bid of 5 bytes", f.fieldValue("bid", make([]byte, 5)).encode()},
		{"pub of 64 bytes", f.fieldValue("pub", make([]byte, 64)).encode()},
		{"wk of 41 bytes", f.fieldValue("wk", make([]byte, 41)).encode()},
		{"kid of 15 bytes", f.fieldValue("kid", make([]byte, 15)).encode()},
		{"rkm of 33 bytes", f.fieldValue("rkm", make([]byte, 33)).encode()},
		{"rko 1", f.fieldValue("rko", []byte{1}).encode()},
		{"kt 3", f.fieldValue("kt", []byte{3}).encode()},
		{"bc 8", f.fieldValue("bc", []byte{8}).encode()},
		{"kv 3", f.fieldValue("kv", []byte{3}).encode()},
		{"kt of 2 bytes", f.fieldValue("kt", []byte{0, 4}).encode()},
	}
}

// tailCases add bytes, change ed, and cut the form short.
func tailCases(g []byte, f form) []wrappedCase {
	element := []byte{tagInteger, 0x01, 0x00}
	fieldsTail, rkTail, setTail, outerTail := f, f, f, f
	fieldsTail.fieldsTail = element
	rkTail.rkTail = element
	setTail.setTail = element
	outerTail.outerTail = element
	cases := []wrappedCase{
		{"ock false", changedByte(g, 282, 0)},
		{"okd false", changedByte(g, len(g)-1, 0)},
		{"name of ed", changedByte(g, edOffset+4, 'x')},
		{"name of acl", changedByte(g, edOffset+12, 'x')},
		{"an element after rk's fields", fieldsTail.encode()},
		{"an element after rk", rkTail.encode()},
		{"an element after ed", setTail.encode()},
		{"an element after the set", outerTail.encode()},
		{"a byte after the form", append(slices.Clone(g), 0)},
	}
	for _, n := range []int{0, 1, 2, 3, 4, 8, 11, 18, 100, edOffset, edOffset + 2, len(g) - 1} {
		cases = append(cases, wrappedCase{fmt.Sprintf("cut at %d", n), g[:n]})
	}
	return cases
}

// TestWrappedRefused: checkWrapped refuses each form that differs from
// the structure of the generated one, and says what differs.
func TestWrappedRefused(t *testing.T) {
	g := generated(t)
	f := generatedForm(t)
	cases := slices.Concat(lengthCases(g), encodingCases(g, f), fieldCases(f), tailCases(g, f))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if bytes.Equal(tc.wrapped, g) {
				t.Fatal("the case is the generated form")
			}
			err := checkWrapped(tc.wrapped)
			if err == nil {
				t.Fatalf("checkWrapped took\n%x", tc.wrapped)
			}
			t.Log(err)
		})
	}
}

// TestWrappedKeyBytes: any bytes in bid, pub, wk, kid and rkm are
// taken. The reader doesn't check them.
func TestWrappedKeyBytes(t *testing.T) {
	g := generated(t)
	for _, r := range keyBytes {
		c := slices.Clone(g)
		for i := r[0]; i < r[1]; i++ {
			c[i] ^= 0xff
		}
		if err := checkWrapped(c); err != nil {
			t.Errorf("checkWrapped with bytes %d to %d changed: %v", r[0], r[1], err)
		}
	}
}

// FuzzWrappedForm: checkWrapped never panics and never changes its
// input, and a form it takes has the generated form's structure: the same
// length, the same ed, and the same bytes outside the key bytes.
func FuzzWrappedForm(f *testing.F) {
	g := generated(f)
	f.Add(g)
	f.Add(g[:edOffset])
	f.Add(append(slices.Clone(g), 0))
	f.Fuzz(func(t *testing.T, wrapped []byte) {
		before := slices.Clone(wrapped)
		err := checkWrapped(wrapped)
		if !bytes.Equal(before, wrapped) {
			t.Fatal("checkWrapped changed its input")
		}
		if err != nil {
			return
		}
		if len(wrapped) != len(g) || !bytes.Equal(wrapped[edOffset:], edForm) {
			t.Fatalf("checkWrapped took a form of another structure:\n%x", wrapped)
		}
		masked, want := slices.Clone(wrapped), slices.Clone(g)
		for _, r := range keyBytes {
			clear(masked[r[0]:r[1]])
			clear(want[r[0]:r[1]])
		}
		if !bytes.Equal(masked, want) {
			t.Fatalf("checkWrapped took a form of another structure:\n%x", wrapped)
		}
	})
}
