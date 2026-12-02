package riskpath

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxDetail is the most bytes a Flag's Detail has. A longer detail is
// cut at a code point and ends with the number of bytes left out
// (S08-09-risky-changes, "Limits").
const MaxDetail = 256

// The caps of the guest's names inside a detail. They leave room for
// the words around them within MaxDetail.
const (
	// maxBody is the part of a detail before " through link ...".
	maxBody = 144
	// maxVia is the link in " through link ...".
	maxVia = 96
	// maxTarget is a link target as the guest wrote it.
	maxTarget = 128
	// maxName is one name of a list.
	maxName = 64
)

// clipRoom is the room clip keeps for its note of what it left out.
const clipRoom = 32

// newFlag returns a flag whose detail is within MaxDetail.
func newFlag(path string, r Rule, detail string) Flag {
	return Flag{Path: path, Rule: r, Detail: clip(detail, MaxDetail)}
}

// clip returns s in at most n bytes, for an n over clipRoom. A longer s
// is cut at a code point and followed by the number of bytes left out.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - clipRoom
	// A code point has at most three continuation bytes.
	for back := 0; back < utf8.UTFMax-1 && cut > 0 && !utf8.RuneStart(s[cut]); back++ {
		cut--
	}
	return fmt.Sprintf("%s ... (%d more bytes)", s[:cut], len(s)-cut)
}

// list returns head and then the names, each within maxName, for as
// long as they fit in room bytes, and at least one. It ends with the
// number of names it left out of total, which may be more than names
// has.
func list(head string, names []string, total, room int) string {
	const moreRoom = len(" and 1234567890 more")
	var b strings.Builder
	b.WriteString(head)
	shown := 0
	for _, name := range names {
		name = clip(name, maxName)
		if shown > 0 && b.Len()+len(", ")+len(name)+moreRoom > room {
			break
		}
		if shown > 0 {
			b.WriteString(", ")
		}
		b.WriteString(name)
		shown++
	}
	if total > shown {
		fmt.Fprintf(&b, " and %d more", total-shown)
	}
	return b.String()
}

// throughLink is the end of a detail for a path seen through link via,
// or "" for the path itself.
func throughLink(via string) string {
	if via == "" {
		return ""
	}
	return " through link " + clip(via, maxVia)
}

// onTheWay is the end of a detail for a link whose target passes
// through the changed link.
func onTheWay(via string) string {
	return " on the way to the target of link " + clip(via, maxVia)
}
