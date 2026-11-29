package releasecheck

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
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

func TestParseVersion(t *testing.T) {
	for _, s := range []string{"0.0.0", "2.1.311", "999999999.0.1"} {
		v, err := ParseVersion(s)
		if err != nil || v.String() != s {
			t.Errorf("ParseVersion(%q) = %v, %v", s, v, err)
		}
	}
	for _, s := range []string{"", "2.1", "2.1.311.1", "02.1.311", "2.1.3a", "2.1.-1", "2.1.+1", " 2.1.311", "2.1.311\n", "1000000000.0.0", "2..1", "٣.1.1"} {
		if v, err := ParseVersion(s); err == nil {
			t.Errorf("ParseVersion(%q) = %v, want an error", s, v)
		}
	}
	older := []struct{ a, b string }{{"2.1.288", "2.1.289"}, {"2.0.999", "2.1.0"}, {"1.9.9", "2.0.0"}, {"2.1.9", "2.1.10"}}
	for _, tc := range older {
		a, _ := ParseVersion(tc.a)
		b, _ := ParseVersion(tc.b)
		if !a.Less(b) || b.Less(a) || a.Less(a) {
			t.Errorf("%s and %s are out of order", tc.a, tc.b)
		}
	}
}

func TestRecord(t *testing.T) {
	pass := Record{Pass: true, Checksum: sha256.Sum256([]byte("x"))}
	var buf bytes.Buffer
	if err := WriteRecord(&buf, pass); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadRecord(&buf); err != nil || got != pass {
		t.Fatalf("ReadRecord = %+v, %v", got, err)
	}
	for r := range failRules {
		buf.Reset()
		if err := WriteRecord(&buf, Record{Rule: r}); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadRecord(&buf); err != nil || got.Pass || got.Rule != r {
			t.Errorf("%s: ReadRecord = %+v, %v", r, got, err)
		}
	}
	for _, r := range []Rule{RuleChecked, RuleDescriptorInvalid, "", "claude-release-other"} {
		if err := WriteRecord(io.Discard, Record{Rule: r}); err == nil {
			t.Errorf("WriteRecord wrote fail %q", r)
		}
	}
}

// TestParseRecordRefusals: each line outside the two forms is refused.
func TestParseRecordRefusals(t *testing.T) {
	line := string(Record{Pass: true, Checksum: sha256.Sum256([]byte("x"))}.Bytes())
	refused := []string{
		"", "\n", "pass\n", strings.TrimSuffix(line, "\n"), line + "\n", " " + line,
		strings.ToUpper(line[:4]) + line[4:], strings.Replace(line, "pass ", "pass  ", 1),
		strings.ToUpper(line) + "", "pass " + strings.Repeat("a", 62) + "\n",
		"pass " + strings.Repeat("g", 64) + "\n", "fail\n", "fail \n", "fail claude-release-checked\n",
		"fail release-check-descriptor-invalid\n", "fail claude-release-signature-invalid \n",
		"fail claude-release-signature-invalid\r\n", "ok\n", line + strings.Repeat("x", MaxRecord),
	}
	for _, in := range refused {
		if got, err := ParseRecord([]byte(in)); err == nil {
			t.Errorf("ParseRecord(%q) = %+v, want an error", in, got)
		}
	}
	if _, err := ReadRecord(iotest.ErrReader(errors.New("broken"))); err == nil {
		t.Error("ReadRecord of a broken reader")
	}
}

// TestRecordBound: every record fits in MaxRecord.
func TestRecordBound(t *testing.T) {
	if n := len(Record{Pass: true}.Bytes()); n != MaxRecord {
		t.Errorf("a pass record of %d bytes, MaxRecord %d", n, MaxRecord)
	}
	for r := range failRules {
		if n := len(Record{Rule: r}.Bytes()); n > MaxRecord {
			t.Errorf("fail %s is %d bytes, more than %d", r, n, MaxRecord)
		}
	}
}

func TestRequest(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteRequest(&buf, "2.1.311"); err != nil {
		t.Fatal(err)
	}
	buf.WriteString("after")
	if v, err := ReadRequest(&buf); err != nil || v != "2.1.311" || buf.String() != "after" {
		t.Fatalf("ReadRequest = %q, %v, left %q", v, err, buf.String())
	}
	if err := WriteRequest(io.Discard, "latest"); err == nil {
		t.Error("WriteRequest wrote latest")
	}
	for _, in := range []string{"", "2.1.311", "2.1.311\r\n", "latest\n", "\n", strings.Repeat("1", MaxRequest) + "\n", " 2.1.311\n"} {
		if v, err := ReadRequest(strings.NewReader(in)); err == nil {
			t.Errorf("ReadRequest(%q) = %q, want an error", in, v)
		}
	}
}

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
		if _, err := ParseVersion(m.Version); err != nil {
			t.Fatalf("accepted version %q: %v", m.Version, err)
		}
		if m.Entry != nil && m.Entry.Size <= 0 {
			t.Fatalf("accepted size %d", m.Entry.Size)
		}
	})
}

// FuzzParseRecord: the record reader never panics, and what it accepts
// writes back to the same bytes.
func FuzzParseRecord(f *testing.F) {
	f.Add(Record{Pass: true}.Bytes())
	f.Add(Record{Rule: RuleBinaryMismatch}.Bytes())
	f.Add([]byte("fail x\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		r, err := ParseRecord(in)
		if err != nil {
			return
		}
		if !bytes.Equal(r.Bytes(), in) {
			t.Fatalf("%q reads as %+v, which writes %q", in, r, r.Bytes())
		}
	})
}

// FuzzReadRequest: the request reader never panics, never reads past
// the line feed, and what it accepts is a version.
func FuzzReadRequest(f *testing.F) {
	f.Add([]byte("2.1.311\n"))
	f.Add([]byte("2.1.311\nrest"))
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bytes.NewReader(in)
		v, err := ReadRequest(r)
		if err != nil {
			return
		}
		if _, err := ParseVersion(v); err != nil {
			t.Fatalf("accepted %q: %v", v, err)
		}
		if read := len(in) - r.Len(); read != len(v)+1 {
			t.Fatalf("read %d bytes for %q", read, v)
		}
	})
}
