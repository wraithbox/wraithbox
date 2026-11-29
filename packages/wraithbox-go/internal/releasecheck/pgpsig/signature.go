package pgpsig

import (
	"crypto"
	"encoding/binary"
	"errors"
	"fmt"
)

// The values of the one signature form this package reads (RFC 9580,
// sections 5.2 and 9).
const (
	sigVersion    = 4
	sigBinary     = 0x00 // a signature of a binary document
	algoRSA       = 1    // RSA (Encrypt or Sign)
	hashSHA256    = 8
	hashSHA512    = 10
	fprVersion    = 4
	fprLen        = 20
	sigHeaderLen  = 6 // version, type, key and hash algorithms, hashed area length
	keyIDLen      = 8
	createdLen    = 4
	subCreated    = 2
	subIssuerID   = 16
	subIssuerFpr  = 33
	subCritical   = 0x80
	subTypeMask   = 0x7f
	hashLeftBytes = 2
)

// Signature is one v4 RSA signature of a binary document.
type Signature struct {
	// Hash is SHA-256 or SHA-512.
	Hash crypto.Hash
	// Fingerprint is the v4 fingerprint of the issuer, from the hashed
	// area.
	Fingerprint [fprLen]byte

	hashed   []byte // the body from the version to the end of the hashed area
	hashLeft [hashLeftBytes]byte
	value    []byte // the RSA signature, without leading zeros
}

// ParseSignature reads b, the dearmored bytes of a detached signature,
// which must be exactly one signature packet: version 4, type 0x00 (a
// binary document), RSA, SHA-256 or SHA-512, and an issuer fingerprint
// subpacket in the hashed area.
//
// The hashed area may hold only one signature creation time, one v4
// issuer fingerprint and one issuer key ID, which must be the low 64 bits
// of the fingerprint. Another subpacket there could change what the
// signature means, such as an expiry, and is refused. The unhashed area
// isn't signed: its subpackets are read for their form and then ignored,
// and a critical one is refused (RFC 9580, section 5.2.3.7).
func ParseSignature(b []byte) (*Signature, error) {
	p, rest, err := nextPacket(b)
	if err != nil {
		return nil, err
	}
	if p.tag != tagSignature {
		return nil, fmt.Errorf("signature: packet tag %d, not a signature (2)", p.tag)
	}
	if len(rest) != 0 {
		return nil, fmt.Errorf("signature: %d bytes after the signature packet", len(rest))
	}
	return parseSignatureBody(p.body)
}

func parseSignatureBody(body []byte) (*Signature, error) {
	// The version comes first, because the layout after it depends on
	// it: a v3 signature would fail on its field lengths instead.
	if len(body) > 0 && body[0] != sigVersion {
		return nil, fmt.Errorf("signature: version %d, not 4", body[0])
	}
	r := &reader{b: body}
	version, typ, algo, hash := r.byte(), r.byte(), r.byte(), r.byte()
	hashedArea := r.bytes(r.uint16())
	unhashedArea := r.bytes(r.uint16())
	left := r.bytes(hashLeftBytes)
	value := r.mpi()
	r.end("signature")
	if r.err != nil {
		return nil, r.err
	}
	s := &Signature{hashed: body[:sigHeaderLen+len(hashedArea)], value: value}
	copy(s.hashLeft[:], left)
	switch {
	case version != sigVersion:
		return nil, fmt.Errorf("signature: version %d, not 4", version)
	case typ != sigBinary:
		return nil, fmt.Errorf("signature: type %#02x, not a binary document (0x00)", typ)
	case algo != algoRSA:
		return nil, fmt.Errorf("signature: key algorithm %d, not RSA (1)", algo)
	}
	switch hash {
	case hashSHA256:
		s.Hash = crypto.SHA256
	case hashSHA512:
		s.Hash = crypto.SHA512
	default:
		return nil, fmt.Errorf("signature: hash algorithm %d, not SHA-256 (8) or SHA-512 (10)", hash)
	}
	if err := s.readHashed(hashedArea); err != nil {
		return nil, err
	}
	err := subpackets(unhashedArea, func(typ byte, critical bool, _ []byte) error {
		if critical {
			return fmt.Errorf("signature: critical subpacket %d in the unhashed area", typ)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// readHashed reads the hashed area's subpackets into s.
func (s *Signature) readHashed(area []byte) error {
	seen := map[byte]bool{}
	var keyID []byte
	err := subpackets(area, func(typ byte, _ bool, data []byte) error {
		if seen[typ] {
			return fmt.Errorf("signature: two subpackets of type %d in the hashed area", typ)
		}
		seen[typ] = true
		id, err := s.hashedSubpacket(typ, data)
		if id != nil {
			keyID = id
		}
		return err
	})
	switch {
	case err != nil:
		return err
	case !seen[subCreated]:
		return errors.New("signature: no creation time in the hashed area")
	case !seen[subIssuerFpr]:
		return errors.New("signature: no issuer fingerprint in the hashed area")
	case keyID != nil && string(keyID) != string(s.Fingerprint[fprLen-keyIDLen:]):
		return fmt.Errorf("signature: issuer key ID %X isn't the fingerprint's", keyID)
	}
	return nil
}

// hashedSubpacket checks one subpacket of the hashed area against the
// three types it may hold, and reads the issuer fingerprint into s. It
// returns the issuer key ID, when the subpacket is one.
func (s *Signature) hashedSubpacket(typ byte, data []byte) ([]byte, error) {
	switch typ {
	case subCreated:
		if len(data) != createdLen {
			return nil, fmt.Errorf("signature: a creation time of %d bytes", len(data))
		}
	case subIssuerFpr:
		if len(data) != 1+fprLen || data[0] != fprVersion {
			return nil, errors.New("signature: an issuer fingerprint that isn't v4")
		}
		copy(s.Fingerprint[:], data[1:])
	case subIssuerID:
		if len(data) != keyIDLen {
			return nil, fmt.Errorf("signature: an issuer key ID of %d bytes", len(data))
		}
		return data, nil
	default:
		return nil, fmt.Errorf("signature: subpacket %d in the hashed area", typ)
	}
	return nil, nil
}

// subpackets calls f with each subpacket of area (RFC 9580, section
// 5.2.3.7): its type without the critical bit, the critical bit, and its
// data. It stops at f's first error.
func subpackets(area []byte, f func(typ byte, critical bool, data []byte) error) error {
	for len(area) > 0 {
		n, off, err := subpacketLength(area)
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New("signature: a subpacket with no type")
		}
		size, err := fits(n, len(area)-off, "signature: a subpacket")
		if err != nil {
			return err
		}
		sp := area[off : off+size]
		if err := f(sp[0]&subTypeMask, sp[0]&subCritical != 0, sp[1:]); err != nil {
			return err
		}
		area = area[off+size:]
	}
	return nil
}

// subpacketLength reads a subpacket length, which counts the type byte.
func subpacketLength(b []byte) (uint32, int, error) {
	switch l0 := b[0]; {
	case l0 < 192:
		return uint32(l0), 1, nil
	case l0 < 255:
		if len(b) < 2 {
			return 0, 0, errors.New("signature: a two-byte subpacket length cut short")
		}
		return (uint32(l0)-192)<<8 + uint32(b[1]) + 192, 2, nil
	default:
		if len(b) < 5 {
			return 0, 0, errors.New("signature: a five-byte subpacket length cut short")
		}
		return binary.BigEndian.Uint32(b[1:5]), 5, nil
	}
}
