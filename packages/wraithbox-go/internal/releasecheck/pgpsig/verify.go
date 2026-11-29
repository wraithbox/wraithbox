package pgpsig

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"fmt"
	"hash"
)

// v4 trailer bytes (RFC 9580, section 5.2.4).
const (
	trailerVersion = 0x04
	trailerMarker  = 0xFF
)

// Verify checks that sig is key's signature over data: the issuer
// fingerprint is key's, the left 16 bits of the hash match, and the RSA
// PKCS #1 v1.5 signature verifies over data and the v4 hashed trailer
// (RFC 9580, section 5.2.4).
func Verify(key *PublicKey, sig *Signature, data []byte) error {
	if sig.Fingerprint != key.Fingerprint {
		return fmt.Errorf("verify: signed by key %X, not %X", sig.Fingerprint, key.Fingerprint)
	}
	// The hashed part is a slice of one packet of at most MaxArmored
	// bytes, which ParseSignature read.
	hashedLen := len(sig.hashed)
	if hashedLen > MaxArmored {
		return fmt.Errorf("verify: a hashed part of %d bytes", hashedLen)
	}
	var h hash.Hash
	if sig.Hash.Size() == sha256.Size {
		h = sha256.New()
	} else {
		h = sha512.New()
	}
	h.Write(data)
	h.Write(sig.hashed)
	var trailer [6]byte
	trailer[0], trailer[1] = trailerVersion, trailerMarker
	binary.BigEndian.PutUint32(trailer[2:], uint32(hashedLen))
	h.Write(trailer[:])
	digest := h.Sum(nil)
	if digest[0] != sig.hashLeft[0] || digest[1] != sig.hashLeft[1] {
		return fmt.Errorf("verify: the hash starts %x, the signature says %x", digest[:2], sig.hashLeft)
	}
	size := key.RSA.Size()
	if len(sig.value) > size {
		return fmt.Errorf("verify: a signature of %d bytes for a key of %d", len(sig.value), size)
	}
	padded := make([]byte, size)
	copy(padded[size-len(sig.value):], sig.value)
	if err := rsa.VerifyPKCS1v15(key.RSA, sig.Hash, digest, padded); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	return nil
}
