package claude

import (
	"fmt"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig"
)

// TestReleaseKeyFingerprint: the compiled-in key is Anthropic's Claude
// Code release key, RSA 4096, with the fingerprint S14-01-install,
// "Check", gives.
func TestReleaseKeyFingerprint(t *testing.T) {
	key, err := pgpsig.ParsePublicKey(New().Install().ReleaseKey)
	if err != nil {
		t.Fatal(err)
	}
	const want = "31DD DE24 DDFA B679 F42D 7BD2 BAA9 29FF 1A7E CACE"
	var groups []string
	for i := 0; i < len(key.Fingerprint); i += 2 {
		groups = append(groups, fmt.Sprintf("%02X%02X", key.Fingerprint[i], key.Fingerprint[i+1]))
	}
	if got := strings.Join(groups, " "); got != want {
		t.Errorf("fingerprint %s, want %s", got, want)
	}
	if bits := key.RSA.N.BitLen(); bits != 4096 {
		t.Errorf("an RSA key of %d bits, want 4096", bits)
	}
}

// TestReleaseKeyIsACopy: a caller that changes the key it got doesn't
// change the next caller's.
func TestReleaseKeyIsACopy(t *testing.T) {
	k := New().Install().ReleaseKey
	k[0] = 'x'
	if New().Install().ReleaseKey[0] != '-' {
		t.Fatal("the compiled-in key changed")
	}
}

// TestInstall: the macOS guest's release files are the ones wb-download
// fetches (internal/download/record), and the binary goes to
// /usr/local/bin/claude (S14-01-install, "Into the image").
func TestInstall(t *testing.T) {
	in := New().Install()
	if in.MinimumVersion != "2.1.289" {
		t.Errorf("minimum %s, want 2.1.289", in.MinimumVersion)
	}
	if len(in.Releases) != 1 {
		t.Errorf("%d guest operating systems, want macOS only", len(in.Releases))
	}
	r, ok := in.Releases[platform.MacOS]
	if !ok {
		t.Fatal("no release for a macOS guest")
	}
	got := []string{r.Manifest, r.Signature, r.BinaryPath(), r.Platform, r.BinaryName, r.GuestPath}
	want := []string{record.ClaudeManifest, record.ClaudeSignature, record.ClaudeBinary, "darwin-arm64", "claude", "/usr/local/bin/claude"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("release %q, want %q", got, want)
	}
}

// TestGuestInstructions pins the managed CLAUDE.md's path, and that its
// text names the limits of S14-04-commands-and-endpoints, "Guest
// instructions".
func TestGuestInstructions(t *testing.T) {
	g := New().GuestInstructions()
	if g.Path != "/Library/Application Support/ClaudeCode/CLAUDE.md" {
		t.Errorf("path %q", g.Path)
	}
	for _, want := range []string{"xcodebuild", "no\nGUI login session", "swift test", "Wraith Box V1", "tell the user"} {
		if !strings.Contains(g.Text, want) {
			t.Errorf("the text doesn't name %q:\n%s", want, g.Text)
		}
	}
}
