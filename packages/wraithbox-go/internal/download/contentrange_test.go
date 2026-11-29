package download

import (
	"strconv"
	"testing"
)

func TestParseContentRange(t *testing.T) {
	good := map[string]ContentRange{
		"bytes 0-0/1":       {0, 0, 1},
		"bytes 100-199/200": {100, 199, 200},
		"bytes 42949672959-42949672959/42949672960": {42949672959, 42949672959, 42949672960},
	}
	for v, want := range good {
		got, err := ParseContentRange(v)
		if err != nil || got != want {
			t.Errorf("ParseContentRange(%q) = %v, %v, want %v", v, got, err, want)
		}
	}
	for _, v := range []string{
		"", "bytes", "bytes */200", "bytes 0-1/*", "bytes 1-0/2", "bytes 0-2/2",
		"bytes 00-1/2", "bytes -1-1/2", "bytes +0-1/2", "bytes  0-1/2", "bytes 0-1/2 ",
		"Bytes 0-1/2", "bytes=0-1/2", "bytes 0-1", "bytes 0x1-2/3", "bytes 0-1/2/3",
		"bytes 0-9223372036854775807/9223372036854775808", "bytes 1-2-3/4",
	} {
		if got, err := ParseContentRange(v); err == nil {
			t.Errorf("ParseContentRange(%q) = %v, want an error", v, got)
		}
	}
}

// FuzzContentRange feeds ParseContentRange arbitrary text from a
// server. What it accepts is in order, and writes back as the same text.
func FuzzContentRange(f *testing.F) {
	for _, s := range []string{"bytes 100-199/200", "bytes */200", "bytes 0-0/1", "bytes 01-2/3"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		cr, err := ParseContentRange(v)
		if err != nil {
			return
		}
		if cr.First < 0 || cr.First > cr.Last || cr.Last >= cr.Size {
			t.Fatalf("%q gave %v, out of order", v, cr)
		}
		back := "bytes " + strconv.FormatInt(cr.First, 10) + "-" + strconv.FormatInt(cr.Last, 10) + "/" + strconv.FormatInt(cr.Size, 10)
		if back != v {
			t.Fatalf("%q gave %v, which writes as %q", v, cr, back)
		}
	})
}
