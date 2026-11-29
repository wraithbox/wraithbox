package releasecheck

import (
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

func TestParseManifest(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	good := func(e string) string {
		return `{"version": "2.1.311", "platforms": {"darwin-arm64": ` + e + `}}`
	}
	m, err := ParseManifest([]byte(good(`{"binary": "claude", "checksum": "`+sum+`", "size": 7, "new": [1]}`)), "darwin-arm64")
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "2.1.311" || m.Entry == nil || m.Entry.Binary != "claude" || m.Entry.Size != 7 || m.Entry.Checksum[0] != 0xab {
		t.Fatalf("ParseManifest = %+v %+v", m, m.Entry)
	}
	m, err = ParseManifest([]byte(`{"x": {"y": null}, "version": "2.1.311", "platforms": {"linux-x64": 3}}`), "darwin-arm64")
	if err != nil || m.Entry != nil {
		t.Fatalf("no entry: %+v, %v", m, err)
	}
	entry := func(binary, checksum, size string) string {
		return good(`{"binary": ` + binary + `, "checksum": ` + checksum + `, "size": ` + size + `}`)
	}
	q := func(s string) string { return `"` + s + `"` }
	refused := map[string]string{
		"not an object":         `["version"]`,
		"empty":                 ``,
		"bytes after":           good(entry(q("claude"), q(sum), "7")) + "{}",
		"two objects":           `{"version": "2.1.311", "platforms": {}} {}`,
		"no version":            `{"platforms": {}}`,
		"Version":               `{"Version": "2.1.311", "platforms": {}}`,
		"a null version":        `{"version": null, "platforms": {}}`,
		"a number version":      `{"version": 2.1, "platforms": {}}`,
		"a version with a v":    `{"version": "v2.1.311", "platforms": {}}`,
		"version twice":         `{"version": "2.1.311", "version": "2.1.312", "platforms": {}}`,
		"no platforms":          `{"version": "2.1.311"}`,
		"platforms a list":      `{"version": "2.1.311", "platforms": []}`,
		"the platform twice":    `{"version": "2.1.311", "platforms": {"darwin-arm64": {}, "darwin-arm64": {}}}`,
		"checksum twice":        good(`{"binary": "claude", "checksum": "` + sum + `", "checksum": "` + sum + `", "size": 7}`),
		"size twice":            good(`{"binary": "claude", "checksum": "` + sum + `", "size": 7, "size": 8}`),
		"an entry list":         good(`[]`),
		"a null binary":         entry("null", q(sum), "7"),
		"no binary":             good(`{"checksum": "` + sum + `", "size": 7}`),
		"an uppercase checksum": entry(q("claude"), q(strings.ToUpper(sum)), "7"),
		"a short checksum":      entry(q("claude"), q(sum[2:]), "7"),
		"a checksum not hex":    entry(q("claude"), q("zz"+sum[2:]), "7"),
		"no size":               good(`{"binary": "claude", "checksum": "` + sum + `"}`),
		"a size string":         entry(q("claude"), q(sum), q("7")),
		"a fractional size":     entry(q("claude"), q(sum), "7.0"),
		"an exponent size":      entry(q("claude"), q(sum), "7e3"),
		"a zero size":           entry(q("claude"), q(sum), "0"),
		"a negative size":       entry(q("claude"), q(sum), "-7"),
		"a huge size":           entry(q("claude"), q(sum), "99999999999999999999"),
		"too large":             `{"version": "2.1.311", "platforms": {}}` + strings.Repeat(" ", MaxManifest),
	}
	for name, in := range refused {
		if m, err := ParseManifest([]byte(in), "darwin-arm64"); err == nil {
			t.Errorf("%s: ParseManifest = %+v, want an error", name, m)
		}
	}
}

// TestParseRecordRefusals: each line outside the two forms is refused.
// TestRecordBound: every record fits in MaxRecord.
// FuzzParseManifest: the manifest parser never panics, and what it
// accepts holds a version in ParseVersion's form and an entry with a
// positive size.
func FuzzParseManifest(f *testing.F) {
	f.Add(manifest("2.1.311", entry("claude", testBinary)))
	f.Add(manifest("2.1.311", ""))
	f.Add([]byte(`{"version": "2.1.311", "platforms": {"darwin-arm64": {"binary": "claude", "checksum": "", "size": 1}}}`))
	f.Fuzz(func(t *testing.T, in []byte) {
		m, err := ParseManifest(in, "darwin-arm64")
		if err != nil {
			return
		}
		if _, err := record.ParseVersion(m.Version); err != nil {
			t.Fatalf("accepted version %q: %v", m.Version, err)
		}
		if m.Entry != nil && m.Entry.Size <= 0 {
			t.Fatalf("accepted size %d", m.Entry.Size)
		}
	})
}

// FuzzParseRecord: the record reader never panics, and what it accepts
// writes back to the same bytes.
// FuzzReadRequest: the request reader never panics, never reads past
// the line feed, and what it accepts is a version.
