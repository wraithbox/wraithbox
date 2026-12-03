package secretscan

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"math/rand/v2"
	"net/url"
	"slices"
	"testing"
	"time"
)

// keywordText returns size bytes that hold every rule's keywords, each
// after a long run of word characters and before a line feed: the worst
// case for the keyword check, which then runs every rule over the whole
// text (C08-git). Nothing in it matches, so a scan runs to the end.
func keywordText(set *ruleSet, size int, rng *rand.Rand) []byte {
	const words = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"
	var b bytes.Buffer
	for b.Len() < size {
		for _, kw := range set.keywords {
			b.Write(filler(set, words, rng))
			b.Write(kw)
			b.WriteByte('\n')
		}
	}
	return b.Bytes()[:size]
}

// filler returns 512 random characters of chars that hold no keyword, so
// a keyword is only where keywordText puts it, and a random run such as
// ghr_ followed by 36 letters doesn't end the scan with a match.
func filler(set *ruleSet, chars string, rng *rand.Rand) []byte {
	run := make([]byte, 512)
	for {
		for i := range run {
			run[i] = chars[rng.IntN(len(chars))]
		}
		lower := asciiLower(nil, run)
		if !slices.ContainsFunc(set.keywords, func(kw []byte) bool { return bytes.Contains(lower, kw) }) {
			return run
		}
	}
}

// nestedText returns size bytes of keyword text under nested encodings,
// base64 in hex in percent-encoding and so on, for the decode passes.
func nestedText(set *ruleSet, size int, rng *rand.Rand) []byte {
	inner := keywordText(set, 4096, rng)
	for i := range maxDecodeDepth {
		switch i % 3 {
		case 0:
			inner = []byte(base64.StdEncoding.EncodeToString(inner))
		case 1:
			inner = []byte(hex.EncodeToString(inner))
		default:
			inner = []byte(url.QueryEscape(string(inner)) + "%20")
		}
	}
	var b bytes.Buffer
	for b.Len() < size {
		b.Write(inner)
		b.WriteByte('\n')
	}
	return b.Bytes()[:size]
}

// escapeTail ends a run of random base64 with one percent escape, so
// a decode pass runs after the first.
const escapeTail = " see http://example.com/a%20b for more"

// randomBase64 returns size bytes of one base64 run of random bytes,
// without line breaks: a run as long as the content, for the patterns
// that read word characters and for the decode pass.
func randomBase64(size int, rng *rand.Rand) []byte {
	raw := make([]byte, base64.StdEncoding.DecodedLen(size))
	for i := range raw {
		raw[i] = byte(rng.Uint32())
	}
	return []byte(base64.StdEncoding.EncodeToString(raw))[:size]
}

// escapedText returns size bytes of lines of random word characters,
// each with a percent escape nested maxDecodeDepth deep at its end, so
// every decode pass finds runs close enough together that it keeps the
// whole text.
func escapedText(set *ruleSet, size int, rng *rand.Rand) []byte {
	const words = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_"
	escape := "%41"
	for range maxDecodeDepth - 1 {
		escape = "%25" + escape[1:]
	}
	var b bytes.Buffer
	for b.Len() < size {
		b.Write(filler(set, words, rng))
		b.WriteString(escape + "\n")
	}
	return b.Bytes()[:size]
}

// BenchmarkScanWorstCase scans content at MaxSize and records the time
// and allocations of each kind (C08-git; S06-18-secret-scanner,
// "Bounds"): every rule's keywords, nested encodings, one run of random
// base64 with and without a percent escape after it, and lines of word
// characters that each end in an escape nested five deep. FileTimeout records its times.
func BenchmarkScanWorstCase(b *testing.B) {
	set := mustRules(b)
	cases := []struct {
		name    string
		content []byte
	}{
		{"keywords", keywordText(set, MaxSize, rand.New(rand.NewPCG(1, 1)))},
		{"nested", nestedText(set, MaxSize, rand.New(rand.NewPCG(2, 2)))},
		{"base64", randomBase64(MaxSize, rand.New(rand.NewPCG(3, 3)))},
		{"base64-escape", append(randomBase64(MaxSize-len(escapeTail), rand.New(rand.NewPCG(4, 4))), escapeTail...)},
		{"escapes", escapedText(set, MaxSize, rand.New(rand.NewPCG(5, 5)))},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.content)))
			for b.Loop() {
				res, err := scan(context.Background(), defaultRules, time.Hour, Input{
					Path: "file", Size: int64(len(tc.content)), Content: bytes.NewReader(tc.content),
				})
				if err != nil {
					b.Fatalf("scan: %v", err)
				}
				if res.Matched {
					b.Fatalf("the worst case matched %s, so the scan stopped early", res.RuleID)
				}
			}
		})
	}
}
