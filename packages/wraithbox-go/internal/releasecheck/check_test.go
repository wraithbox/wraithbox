package releasecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig/pgpsigtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

var (
	keysOnce          sync.Once
	testKey, otherKey *pgpsigtest.Key
	keysErr           error
)

// keys returns the test release key and another key, made once.
func keys(tb testing.TB) (release, other *pgpsigtest.Key) {
	tb.Helper()
	keysOnce.Do(func() {
		testKey, keysErr = pgpsigtest.NewKey(2048)
		if keysErr == nil {
			otherKey, keysErr = pgpsigtest.NewKey(2048)
		}
	})
	if keysErr != nil {
		tb.Fatal(keysErr)
	}
	return testKey, otherKey
}

// testInstall is Claude Code's Install with the test key in place of
// Anthropic's.
func testInstall(tb testing.TB) agent.Install {
	tb.Helper()
	k, _ := keys(tb)
	in := claude.New().Install()
	in.ReleaseKey = k.Armored()
	return in
}

func testPolicy(tb testing.TB) *Policy {
	tb.Helper()
	p, err := NewPolicy(testInstall(tb), platform.MacOS)
	if err != nil {
		tb.Fatal(err)
	}
	return p
}

// testBinary is the binary of the test releases.
var testBinary = []byte("\xcf\xfa\xed\xfe a Mach-O binary")

// manifest is a manifest of version whose darwin-arm64 entry is entry.
// An empty entry leaves the platform out.
func manifest(version, entry string) []byte {
	platforms := `"linux-x64": {"binary": "claude", "checksum": "` + strings.Repeat("0", 64) + `", "size": 1}`
	if entry != "" {
		platforms = `"darwin-arm64": ` + entry + ", " + platforms
	}
	return []byte(`{"version": "` + version + `", "commit": "abc", "buildDate": "2026-11-10T00:00:00Z",
  "manifestSignatureEnforcement": "flag", "platforms": {` + platforms + `}}` + "\n")
}

// entry is a darwin-arm64 entry for binary b named name.
func entry(name string, b []byte) string {
	sum := sha256.Sum256(b)
	return fmt.Sprintf(`{"binary": %q, "checksum": %q, "size": %d}`, name, hex.EncodeToString(sum[:]), len(b))
}

// release is one check's inputs, as bytes.
type release struct {
	requested           string
	manifest, signature []byte
	binary              []byte
}

func (r release) inputs() Inputs {
	return Inputs{
		Requested: r.requested,
		Manifest:  bytes.NewReader(r.manifest),
		Signature: bytes.NewReader(r.signature),
		Binary:    bytes.NewReader(r.binary),
	}
}

// signed is a release of m, signed with k in the form o.
func signed(k *pgpsigtest.Key, requested string, m []byte, o pgpsigtest.Options) release {
	return release{
		requested: requested,
		manifest:  m,
		signature: pgpsigtest.Armor(pgpsig.TypeSignature, k.Sign(m, o)),
		binary:    testBinary,
	}
}

// TestC12ReleaseCheck feeds the check each failure of S14-01-install,
// "Check", and sees each refused with its rule
// (C12-install-and-downloads, "wb-release-check").
func TestC12ReleaseCheck(t *testing.T) {
	k, other := keys(t)
	good := manifest("2.1.311", entry("claude", testBinary))
	ok := signed(k, "2.1.311", good, pgpsigtest.Options{})
	changed := ok
	changed.manifest = bytes.Replace(good, []byte("abc"), []byte("abd"), 1)
	twoPackets := ok
	sig := k.Sign(good, pgpsigtest.Options{})
	twoPackets.signature = pgpsigtest.Armor(pgpsig.TypeSignature, append(bytes.Clone(sig), sig...))
	v3 := ok
	v3.signature = pgpsigtest.Armor(pgpsig.TypeSignature, k.SignV3(good))
	short, long, otherSum := ok, ok, ok
	short.binary = testBinary[:len(testBinary)-1]
	long.binary = append(bytes.Clone(testBinary), 0)
	otherSum.binary = bytes.ToUpper(testBinary)
	notJSON := signed(k, "2.1.311", []byte("version 2.1.311\n"), pgpsigtest.Options{})
	tooLarge := signed(k, "2.1.311", append(bytes.Clone(good), bytes.Repeat([]byte(" "), MaxManifest)...), pgpsigtest.Options{})
	bigSig := ok
	bigSig.signature = append(bytes.Clone(ok.signature), bytes.Repeat([]byte("A"), pgpsig.MaxArmored)...)
	badRequest := ok
	badRequest.requested = "2.1.311 "

	cases := []struct {
		name string
		in   release
		want record.Rule
	}{
		{"a changed manifest byte", changed, record.RuleSignatureInvalid},
		{"a signature by another key", signed(other, "2.1.311", good, pgpsigtest.Options{}), record.RuleSignatureInvalid},
		{"another key naming the release key", signed(other, "2.1.311", good, pgpsigtest.Options{Issuer: k.Fingerprint[:]}), record.RuleSignatureInvalid},
		{"a v3 signature", v3, record.RuleSignatureInvalid},
		{"a text signature", signed(k, "2.1.311", good, pgpsigtest.Options{Type: pgpsigtest.SigText}), record.RuleSignatureInvalid},
		{"two signature packets", twoPackets, record.RuleSignatureInvalid},
		{"a signature over 64 KiB", bigSig, record.RuleSignatureInvalid},
		{"an older version under a newer request", signed(k, "2.1.312", good, pgpsigtest.Options{}), record.RuleVersionMismatch},
		{"a newer version under an older request", signed(k, "2.1.310", good, pgpsigtest.Options{}), record.RuleVersionMismatch},
		{"below 2.1.289", signed(k, "2.1.288", manifest("2.1.288", entry("claude", testBinary)), pgpsigtest.Options{}), record.RuleBelowMinimum},
		{"2.0.999", signed(k, "2.0.999", manifest("2.0.999", entry("claude", testBinary)), pgpsigtest.Options{}), record.RuleBelowMinimum},
		{"no darwin-arm64 entry", signed(k, "2.1.311", manifest("2.1.311", ""), pgpsigtest.Options{}), record.RuleNoPlatform},
		{"another binary", signed(k, "2.1.311", manifest("2.1.311", entry("claude.exe", testBinary)), pgpsigtest.Options{}), record.RuleBinaryName},
		{"a short binary", short, record.RuleBinaryMismatch},
		{"a long binary", long, record.RuleBinaryMismatch},
		{"another checksum", otherSum, record.RuleBinaryMismatch},
		{"a signed manifest that isn't JSON", notJSON, record.RuleManifestInvalid},
		{"a manifest over 1 MiB", tooLarge, record.RuleManifestInvalid},
		{"a request outside the form", badRequest, record.RuleRequestInvalid},
	}
	p := testPolicy(t)
	res := p.Check(ok.inputs())
	if !res.Record.Pass || res.Record.Checksum != sha256.Sum256(testBinary) {
		t.Fatalf("the good release: %+v", res)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := p.Check(tc.in.inputs())
			if res.Record.Pass || res.Record.Rule != tc.want {
				t.Fatalf("Check = %+v, want %s", res, tc.want)
			}
			t.Logf("%s: %s", res.Record.Rule, res.Detail)
		})
	}
}

// The real release 2.1.311, from the stable channel of 2026-11-10:
//
//	testdata/manifest-2.1.311.json from https://downloads.claude.ai/claude-code-releases/2.1.311/manifest.json
//	testdata/manifest-2.1.311.json.sig from https://downloads.claude.ai/claude-code-releases/2.1.311/manifest.json.sig
//
// Both fetched on 2026-11-29. The binary, 276 MB, isn't checked in.
const (
	realManifest  = "testdata/manifest-2.1.311.json"
	realSignature = "testdata/manifest-2.1.311.json.sig"
)

// TestRealRelease checks the real 2.1.311 manifest and signature with
// the compiled-in key: the signature verifies, and the checks reach the
// binary, which a stand-in fails. The real darwin-arm64 checksum is the
// one the record of a pass would carry.
func TestRealRelease(t *testing.T) {
	m, err := os.ReadFile(realManifest)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(realSignature)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPolicy(claude.New().Install(), platform.MacOS)
	if err != nil {
		t.Fatal(err)
	}
	check := func(requested string, m []byte) Result {
		return p.Check(release{requested: requested, manifest: m, signature: sig, binary: testBinary}.inputs())
	}
	res := check("2.1.311", m)
	if res.Record.Rule != record.RuleBinaryMismatch || !strings.Contains(res.Detail, "276185504") {
		t.Fatalf("Check = %+v, want %s on the size", res, record.RuleBinaryMismatch)
	}
	parsed, err := ParseManifest(m, "darwin-arm64")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(parsed.Entry.Checksum[:]); got != "85d8c08707fcfd1e78ffa0204eefbc6ec9e4fe22f375fb2767ef85d957ed3161" {
		t.Errorf("darwin-arm64 checksum %s", got)
	}
	if res := check("2.1.312", m); res.Record.Rule != record.RuleVersionMismatch {
		t.Errorf("a newer request: %+v", res)
	}
	changed := bytes.Replace(m, []byte(`"size": 276185504`), []byte(`"size": 276185505`), 1)
	if res := check("2.1.311", changed); res.Record.Rule != record.RuleSignatureInvalid {
		t.Errorf("a changed size: %+v", res)
	}
	// The same signature checked with the test key fails.
	if res := testPolicy(t).Check(release{requested: "2.1.311", manifest: m, signature: sig, binary: testBinary}.inputs()); res.Record.Rule != record.RuleSignatureInvalid {
		t.Errorf("another key: %+v", res)
	}
}

func TestNewPolicy(t *testing.T) {
	in := testInstall(t)
	if _, err := NewPolicy(in, platform.Linux); err == nil {
		t.Error("a policy for a Linux guest")
	}
	bad := in
	bad.ReleaseKey = []byte("not a key")
	if _, err := NewPolicy(bad, platform.MacOS); err == nil {
		t.Error("a policy with no key")
	}
	bad = in
	bad.MinimumVersion = "2.1"
	if _, err := NewPolicy(bad, platform.MacOS); err == nil {
		t.Error("a policy with no minimum")
	}
}
