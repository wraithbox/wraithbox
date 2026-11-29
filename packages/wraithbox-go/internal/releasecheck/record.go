package releasecheck

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// The two forms of the result record (S14-01-install, "Check"), each one
// line that ends with a line feed:
//
//	pass <the manifest's SHA-256 for the guest's platform, 64 lowercase hex digits>
//	fail <rule>
const (
	passPrefix = "pass "
	failPrefix = "fail "
)

// MaxRecord bounds a result record: the pass form, which is longer than
// every fail form (TestRecordBound).
const MaxRecord = len(passPrefix) + 2*32 + 1

// Record is the result of one check.
type Record struct {
	// Pass is whether every check passed.
	Pass bool
	// Checksum is the manifest's signed SHA-256 of the binary, set when
	// Pass is.
	Checksum [32]byte
	// Rule is the failed check's rule, set when Pass isn't.
	Rule Rule
}

// Bytes is the record's one line.
func (r Record) Bytes() []byte {
	if r.Pass {
		return []byte(passPrefix + hex.EncodeToString(r.Checksum[:]) + "\n")
	}
	return []byte(failPrefix + string(r.Rule) + "\n")
}

// WriteRecord writes r in one write. It refuses a fail record whose rule
// isn't one of the check's, so the writer never writes a record the
// reader refuses.
func WriteRecord(w io.Writer, r Record) error {
	if !r.Pass && !failRules[r.Rule] {
		return fmt.Errorf("record: %q isn't a rule of the check", r.Rule)
	}
	_, err := w.Write(r.Bytes())
	return err
}

// ReadRecord reads the result record from r up to its end: wb-release-check
// writes one record and exits. It reads at most MaxRecord and one byte,
// and ParseRecord checks the form.
func ReadRecord(r io.Reader) (Record, error) {
	b, err := io.ReadAll(io.LimitReader(r, int64(MaxRecord)+1))
	if err != nil {
		return Record{}, fmt.Errorf("record: %w", err)
	}
	return ParseRecord(b)
}

// ParseRecord reads b, which must be exactly one record: pass with 64
// lowercase hex digits, or fail with a rule of the check, and a line
// feed. Anything else is refused.
func ParseRecord(b []byte) (Record, error) {
	if len(b) > MaxRecord {
		return Record{}, fmt.Errorf("record: more than %d bytes", MaxRecord)
	}
	line, ok := bytes.CutSuffix(b, []byte("\n"))
	if !ok || bytes.IndexByte(line, '\n') >= 0 {
		return Record{}, errors.New("record: not one line that ends with a line feed")
	}
	s := string(line)
	if sum, ok := strings.CutPrefix(s, passPrefix); ok {
		r := Record{Pass: true}
		digest, err := hex.DecodeString(sum)
		if err != nil || len(digest) != len(r.Checksum) || strings.ToLower(sum) != sum {
			return Record{}, errors.New("record: pass without 64 lowercase hex digits")
		}
		copy(r.Checksum[:], digest)
		return r, nil
	}
	if rule, ok := strings.CutPrefix(s, failPrefix); ok && failRules[Rule(rule)] {
		return Record{Rule: Rule(rule)}, nil
	}
	return Record{}, errors.New("record: neither pass with a checksum nor fail with a rule of the check")
}
