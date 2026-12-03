package secretscan

import (
	"bytes"
	"encoding/base64"
	"regexp"
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

// encodedRun finds the next encoded run in a text: a percent-encoded
// stretch of one line, a hex run, or a base64 run. These are gitleaks'
// patterns at the pin, without its Unicode escapes, which S06-18 doesn't
// keep. Where two kinds start at one place, the first alternative wins,
// so the runs don't overlap and each byte of a text is decoded once per
// depth (S06-18-secret-scanner, "What it reads").
var encodedRun = regexp.MustCompile(`%[0-9A-Fa-f]{2}(?:.*%[0-9A-Fa-f]{2})?|[0-9A-Fa-f]{32,}|[\w/+-]{16,}={0,2}`)

// decodeRun appends the decoded form of one run that encodedRun found
// to dst. It appends nothing when the run doesn't decode, or, for hex
// and base64, when the decoded bytes aren't printable ASCII, as
// gitleaks does: these runs are mostly names in code, not encodings.
func decodeRun(dst, run []byte) []byte {
	switch {
	case run[0] == '%':
		return decodePercent(dst, run)
	case len(run) >= 32 && len(run)%2 == 0 && isHex(run) && hasDigit(run):
		return decodeHex(dst, run)
	default:
		return decodeBase64(dst, run)
	}
}

// decodePercent replaces each %XX with its byte and keeps every other
// byte.
func decodePercent(dst, run []byte) []byte {
	for i := 0; i < len(run); i++ {
		if run[i] == '%' && i+2 < len(run) && isHexDigit(run[i+1]) && isHexDigit(run[i+2]) {
			dst = append(dst, hexValue(run[i+1])<<4|hexValue(run[i+2]))
			i += 2
			continue
		}
		dst = append(dst, run[i])
	}
	return dst
}

func decodeHex(dst, run []byte) []byte {
	start := len(dst)
	for i := 0; i+1 < len(run); i += 2 {
		b := hexValue(run[i])<<4 | hexValue(run[i+1])
		if !isPrintable(b) {
			return dst[:start]
		}
		dst = append(dst, b)
	}
	return dst
}

// decodeBase64 tries the standard alphabet, with and without padding,
// then the URL alphabet. gitleaks skips a run without a digit, +, / -
// or _, which is a word more often than an encoding.
func decodeBase64(dst, run []byte) []byte {
	if bytes.IndexFunc(run, isLikelyBase64) < 0 {
		return dst
	}
	start := len(dst)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		dst = slices.Grow(dst[:start], enc.DecodedLen(len(run)))
		dst = dst[:start+enc.DecodedLen(len(run))]
		n, err := enc.Decode(dst[start:], run)
		if err == nil && isPrintableAll(dst[start:start+n]) {
			return dst[:start+n]
		}
	}
	return dst[:start]
}

// decodeUnicode returns the content decoded from UTF-16 to UTF-8 when it
// starts with a UTF-16 byte order mark, and nil otherwise. UTF-16 that
// doesn't decode, and content that starts with a UTF-32 byte order mark,
// give secret-scan-undecodable (S06-18-secret-scanner, "What it reads").
func decodeUnicode(content []byte) ([]byte, error) {
	switch {
	case bytes.HasPrefix(content, []byte{0x00, 0x00, 0xFE, 0xFF}),
		bytes.HasPrefix(content, []byte{0xFF, 0xFE, 0x00, 0x00}):
		return nil, &Error{Rule: RuleUndecodable, Reason: "the content starts with a UTF-32 byte order mark"}
	case bytes.HasPrefix(content, []byte{0xFE, 0xFF}):
		return decodeUTF16(content[2:], true)
	case bytes.HasPrefix(content, []byte{0xFF, 0xFE}):
		return decodeUTF16(content[2:], false)
	}
	// Content without a byte order mark has no decoded form and no error.
	return nil, nil
}

func decodeUTF16(b []byte, bigEndian bool) ([]byte, error) {
	if len(b)%2 != 0 {
		return nil, &Error{Rule: RuleUndecodable, Reason: "the UTF-16 content has an odd length"}
	}
	out := make([]byte, 0, len(b)/2*3)
	for i := 0; i < len(b); i += 2 {
		r := rune(unit(b[i:], bigEndian))
		if utf16.IsSurrogate(r) {
			if r >= 0xDC00 || i+3 >= len(b) {
				return nil, unpaired()
			}
			r = utf16.DecodeRune(r, rune(unit(b[i+2:], bigEndian)))
			if r == utf8.RuneError {
				return nil, unpaired()
			}
			i += 2
		}
		out = utf8.AppendRune(out, r)
	}
	return out, nil
}

func unit(b []byte, bigEndian bool) uint16 {
	if bigEndian {
		return uint16(b[0])<<8 | uint16(b[1])
	}
	return uint16(b[1])<<8 | uint16(b[0])
}

func unpaired() *Error {
	return &Error{Rule: RuleUndecodable, Reason: "the UTF-16 content has an unpaired surrogate"}
}

func isHexDigit(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func hexValue(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	default:
		return c - 'a' + 10
	}
}

func isHex(b []byte) bool {
	for _, c := range b {
		if !isHexDigit(c) {
			return false
		}
	}
	return true
}

func hasDigit(b []byte) bool {
	return bytes.IndexFunc(b, func(r rune) bool { return '0' <= r && r <= '9' }) >= 0
}

func isLikelyBase64(r rune) bool {
	return '0' <= r && r <= '9' || r == '+' || r == '/' || r == '-' || r == '_'
}

// isPrintable is gitleaks' printable ASCII: the visible characters, the
// space, tab, line feed and carriage return.
func isPrintable(c byte) bool {
	return 0x20 <= c && c <= 0x7E || c == '\t' || c == '\n' || c == '\r'
}

func isPrintableAll(b []byte) bool {
	for _, c := range b {
		if !isPrintable(c) {
			return false
		}
	}
	return true
}
