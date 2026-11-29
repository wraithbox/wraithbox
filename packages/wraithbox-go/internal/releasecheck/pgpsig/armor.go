// Package pgpsig is the one subset of OpenPGP (RFC 9580) that
// wb-release-check needs to check a Claude Code release: dearmor one
// block, read one v4 RSA signature packet over a binary document, read
// one v4 RSA public key packet, and verify the signature with
// crypto/rsa (S14-01-install, "Check"; S10-01-libraries, "OpenPGP
// signature check").
//
// It parses bytes from the network, so it is strict: anything outside
// the subset is an error, never a fallback. Only the standard library
// is imported.
package pgpsig

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// MaxArmored bounds an armored block. It is the size wb-download allows
// a release's signature file (internal/download).
const MaxArmored = 64 << 10

// The armor types this package reads.
const (
	TypeSignature = "PGP SIGNATURE"
	TypePublicKey = "PGP PUBLIC KEY BLOCK"
)

// maxArmorLine is the longest base64 line RFC 9580, section 6.2,
// allows.
const maxArmorLine = 76

// Dearmor returns the bytes of the one armored block of blockType that
// data holds (RFC 9580, section 6.2). The block must be the whole
// input, with an optional line feed at the end. Lines end with LF or
// CRLF. It refuses armor headers, a line longer than 76 characters,
// trailing space, a missing or wrong CRC-24 checksum, and base64 that
// isn't strict. A body or checksum line holds only the base64 alphabet
// and =, checked before decoding, because Go's base64 decoder skips CR
// and LF even in strict mode.
func Dearmor(data []byte, blockType string) ([]byte, error) {
	lines, err := armorLines(data)
	if err != nil {
		return nil, err
	}
	begin, end := "-----BEGIN "+blockType+"-----", "-----END "+blockType+"-----"
	if len(lines) < 5 || lines[0] != begin {
		return nil, fmt.Errorf("armor: the first line isn't %s", begin)
	}
	if lines[1] != "" {
		return nil, errors.New("armor: an armor header, or no blank line after the first line")
	}
	if lines[len(lines)-1] != end {
		return nil, fmt.Errorf("armor: the last line isn't %s", end)
	}
	body, sum := lines[2:len(lines)-2], lines[len(lines)-2]
	var b64 strings.Builder
	for i, l := range body {
		if l == "" || len(l) > maxArmorLine || strings.HasPrefix(l, "=") {
			return nil, fmt.Errorf("armor: body line %d is empty, longer than %d or starts with =", i+1, maxArmorLine)
		}
		if !isBase64(l) {
			return nil, fmt.Errorf("armor: body line %d holds a byte outside base64", i+1)
		}
		b64.WriteString(l)
	}
	out, err := base64.StdEncoding.Strict().DecodeString(b64.String())
	if err != nil {
		return nil, fmt.Errorf("armor: the body: %w", err)
	}
	if len(out) == 0 {
		return nil, errors.New("armor: the body is empty")
	}
	if err := checkCRC(sum, out); err != nil {
		return nil, err
	}
	return out, nil
}

// armorLines splits data, at most MaxArmored bytes, into lines without
// their line ends. A line ends with LF or CRLF, and the last line's LF
// is optional. Each CR must be right before an LF: a bare CR, or one at
// the very end with no LF after it, is refused.
func armorLines(data []byte) ([]string, error) {
	if len(data) > MaxArmored {
		return nil, fmt.Errorf("armor: %d bytes, more than %d", len(data), MaxArmored)
	}
	text := string(data)
	if strings.Count(text, "\r") != strings.Count(text, "\r\n") {
		return nil, errors.New("armor: a CR that no LF follows")
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines, nil
}

// checkCRC checks the checksum line, = and four base64 characters,
// against the CRC-24 of the decoded body.
func checkCRC(line string, body []byte) error {
	if len(line) != 5 || line[0] != '=' || !isBase64(line[1:]) {
		return errors.New("armor: no checksum line")
	}
	b, err := base64.StdEncoding.Strict().DecodeString(line[1:])
	if err != nil {
		return fmt.Errorf("armor: the checksum line: %w", err)
	}
	if len(b) != 3 {
		return fmt.Errorf("armor: the checksum line holds %d bytes, not 3", len(b))
	}
	if got, want := CRC24(body), uint32(b[0])<<16|uint32(b[1])<<8|uint32(b[2]); got != want {
		return fmt.Errorf("armor: CRC-24 %06x, the checksum line says %06x", got, want)
	}
	return nil
}

// base64Chars are the bytes a body or checksum line may hold: the
// standard base64 alphabet and its padding.
const base64Chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="

// isBase64 reports whether every byte of l is one of base64Chars.
func isBase64(l string) bool {
	return strings.Trim(l, base64Chars) == ""
}

// CRC24 is the CRC-24 of RFC 9580, section 6.1.1.
func CRC24(b []byte) uint32 {
	const (
		crcInit = 0xB704CE
		crcPoly = 0x1864CFB
		crcTop  = 0x1000000
	)
	crc := uint32(crcInit)
	for _, c := range b {
		crc ^= uint32(c) << 16
		for range 8 {
			crc <<= 1
			if crc&crcTop != 0 {
				crc ^= crcPoly
			}
		}
	}
	return crc & 0xFFFFFF
}
