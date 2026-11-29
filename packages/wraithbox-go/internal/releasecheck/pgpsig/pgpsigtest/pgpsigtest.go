// Package pgpsigtest writes OpenPGP keys and signatures for the tests of
// pgpsig and its callers: a test key in place of Anthropic's release
// key, and signatures inside and outside the subset pgpsig reads. Only
// tests import it.
package pgpsigtest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // the v4 fingerprint is SHA-1 by definition (RFC 9580, section 5.5.4.2)
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/big"
	"strings"
)

// The values of a v4 signature pgpsig reads (RFC 9580, section 5.2).
const (
	SigBinary   = 0x00
	SigText     = 0x01
	AlgoRSA     = 1
	AlgoDSA     = 17
	HashSHA1    = 2
	HashSHA256  = 8
	HashSHA512  = 10
	SubCreated  = 2
	SubExpiry   = 3
	SubIssuerID = 16
	SubIssuer   = 33
	SubNotation = 20
)

// Key is a test RSA key and its v4 public key packet.
type Key struct {
	Priv        *rsa.PrivateKey
	Fingerprint [20]byte
	body        []byte
}

// NewKey makes an RSA key of bits bits.
func NewKey(bits int) (*Key, error) {
	priv, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		return nil, err
	}
	body := []byte{4, 0x66, 0x00, 0x00, 0x00, AlgoRSA}
	body = append(body, MPI(priv.N.Bytes())...)
	body = append(body, MPI(big.NewInt(int64(priv.E)).Bytes())...)
	k := &Key{Priv: priv, body: body}
	h := sha1.New() //nolint:gosec // the v4 fingerprint, as above
	h.Write([]byte{0x99, byte(len(body) >> 8), byte(len(body))})
	h.Write(body)
	copy(k.Fingerprint[:], h.Sum(nil))
	return k, nil
}

// KeyPacket is the key's public key packet.
func (k *Key) KeyPacket() []byte { return Packet(6, k.body) }

// Armored is the key's public key block, with a user ID packet after
// the key, as a published key has.
func (k *Key) Armored() []byte {
	b := append(k.KeyPacket(), Packet(13, []byte("Test Release Key <test@example.invalid>"))...)
	return Armor("PGP PUBLIC KEY BLOCK", b)
}

// Options are the fields of a signature. The zero value is the form
// pgpsig accepts, with SHA-512.
type Options struct {
	Version byte   // 0 for 4
	Type    byte   // the signature type
	Algo    byte   // 0 for RSA
	Hash    byte   // 0 for SHA-512
	Issuer  []byte // the issuer fingerprint; nil for the key's
	// NoIssuer leaves the issuer fingerprint out.
	NoIssuer bool
	// Hashed are raw subpackets added to the hashed area.
	Hashed []byte
	// Unhashed is the raw unhashed area; nil for an issuer key ID.
	Unhashed []byte
}

// Sign returns the signature packet over data, signed with the key. A
// hash other than SHA-256 is signed with SHA-512, and only the header
// names it.
func (k *Key) Sign(data []byte, o Options) []byte {
	version, algo, hash := or(o.Version, 4), or(o.Algo, AlgoRSA), or(o.Hash, HashSHA512)
	issuer := o.Issuer
	if issuer == nil {
		issuer = k.Fingerprint[:]
	}
	var hashed []byte
	if !o.NoIssuer {
		hashed = append(hashed, Subpacket(SubIssuer, append([]byte{4}, issuer...))...)
	}
	hashed = append(hashed, Subpacket(SubCreated, []byte{0x6a, 0, 0, 0})...)
	hashed = append(hashed, o.Hashed...)
	unhashed := o.Unhashed
	if unhashed == nil {
		unhashed = Subpacket(SubIssuerID, k.Fingerprint[12:])
	}
	head := []byte{version, o.Type, algo, hash, byte(len(hashed) >> 8), byte(len(hashed))}
	head = append(head, hashed...)
	ch, h := crypto.SHA512, sha512.New()
	if hash == HashSHA256 {
		ch, h = crypto.SHA256, sha256.New()
	}
	h.Write(data)
	h.Write(head)
	trailer := []byte{4, 0xFF, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(trailer[2:], uint32(len(head)))
	h.Write(trailer)
	digest := h.Sum(nil)
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.Priv, ch, digest)
	if err != nil {
		panic(fmt.Sprintf("pgpsigtest: sign: %v", err))
	}
	body := append(head, byte(len(unhashed)>>8), byte(len(unhashed)))
	body = append(body, unhashed...)
	body = append(body, digest[0], digest[1])
	body = append(body, MPI(sig)...)
	return Packet(2, body)
}

// SignV3 returns a v3 signature packet over data (RFC 9580, section
// 5.2.2), signed with SHA-512.
func (k *Key) SignV3(data []byte) []byte {
	head := []byte{SigBinary, 0x6a, 0, 0, 0}
	h := sha512.New()
	h.Write(data)
	h.Write(head)
	digest := h.Sum(nil)
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.Priv, crypto.SHA512, digest)
	if err != nil {
		panic(fmt.Sprintf("pgpsigtest: sign: %v", err))
	}
	body := append([]byte{3, 5}, head...)
	body = append(body, k.Fingerprint[12:]...)
	body = append(body, AlgoRSA, HashSHA512, digest[0], digest[1])
	body = append(body, MPI(sig)...)
	return Packet(2, body)
}

// Packet is a new-format packet of tag with body.
func Packet(tag byte, body []byte) []byte {
	out := []byte{0xC0 | tag}
	switch n := len(body); {
	case n < 192:
		out = append(out, byte(n))
	case n < 8384:
		n -= 192
		out = append(out, byte(n>>8)+192, byte(n))
	default:
		out = append(out, 255, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(out, body...)
}

// Subpacket is a signature subpacket of typ with data, shorter than 191
// bytes.
func Subpacket(typ byte, data []byte) []byte {
	return append([]byte{byte(len(data) + 1), typ}, data...)
}

// MPI is b, without leading zeros, as a multiprecision integer.
func MPI(b []byte) []byte {
	v := new(big.Int).SetBytes(b)
	n := v.BitLen()
	return append([]byte{byte(n >> 8), byte(n)}, v.Bytes()...)
}

// Armor armors b as one block of blockType, with 64-character lines and
// the CRC-24 checksum line.
func Armor(blockType string, b []byte) []byte {
	var s strings.Builder
	s.WriteString("-----BEGIN " + blockType + "-----\n\n")
	enc := base64.StdEncoding.EncodeToString(b)
	for len(enc) > 64 {
		s.WriteString(enc[:64] + "\n")
		enc = enc[64:]
	}
	s.WriteString(enc + "\n")
	crc := crc24(b)
	s.WriteString("=" + base64.StdEncoding.EncodeToString([]byte{byte(crc >> 16), byte(crc >> 8), byte(crc)}) + "\n")
	s.WriteString("-----END " + blockType + "-----\n")
	return []byte(s.String())
}

// crc24 is the CRC-24 of RFC 9580, section 6.1.1, written apart from
// pgpsig's, so that a test compares two.
func crc24(b []byte) uint32 {
	crc := uint32(0xB704CE)
	for _, c := range b {
		for i := 7; i >= 0; i-- {
			bit := (crc>>23)&1 ^ uint32(c>>i)&1
			crc = (crc << 1) & 0xFFFFFF
			if bit == 1 {
				crc ^= 0x864CFB
			}
		}
	}
	return crc
}

func or(v, def byte) byte {
	if v == 0 {
		return def
	}
	return v
}
