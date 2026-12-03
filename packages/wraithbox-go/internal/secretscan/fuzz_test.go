package secretscan

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"math/rand/v2"
	"net/url"
	"runtime"
	"slices"
	"testing"
)

// fuzzAllocFactor bounds the bytes a scan allocates per input byte. A
// scan holds the content, its UTF-16 decoding, the lower-cased copy of
// each, and one decoded buffer per decode depth, each at most as long
// as the content. The benchmark measures about 8 at the cap.
const (
	fuzzAllocFactor = 32
	fuzzAllocFixed  = 4 << 20
)

// FuzzScan is C08-git's fuzz target for the scanner, which reads guest
// bytes in the image seal (S06-18-secret-scanner). Any content and path
// give a clean result, a match whose rule ID is loaded, or an *Error
// with one of the scanner's rules. The bytes a scan allocates stay
// under a fixed factor of the input (SEC13-bounded-resources).
func FuzzScan(f *testing.F) {
	set := mustRules(f)
	ids, err := RuleIDs()
	if err != nil {
		f.Fatal(err)
	}
	inner := []byte("token = \"Aa0" + string(bytes.Repeat([]byte("xY7"), 8)) + "\"\n")
	b64 := []byte(base64.StdEncoding.EncodeToString(inner))
	nested := []byte(url.QueryEscape(hex.EncodeToString(b64)) + "%20")
	seeds := [][]byte{
		nil,
		inner,
		b64,
		nested,
		utf16With([]byte{0xFF, 0xFE}, string(inner), false),
		utf16With(nil, string(inner), false),
		utf16With([]byte{0xFE, 0xFF}, string(inner), true)[:9],
		keywordText(set, 2048, rand.New(rand.NewPCG(1, 1))),
		bytes.Repeat([]byte("a"), MaxSize),
		bytes.Repeat([]byte("a"), MaxSize+1),
	}
	for _, s := range seeds {
		f.Add(s, "file")
	}
	f.Add([]byte{}, "a.p12")
	f.Add([]byte("PK\x03\x04"), "x.zip")
	f.Fuzz(func(t *testing.T, content []byte, path string) {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		res, err := Scan(context.Background(), Input{Path: path, Size: int64(len(content)), Content: bytes.NewReader(content)})
		runtime.ReadMemStats(&after)
		checkOutcome(t, ids, res, err)
		alloc := after.TotalAlloc - before.TotalAlloc
		if bound := uint64(fuzzAllocFactor*(len(content)+len(path)) + fuzzAllocFixed); alloc > bound {
			t.Errorf("a scan of %d bytes allocated %d bytes, over %d", len(content), alloc, bound)
		}
	})
}

func checkOutcome(t *testing.T, ids []string, res Result, err error) {
	t.Helper()
	if err != nil {
		switch RuleOf(err) {
		case RuleUndecodable, RuleArchive, RuleTooLarge, RuleTimeout:
		default:
			t.Fatalf("scan failed outside the scanner's rules: %v", err)
		}
		if res.Matched || res.RuleID != "" {
			t.Fatalf("scan failed with a result: %+v", res)
		}
		return
	}
	if res.Matched != (res.RuleID != "") {
		t.Fatalf("result %+v", res)
	}
	if res.Matched && !slices.Contains(ids, res.RuleID) {
		t.Fatalf("matched rule %q isn't loaded", res.RuleID)
	}
}
