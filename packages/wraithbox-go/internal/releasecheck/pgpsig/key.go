package pgpsig

import (
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // the v4 fingerprint is SHA-1 by definition (RFC 9580, section 5.5.4.2). Trust comes from Verify's RSA check with the compiled-in key
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
)

// The bounds of the RSA keys this package takes.
const (
	minKeyBits  = 2048
	keyVersion  = 4
	fprPrefix   = 0x99
	maxExponent = 1<<31 - 1
	// maxKeyBody is the most the fingerprint's two-byte length holds.
	maxKeyBody = 0xFFFF
)

// PublicKey is a v4 RSA primary key and its fingerprint.
type PublicKey struct {
	RSA         *rsa.PublicKey
	Fingerprint [fprLen]byte
}

// ParsePublicKey reads the primary key from an armored public key block:
// its first packet, which must be a v4 RSA public key of at least 2048
// bits. The packets after it, the user ID and the self-signatures, are
// not read. The key is compiled into Wraith Box, so they carry nothing
// the check uses (S14-01-install, "Check").
func ParsePublicKey(armored []byte) (*PublicKey, error) {
	b, err := Dearmor(armored, TypePublicKey)
	if err != nil {
		return nil, err
	}
	p, _, err := nextPacket(b)
	if err != nil {
		return nil, err
	}
	body := p.body
	if p.tag != tagPublicKey {
		return nil, fmt.Errorf("key: packet tag %d, not a public key (6)", p.tag)
	}
	r := &reader{b: body}
	version := r.byte()
	r.bytes(createdLen)
	algo := r.byte()
	n, e := r.mpi(), r.mpi()
	r.end("key")
	switch {
	case r.err != nil:
		return nil, r.err
	case version != keyVersion:
		return nil, fmt.Errorf("key: version %d, not 4", version)
	case algo != algoRSA:
		return nil, fmt.Errorf("key: algorithm %d, not RSA (1)", algo)
	}
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n)}
	exp := new(big.Int).SetBytes(e)
	if pub.N.BitLen() < minKeyBits {
		return nil, fmt.Errorf("key: %d bits, fewer than %d", pub.N.BitLen(), minKeyBits)
	}
	if !exp.IsInt64() || exp.Int64() > maxExponent || exp.Int64() < 3 || exp.Bit(0) == 0 {
		return nil, errors.New("key: the exponent isn't an odd number from 3 to 2^31-1")
	}
	pub.E = int(exp.Int64())
	fpr, err := fingerprint(body)
	if err != nil {
		return nil, err
	}
	return &PublicKey{RSA: pub, Fingerprint: fpr}, nil
}

// fingerprint is the v4 fingerprint of a key packet's body: SHA-1 over
// 0x99, the body's two-byte length, and the body (RFC 9580, section
// 5.5.4.2). A body longer than the length holds is refused.
func fingerprint(body []byte) ([fprLen]byte, error) {
	var fpr [fprLen]byte
	n := len(body)
	if n > maxKeyBody {
		return fpr, fmt.Errorf("key: a body of %d bytes, more than %d", n, maxKeyBody)
	}
	h := sha1.New() //nolint:gosec // the v4 fingerprint, as above
	h.Write(binary.BigEndian.AppendUint16([]byte{fprPrefix}, uint16(n)))
	h.Write(body)
	copy(fpr[:], h.Sum(nil))
	return fpr, nil
}
