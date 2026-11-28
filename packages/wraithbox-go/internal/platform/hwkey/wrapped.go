package hwkey

import (
	"bytes"
	"fmt"
)

// The structure of a Secure Enclave P-256 key's wrapped form, its token
// object ID, as Generate gives it. Restore refuses a form with another
// structure or encoding before it calls Security.framework
// (S09-06-ca-keys, "Restore"): Wraith Box only passes the Secure Enclave
// forms with the exact structure and encoding that Generate gives. The
// reader doesn't check the bytes of the key fields bid, pub, wk, kid and
// rkm, only their sizes. The reader is pure Go with no build tags, so its tests run on every OS.
//
// The form is in the exact encoding Generate gives, which is close to
// DER: BOOLEAN true is 0x01, and the fields of a SET aren't in DER's
// order.
//
//	OCTET STRING
//	  SET
//	    SEQUENCE { UTF8String "rk", SET { the fields of rkFields } }
//	    edForm
//
// Each field of rk is a SEQUENCE { UTF8String name, value }, in the
// order of rkFields. Lengths are definite and minimal, each element
// fills its parent exactly, and nothing follows the last one.

// The DER tags the wrapped form uses.
const (
	tagBoolean     = 0x01
	tagInteger     = 0x02
	tagOctetString = 0x04
	tagUTF8String  = 0x0c
	tagSequence    = 0x30
	tagSet         = 0x31
)

// rkField is one named field of rk: its tag, its exact length, and, for
// a fixed field, its exact value.
type rkField struct {
	name string
	tag  byte
	size int
	// value is the field's only accepted content, or nil when any
	// content of size bytes is accepted.
	value []byte
}

// rkFields are the fields of rk, in their order. The pinned integer
// values are those Generate gave on a Mac with a Secure Enclave.
var rkFields = []rkField{
	{name: "bid", tag: tagOctetString, size: 4},
	{name: "pub", tag: tagOctetString, size: 65},
	{name: "rko", tag: tagInteger, size: 1, value: []byte{0}},
	{name: "kt", tag: tagInteger, size: 1, value: []byte{4}},
	{name: "wk", tag: tagOctetString, size: 40},
	{name: "bc", tag: tagInteger, size: 1, value: []byte{9}},
	{name: "kv", tag: tagInteger, size: 1, value: []byte{2}},
	{name: "kid", tag: tagOctetString, size: 16},
	{name: "rkm", tag: tagOctetString, size: 32},
}

// edForm is the whole "ed" element of every key Generate makes: its
// access control "acl", with each of its five operation flags true.
// Restore compares it byte for byte.
var edForm = []byte{
	tagSequence, 0x42,
	tagUTF8String, 0x02, 'e', 'd',
	tagSet, 0x3c,
	tagSequence, 0x3a,
	tagUTF8String, 0x03, 'a', 'c', 'l',
	tagSet, 0x33,
	tagSequence, 0x08, tagUTF8String, 0x03, 'o', 'c', 'k', tagBoolean, 0x01, 0x01,
	tagSequence, 0x09, tagUTF8String, 0x04, 'o', 'd', 'e', 'l', tagBoolean, 0x01, 0x01,
	tagSequence, 0x09, tagUTF8String, 0x04, 'o', 's', 'g', 'n', tagBoolean, 0x01, 0x01,
	tagSequence, 0x07, tagUTF8String, 0x02, 'o', 'a', tagBoolean, 0x01, 0x01,
	tagSequence, 0x08, tagUTF8String, 0x03, 'o', 'k', 'd', tagBoolean, 0x01, 0x01,
}

// checkWrapped returns nil when wrapped has the exact structure and
// encoding of a wrapped form Generate gives, and an error that names the first thing that differs
// otherwise. It reads wrapped and never changes it.
func checkWrapped(wrapped []byte) error {
	outer, err := only(wrapped, tagOctetString, "outer octet string")
	if err != nil {
		return err
	}
	set, err := only(outer, tagSet, "set")
	if err != nil {
		return err
	}
	r := derReader{rest: set}
	fields, err := r.named("rk", tagSet)
	if err != nil {
		return err
	}
	if err := checkFields(fields); err != nil {
		return err
	}
	if !bytes.Equal(r.rest, edForm) {
		return unexpected("ed")
	}
	return nil
}

// checkFields checks the content of rk's SET against rkFields.
func checkFields(content []byte) error {
	r := derReader{rest: content}
	for _, f := range rkFields {
		v, err := r.named(f.name, f.tag)
		if err != nil {
			return err
		}
		if len(v) != f.size {
			return unexpected("size of " + f.name)
		}
		if f.value != nil && !bytes.Equal(v, f.value) {
			return unexpected("value of " + f.name)
		}
	}
	if len(r.rest) != 0 {
		return unexpected("field after rkm")
	}
	return nil
}

// unexpected is the error of a refused wrapped form. It names what
// differs, and holds no bytes of the form.
func unexpected(what string) error {
	return fmt.Errorf("wrapped form: unexpected %s", what)
}

// only reads b as one element of tag, with nothing after it, and
// returns its content.
func only(b []byte, tag byte, what string) ([]byte, error) {
	r := derReader{rest: b}
	content, err := r.next(tag, what)
	if err != nil {
		return nil, err
	}
	if len(r.rest) != 0 {
		return nil, unexpected("bytes after " + what)
	}
	return content, nil
}

// derReader reads DER elements one after another. rest is what is left
// to read.
type derReader struct {
	rest []byte
}

// next reads one element, which must have tag, and returns its content.
func (r *derReader) next(tag byte, what string) ([]byte, error) {
	if len(r.rest) < 2 {
		return nil, unexpected("end before " + what)
	}
	if r.rest[0] != tag {
		return nil, unexpected("tag of " + what)
	}
	n, size, ok := derLength(r.rest[1:])
	if !ok {
		return nil, unexpected("length of " + what)
	}
	start := 1 + size
	if n > len(r.rest)-start {
		return nil, unexpected("end inside " + what)
	}
	content := r.rest[start : start+n]
	r.rest = r.rest[start+n:]
	return content, nil
}

// named reads a SEQUENCE that holds a UTF8String with name and then one
// element of tag, and nothing else, and returns that element's content.
func (r *derReader) named(name string, tag byte) ([]byte, error) {
	seq, err := r.next(tagSequence, name)
	if err != nil {
		return nil, err
	}
	s := derReader{rest: seq}
	got, err := s.next(tagUTF8String, "name of "+name)
	if err != nil {
		return nil, err
	}
	if string(got) != name {
		return nil, unexpected("name in place of " + name)
	}
	v, err := s.next(tag, name)
	if err != nil {
		return nil, err
	}
	if len(s.rest) != 0 {
		return nil, unexpected("bytes after " + name)
	}
	return v, nil
}

// derLength decodes the definite DER length at the start of b, in its
// minimal encoding and below 65536, and returns it and the number of
// bytes it took. ok is false for an indefinite length, one that isn't
// minimal, one of more than two bytes, and one that b cuts short.
func derLength(b []byte) (n, size int, ok bool) {
	switch {
	case len(b) == 0:
		return 0, 0, false
	case b[0] < 0x80:
		return int(b[0]), 1, true
	case b[0] == 0x81 && len(b) >= 2 && b[1] >= 0x80:
		return int(b[1]), 2, true
	case b[0] == 0x82 && len(b) >= 3 && b[1] != 0:
		return int(b[1])<<8 | int(b[2]), 3, true
	}
	return 0, 0, false
}
