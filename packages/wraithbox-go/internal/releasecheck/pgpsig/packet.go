package pgpsig

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
)

// The packet tags this package reads (RFC 9580, section 5).
const (
	tagSignature = 2
	tagPublicKey = 6
)

// nextPacket reads the packet at the start of b, in the old or the new
// format (RFC 9580, section 4.2), and returns its tag, its body and the
// bytes after it. It refuses a partial body length and the old format's
// indeterminate length: a signature or key packet never has either.
func nextPacket(b []byte) (tag byte, body, rest []byte, err error) {
	if len(b) == 0 {
		return 0, nil, nil, errors.New("packet: no bytes")
	}
	h := b[0]
	if h&0x80 == 0 {
		return 0, nil, nil, fmt.Errorf("packet: header byte %#02x has no top bit", h)
	}
	var n uint64
	var off int
	if h&0x40 != 0 {
		tag = h & 0x3f
		n, off, err = newLength(b[1:])
	} else {
		tag = (h >> 2) & 0x0f
		n, off, err = oldLength(h&3, b[1:])
	}
	if err != nil {
		return 0, nil, nil, err
	}
	off++ // the header byte
	if n > uint64(len(b)-off) {
		return 0, nil, nil, fmt.Errorf("packet: a body of %d bytes, and %d left", n, len(b)-off)
	}
	end := off + int(n)
	return tag, b[off:end], b[end:], nil
}

// newLength reads a new-format body length (RFC 9580, section 4.2.1).
func newLength(b []byte) (uint64, int, error) {
	if len(b) < 1 {
		return 0, 0, errors.New("packet: no length")
	}
	switch l0 := b[0]; {
	case l0 < 192:
		return uint64(l0), 1, nil
	case l0 < 224:
		if len(b) < 2 {
			return 0, 0, errors.New("packet: a two-byte length cut short")
		}
		return (uint64(l0)-192)<<8 + uint64(b[1]) + 192, 2, nil
	case l0 == 255:
		if len(b) < 5 {
			return 0, 0, errors.New("packet: a five-byte length cut short")
		}
		return uint64(binary.BigEndian.Uint32(b[1:5])), 5, nil
	default:
		return 0, 0, errors.New("packet: a partial body length")
	}
}

// oldLength reads an old-format body length of length type lt (RFC 9580,
// section 4.2.2).
func oldLength(lt byte, b []byte) (uint64, int, error) {
	size := map[byte]int{0: 1, 1: 2, 2: 4}[lt]
	if size == 0 {
		return 0, 0, errors.New("packet: an indeterminate length")
	}
	if len(b) < size {
		return 0, 0, errors.New("packet: a length cut short")
	}
	var n uint64
	for _, c := range b[:size] {
		n = n<<8 | uint64(c)
	}
	return n, size, nil
}

// reader reads the fields of a packet body. The first read past the end
// sets err, and every read after it returns zero values.
type reader struct {
	b   []byte
	err error
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n > len(r.b) {
		r.err = fmt.Errorf("packet: a field of %d bytes, and %d left", n, len(r.b))
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) byte() byte {
	v := r.bytes(1)
	if v == nil {
		return 0
	}
	return v[0]
}

func (r *reader) uint16() int {
	v := r.bytes(2)
	if v == nil {
		return 0
	}
	return int(binary.BigEndian.Uint16(v))
}

// mpi reads a multiprecision integer (RFC 9580, section 3.2): a bit
// count, then the bytes. The bit count must be exact, so the first byte
// isn't zero.
func (r *reader) mpi() []byte {
	n := r.uint16()
	v := r.bytes((n + 7) / 8)
	if r.err != nil {
		return nil
	}
	if n == 0 {
		r.err = errors.New("packet: an MPI of zero bits")
		return nil
	}
	if got := 8*(len(v)-1) + bits.Len8(v[0]); got != n {
		r.err = fmt.Errorf("packet: an MPI of %d bits says %d", got, n)
		return nil
	}
	return v
}

// end sets err when bytes are left.
func (r *reader) end(what string) {
	if r.err == nil && len(r.b) != 0 {
		r.err = fmt.Errorf("packet: %d bytes after the %s", len(r.b), what)
	}
}
