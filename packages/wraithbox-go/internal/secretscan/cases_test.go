package secretscan

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"math/rand/v2"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// secretFor returns a text that the rule with this ID matches, built
// from its pattern at run time.
func secretFor(t *testing.T, id string, seed uint64) string {
	t.Helper()
	set := mustRules(t)
	for i := range set.rules {
		if set.rules[i].id == id {
			s := sample(set, &set.rules[i], rand.New(rand.NewPCG(seed, 946)))
			if s == "" {
				t.Fatalf("no text for %s", id)
			}
			return s
		}
	}
	t.Fatalf("no rule %s", id)
	return ""
}

func mustMatch(t *testing.T, name, path string, content []byte, scanArchives bool) {
	t.Helper()
	res, err := Scan(context.Background(), Input{
		Path: path, Size: int64(len(content)), Content: bytes.NewReader(content), ScanArchives: scanArchives,
	})
	if err != nil || !res.Matched {
		t.Errorf("%s: scan = %+v, %v; want a match", name, res, err)
	}
}

func mustFail(t *testing.T, name string, in Input, rule string, secret string) {
	t.Helper()
	res, err := Scan(context.Background(), in)
	if RuleOf(err) != rule || res.Matched {
		t.Errorf("%s: scan = %+v, %v; want %s", name, res, err, rule)
	}
	checkNoSecretBytes(t, []byte(secret), "", res, err)
}

func utf16With(bom []byte, s string, bigEndian bool) []byte {
	out := append([]byte(nil), bom...)
	for _, u := range utf16.Encode([]rune(s)) {
		if bigEndian {
			out = append(out, byte(u>>8), byte(u))
		} else {
			out = append(out, byte(u), byte(u>>8))
		}
	}
	return out
}

// TestEncodedSecretsMatch is C08-git's case for the decode passes and
// for UTF-16: the same secret matches in base64, in hex, percent-encoded,
// nested, in UTF-16 text with a byte order mark, and in the middle of
// binary bytes.
func TestEncodedSecretsMatch(t *testing.T) {
	secret := secretFor(t, "github-pat", 1)
	b64 := base64.StdEncoding.EncodeToString([]byte(secret))
	binary := make([]byte, 4096)
	for i := range binary {
		binary[i] = byte(i * 7)
	}
	cases := map[string][]byte{
		"plain":            []byte(secret),
		"base64":           []byte("data: " + b64 + "\n"),
		"base64 url":       []byte(base64.RawURLEncoding.EncodeToString([]byte(secret))),
		"hex":              []byte("x=" + hex.EncodeToString([]byte(secret))),
		"percent":          []byte("q=" + url.QueryEscape("token "+secret) + "%20"),
		"base64 of base64": []byte(base64.StdEncoding.EncodeToString([]byte(b64))),
		"hex of base64":    []byte(hex.EncodeToString([]byte(b64))),
		"utf-16 le":        utf16With([]byte{0xFF, 0xFE}, "text "+secret+"\n", false),
		"utf-16 be":        utf16With([]byte{0xFE, 0xFF}, "text "+secret+"\n", true),
		"in binary":        append(append(append([]byte{}, binary...), secret...), binary...),
		// The raw bytes are scanned as well as the decoded form: an
		// ASCII secret of even length after a UTF-16 mark.
		"ascii after a utf-16 mark": append([]byte{0xFF, 0xFE}, evenLength(secret)...),
	}
	for name, content := range cases {
		mustMatch(t, name, "file", content, false)
	}
}

// TestDecodedInPlace is C08-git's case for a run decoded in its text:
// the keyword before an encoded run stays plain, and the rule needs it
// next to the decoded secret, as gitleaks' decoding at the pin gives.
func TestDecodedInPlace(t *testing.T) {
	rng := rand.New(rand.NewPCG(10, 946))
	slashed := func(n int) string {
		b := []byte(randomToken(rng, n))
		b[n/3], b[2*n/3] = '/', '+'
		return string(b)
	}
	uuid := func() string {
		const hexDigits = "0123456789abcdef"
		b := make([]byte, 36)
		for i := range b {
			b[i] = hexDigits[rng.IntN(16)]
		}
		b[8], b[13], b[18], b[23] = '-', '-', '-', '-'
		return string(b)
	}
	pat := secretFor(t, "github-pat", 11)
	cases := map[string]string{
		"percent-encoded base64 secret": "client_secret=" + url.QueryEscape(slashed(28)+"=="),
		"percent-encoded webhook URL":   "hook=" + url.QueryEscape(secretFor(t, "slack-webhook-url", 12)),
		"percent-encoded secret key":    "aws_secret_access_key=" + url.QueryEscape(slashed(40)),
		"base64 of a UUID":              "heroku: " + base64.StdEncoding.EncodeToString([]byte(uuid())),
		"one percent-encoded letter":    "%" + hex.EncodeToString([]byte(pat[:1])) + pat[1:],
	}
	// The passes after the first read only the text near a decoded run.
	// A secret far from the content's start and from another decoded run
	// still matches.
	far := strings.Repeat("plain text. ", 500)
	cases["far from another run"] = "a%20b\n" + far + "\n" + cases["percent-encoded base64 secret"] + "\n" + far + "\nc%20d"
	for name, content := range cases {
		mustMatch(t, name, "file", []byte(content), false)
	}
}

func evenLength(s string) []byte {
	if len(s)%2 == 1 {
		s += "\n"
	}
	return []byte(s)
}

// TestLeftOutFeaturesDontHideSecrets is C08-git's case for what the
// matcher leaves out of gitleaks' rules: the line allowlists, the path
// allowlists, the gitleaks:allow comment, and a rule's path scope.
func TestLeftOutFeaturesDontHideSecrets(t *testing.T) {
	pat := secretFor(t, "github-pat", 2)
	generic := "auth_token = \"" + randomToken(rand.New(rand.NewPCG(3, 3)), 32) + "\""
	freemius := secretFor(t, "freemius-secret-key", 4)
	cases := []struct {
		name, path, content string
	}{
		{"line allowlist of generic-api-key", "Dockerfile", generic + " import { a } from 'b'; RUN --mount=type=secret,"},
		{"global path allowlist", "go.sum", pat},
		{"path allowlist in node_modules", "node_modules/x/index.js", pat},
		{"gitleaks:allow comment", "main.go", "token := \"" + pat + "\" // gitleaks:allow"},
		{"path scope of freemius-secret-key", "notes.txt", freemius},
	}
	for _, tc := range cases {
		mustMatch(t, tc.name, tc.path, []byte(tc.content), false)
	}
}

func randomToken(rng *rand.Rand, n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = chars[rng.IntN(len(chars))]
	}
	return string(b)
}

// TestPathRule is C08-git's case for pkcs12-file, which matches a file
// by its path alone.
func TestPathRule(t *testing.T) {
	for _, path := range []string{"cert.p12", "keys/Cert.PFX"} {
		res, err := Scan(context.Background(), Input{Path: path})
		if err != nil || res.RuleID != "pkcs12-file" {
			t.Errorf("%s: scan = %+v, %v; want pkcs12-file", path, res, err)
		}
	}
	res, err := Scan(context.Background(), Input{Path: "cert.p12.txt", Content: strings.NewReader("hello")})
	if err != nil || res.Matched {
		t.Errorf("cert.p12.txt: scan = %+v, %v; want clean", res, err)
	}
}

// TestUndecodable is C08-git's case for content the matcher can't
// decode: UTF-16 of odd length or with an unpaired surrogate, and a
// UTF-32 byte order mark.
func TestUndecodable(t *testing.T) {
	secret := secretFor(t, "github-pat", 5)
	cases := map[string][]byte{
		"odd length":          append(utf16With([]byte{0xFF, 0xFE}, secret, false), 'x'),
		"lone high surrogate": append(utf16With([]byte{0xFF, 0xFE}, secret, false), 0x00, 0xD8, 'a', 0x00),
		"high at the end":     append(utf16With([]byte{0xFE, 0xFF}, secret, true), 0xD8, 0x00),
		"lone low surrogate":  append(utf16With([]byte{0xFE, 0xFF}, secret, true), 0xDC, 0x00),
		"utf-32 le":           append([]byte{0xFF, 0xFE, 0x00, 0x00}, secret...),
		"utf-32 be":           append([]byte{0x00, 0x00, 0xFE, 0xFF}, secret...),
	}
	for name, content := range cases {
		mustFail(t, name, Input{Path: "f", Size: int64(len(content)), Content: bytes.NewReader(content)}, RuleUndecodable, secret)
	}
	pair := utf16With([]byte{0xFF, 0xFE}, "\U0001F600 "+secret, false)
	mustMatch(t, "surrogate pair", "f", pair, false)
}

// countingReader counts the bytes read from it.
type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// failingReader returns its bytes and then err.
type failingReader struct {
	data []byte
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if len(f.data) == 0 {
		return 0, f.err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

// TestContentThatDoesntFit checks that a scan fails, and never comes
// back clean, when the content can't be read, is missing, or ends
// before its size. A path rule still matches without content.
func TestContentThatDoesntFit(t *testing.T) {
	readErr := errors.New("disk on fire")
	cases := map[string]Input{
		"failing reader": {Path: "f", Size: 8, Content: &failingReader{data: []byte("abc"), err: readErr}},
		"nil content":    {Path: "f", Size: 8},
		"short content":  {Path: "f", Size: 8, Content: strings.NewReader("abc")},
	}
	for name, in := range cases {
		res, err := Scan(context.Background(), in)
		if err == nil || res.Matched || RuleOf(err) != "" {
			t.Errorf("%s: scan = %+v, %v; want a read error", name, res, err)
		}
	}
	res, err := Scan(context.Background(), Input{Path: "f", Size: 8, Content: &failingReader{err: readErr}})
	if !errors.Is(err, readErr) {
		t.Errorf("failing reader: scan = %+v, %v; want the reader's error", res, err)
	}
	res, err = Scan(context.Background(), Input{Path: "cert.p12", Size: 8})
	if err != nil || res.RuleID != "pkcs12-file" {
		t.Errorf("a .p12 path without content: scan = %+v, %v; want pkcs12-file", res, err)
	}
}

// TestTooLarge is C08-git's case for the cap: content over MaxSize
// gives secret-scan-too-large, and none of it is read. Content longer
// than its stated size is cut off once it passes the cap.
func TestTooLarge(t *testing.T) {
	secret := secretFor(t, "github-pat", 6)
	big := bytes.Repeat([]byte(secret+"\n"), MaxSize/len(secret)+2)
	r := &countingReader{r: bytes.NewReader(big)}
	mustFail(t, "stated size over the cap", Input{Path: "f", Size: int64(len(big)), Content: r}, RuleTooLarge, secret)
	if r.n != 0 {
		t.Errorf("%d bytes were read of content over the cap", r.n)
	}
	r = &countingReader{r: bytes.NewReader(big)}
	mustFail(t, "stated size under the cap", Input{Path: "f", Size: 10, Content: r}, RuleTooLarge, secret)
	if r.n > MaxSize+1 {
		t.Errorf("%d bytes were read, more than the cap and one", r.n)
	}
	atCap := bytes.Repeat([]byte("a"), MaxSize)
	res, err := Scan(context.Background(), Input{Path: "f", Size: MaxSize, Content: bytes.NewReader(atCap)})
	if err != nil || res.Matched {
		t.Errorf("content at the cap: scan = %+v, %v; want clean", res, err)
	}
}

// TestTimeout is C08-git's case for the deadline: an expired context
// gives secret-scan-timeout, and a deadline that passes during a scan
// of a file at the cap ends it within one pattern's call, with no
// goroutine of the scan left running.
func TestTimeout(t *testing.T) {
	secret := secretFor(t, "github-pat", 7)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := Scan(ctx, Input{Path: "f", Size: int64(len(secret)), Content: strings.NewReader(secret)})
	if RuleOf(err) != RuleTimeout || res.Matched {
		t.Errorf("cancelled context: scan = %+v, %v; want %s", res, err, RuleTimeout)
	}
	checkNoSecretBytes(t, []byte(secret), "", res, err)

	set := mustRules(t)
	content := keywordText(set, MaxSize, rand.New(rand.NewPCG(8, 8)))
	before := runtime.NumGoroutine()
	const deadline = 50 * time.Millisecond
	ctx, cancel = context.WithTimeout(context.Background(), deadline)
	defer cancel()
	start := time.Now()
	_, err = Scan(ctx, Input{Path: "f", Size: int64(len(content)), Content: bytes.NewReader(content)})
	elapsed := time.Since(start)
	if RuleOf(err) != RuleTimeout {
		t.Fatalf("scan past its deadline: %v, want %s", err, RuleTimeout)
	}
	// One pattern's call over 4 MiB can take up to 7.3 s on an Apple M6
	// (S06-18-secret-scanner, "Bounds"), and the scan overruns its
	// deadline by at most one call. The bound leaves room for a slower machine
	// and the race detector.
	if elapsed > deadline+30*time.Second {
		t.Errorf("the scan ended %v after it started, its deadline was %v", elapsed, deadline)
	}
	t.Logf("a scan with a deadline of %v ended after %v", deadline, elapsed)
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("%d goroutines after the scan, %d before", after, before)
	}
}

// TestArchives is C08-git's case for the archive refusal: each format
// gives secret-scan-archive by its content under a name without its
// extension, a text file named .zip is scanned, and with ScanArchives
// each archive is scanned as raw bytes.
func TestArchives(t *testing.T) {
	secret := secretFor(t, "github-pat", 9)
	for name, content := range archives(t, secret) {
		mustFail(t, name, Input{Path: "data", Size: int64(len(content)), Content: bytes.NewReader(content)}, RuleArchive, secret)
		mustMatch(t, name+" with ScanArchives", "data", content, true)
	}
	mustMatch(t, "text named .zip", "notes.zip", []byte(secret), false)
	for _, text := range []string{"BZh9 is text", "PK is text", "Rar! is text"} {
		res, err := Scan(context.Background(), Input{Path: "data", Size: int64(len(text)), Content: strings.NewReader(text)})
		if err != nil || res.Matched {
			t.Errorf("%q: scan = %+v, %v; want clean", text, res, err)
		}
	}
}

// archives returns one file of each format the carry-ins refuse, each
// holding secret as stored, uncompressed bytes.
func archives(t *testing.T, secret string) map[string][]byte {
	t.Helper()
	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	f, err := zw.CreateHeader(&zip.FileHeader{Name: "a.txt", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte(secret))
	_ = zw.Close()
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	_ = tw.WriteHeader(&tar.Header{Name: "a.txt", Mode: 0o600, Size: int64(len(secret))})
	_, _ = tw.Write([]byte(secret))
	_ = tw.Close()
	var g bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&g, gzip.NoCompression)
	_, _ = gw.Write([]byte(secret))
	_ = gw.Close()
	tail := []byte("\n" + secret + "\n")
	with := func(magic ...byte) []byte { return append(magic, tail...) }
	return map[string][]byte{
		"zip": z.Bytes(),
		// A self-extracting zip: a stub before the zip file.
		"zip after a stub": append([]byte("#!/bin/sh\nexit 0\n"), z.Bytes()...),
		"tar":              tb.Bytes(),
		"gzip":             g.Bytes(),
		"bzip2":            with('B', 'Z', 'h', '9', 0x31, 0x41, 0x59, 0x26, 0x53, 0x59),
		"xz":               with(0xFD, '7', 'z', 'X', 'Z', 0x00),
		"zstd":             with(0x28, 0xB5, 0x2F, 0xFD),
		"7z":               with('7', 'z', 0xBC, 0xAF, 0x27, 0x1C),
		"rar":              with('R', 'a', 'r', '!', 0x1A, 0x07, 0x01, 0x00),
	}
}
