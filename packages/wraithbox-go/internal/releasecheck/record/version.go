package record

import (
	"fmt"
	"strconv"
	"strings"
)

// versionDigits is the most digits each number of a version has: 4, 4
// and 6, as in S17-04-restore-and-release, "The version". Each number
// fits in a uint32.
var versionDigits = [3]int{4, 4, 6}

// MaxVersionLen bounds a version string: the three numbers at their
// most digits, and two dots.
const MaxVersionLen = 4 + 4 + 6 + 2

// Version is a Claude Code release version, MAJOR.MINOR.PATCH.
type Version [3]uint32

// ParseVersion reads s, which must be the one form of a Claude Code
// version (S17-04-restore-and-release, "The version"): three decimal
// numbers separated by dots, of at most 4, 4 and 6 digits, each without
// a leading zero, such as 2.1.311. Nothing else is a version: no sign,
// no space, no prefix and no suffix. So two versions that are equal as
// Versions are equal as bytes too. wb-hostd, wb-download and
// wb-release-check all check this form.
func ParseVersion(s string) (Version, error) {
	var v Version
	if len(s) > MaxVersionLen {
		return v, fmt.Errorf("version: %d bytes, more than %d", len(s), MaxVersionLen)
	}
	parts := strings.Split(s, ".")
	if len(parts) != len(v) {
		return v, fmt.Errorf("version %q isn't MAJOR.MINOR.PATCH", s)
	}
	for i, p := range parts {
		if p == "" || len(p) > versionDigits[i] || (len(p) > 1 && p[0] == '0') || strings.Trim(p, "0123456789") != "" {
			return v, fmt.Errorf("version %q: %q isn't a number of one to %d digits with no leading zero", s, p, versionDigits[i])
		}
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil {
			return v, fmt.Errorf("version %q: %w", s, err)
		}
		v[i] = uint32(n)
	}
	return v, nil
}

// Less reports whether v is older than w.
func (v Version) Less(w Version) bool {
	for i := range v {
		if v[i] != w[i] {
			return v[i] < w[i]
		}
	}
	return false
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}
