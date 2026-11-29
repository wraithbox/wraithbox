package releasecheck

import (
	"fmt"
	"strconv"
	"strings"
)

// MaxVersionLen bounds a version string: three numbers of at most nine
// digits and two dots.
const MaxVersionLen = 3*maxVersionDigits + 2

// maxVersionDigits keeps each number of a version far inside a uint32.
const maxVersionDigits = 9

// Version is a Claude Code release version, MAJOR.MINOR.PATCH.
type Version [3]uint32

// ParseVersion reads s, which must be three decimal numbers separated by
// dots, each of one to nine digits and without a leading zero, such as
// 2.1.311. Nothing else is a version: no sign, no space, no prefix and
// no suffix. So two versions that are equal as Versions are equal as
// bytes too.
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
		if p == "" || len(p) > maxVersionDigits || (len(p) > 1 && p[0] == '0') || strings.Trim(p, "0123456789") != "" {
			return v, fmt.Errorf("version %q: %q isn't a number of one to nine digits with no leading zero", s, p)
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
