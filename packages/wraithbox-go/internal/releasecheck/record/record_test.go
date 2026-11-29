package record

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParseVersion(t *testing.T) {
	for _, s := range []string{"0.0.0", "2.1.311", "9999.9999.999999"} {
		v, err := ParseVersion(s)
		if err != nil || v.String() != s {
			t.Errorf("ParseVersion(%q) = %v, %v", s, v, err)
		}
	}
	for _, s := range []string{"", "2.1", "2.1.311.1", "02.1.311", "2.1.3a", "2.1.-1", "2.1.+1", " 2.1.311", "2.1.311\n", "10000.0.0", "2.10000.0", "2.1.1000000", "2.01.311", "2.1.0311", "2..1", "٣.1.1"} {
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
