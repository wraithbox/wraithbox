package download

import (
	"errors"
	"strconv"
	"strings"
)

// errContentRange is the error of a Content-Range value outside the one
// form ParseContentRange accepts.
var errContentRange = errors.New("not bytes <first>-<last>/<size> in decimal digits")

// maxContentRange bounds the value ParseContentRange reads. Three
// numbers of up to 19 digits and the punctuation fit.
const maxContentRange = 80

// ContentRange is a Content-Range value of a satisfied range.
type ContentRange struct {
	First, Last, Size int64
}

// ParseContentRange parses a Content-Range header value from the
// server: exactly "bytes <first>-<last>/<size>", with each number in
// decimal digits without a sign or leading zeros, first <= last < size.
// It refuses the unsatisfied form "bytes */<size>", a "*" size, spaces
// other than the one after "bytes", and any number that doesn't fit an
// int64 (S17-04-restore-and-release, "The fetch"). FuzzContentRange
// feeds it arbitrary text.
func ParseContentRange(v string) (ContentRange, error) {
	if len(v) > maxContentRange {
		return ContentRange{}, errContentRange
	}
	rest, ok := strings.CutPrefix(v, "bytes ")
	if !ok {
		return ContentRange{}, errContentRange
	}
	span, total, ok := strings.Cut(rest, "/")
	if !ok {
		return ContentRange{}, errContentRange
	}
	a, b, ok := strings.Cut(span, "-")
	if !ok {
		return ContentRange{}, errContentRange
	}
	first, okA := decimal(a)
	last, okB := decimal(b)
	size, okC := decimal(total)
	if !okA || !okB || !okC || first > last || last >= size {
		return ContentRange{}, errContentRange
	}
	return ContentRange{First: first, Last: last, Size: size}, nil
}

// decimal reads a non-negative int64 written in decimal digits, with no
// sign and no leading zero.
func decimal(s string) (int64, bool) {
	if s == "" || len(s) > 19 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}
