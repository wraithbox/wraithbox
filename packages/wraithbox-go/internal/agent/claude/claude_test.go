package claude

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/storeitem"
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

// TestCredentialBindings: two kinds, each with its own binding name and
// the guest variable Claude Code reads for it (S09-05-credentials,
// "Credential kinds"). Each binding name is a valid part of the store
// item binding/<name>.
func TestCredentialBindings(t *testing.T) {
	got := New().CredentialBindings()
	want := []agent.CredentialBinding{
		{Kind: agent.KindOAuthToken, Binding: "claude-oauth-token", GuestVariable: "CLAUDE_CODE_OAUTH_TOKEN"},
		{Kind: agent.KindAPIKey, Binding: "anthropic-api-key", GuestVariable: "ANTHROPIC_API_KEY"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("bindings %+v, want %+v", got, want)
	}
	for _, b := range got {
		if !storeitem.ValidPart(b.Binding) {
			t.Errorf("binding name %q isn't a part of an item name", b.Binding)
		}
		if _, err := storeitem.Parse(storeitem.Prefix + "binding/" + b.Binding); err != nil {
			t.Errorf("binding %q: %v", b.Binding, err)
		}
	}
	got[0].Binding = "changed"
	if New().CredentialBindings()[0].Binding != "claude-oauth-token" {
		t.Error("a caller changed the next caller's bindings")
	}
}

// TestCommand: the command name is claude, and the program is the path
// the image installs the binary at (S14-00-claude-in-guest, "Agent
// interface"; S14-01-install, "Into the image").
func TestCommand(t *testing.T) {
	c := New().Command()
	if c.Name != "claude" || c.Program != "/usr/local/bin/claude" {
		t.Errorf("command %+v", c)
	}
	if c.Program != New().Install().Releases[platform.MacOS].GuestPath {
		t.Error("the started path isn't the installed path")
	}
	if a, ok := agent.Lookup([]agent.Agent{New()}, "claude"); !ok || a.Command() != c {
		t.Error("Lookup doesn't find claude")
	}
	for _, name := range []string{"", "Claude", "claude ", "/usr/local/bin/claude"} {
		if _, ok := agent.Lookup([]agent.Agent{New()}, name); ok {
			t.Errorf("Lookup finds %q", name)
		}
	}
}

// TestLaunch: every session gets the two variables that turn off
// nonessential traffic and updates, and the host may send only the
// placeholder variable of each credential binding
// (S06-08-projects-and-sessions, "The environment").
func TestLaunch(t *testing.T) {
	l := New().Launch()
	wantEnv := []string{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_UPDATES=1"}
	if !slices.Equal(l.Env, wantEnv) {
		t.Errorf("env %q, want %q", l.Env, wantEnv)
	}
	wantHost := []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"}
	if !slices.Equal(l.HostVariables, wantHost) {
		t.Errorf("host variables %q, want %q", l.HostVariables, wantHost)
	}
	var fromBindings []string
	for _, b := range New().CredentialBindings() {
		fromBindings = append(fromBindings, b.GuestVariable)
	}
	if !slices.Equal(l.HostVariables, fromBindings) {
		t.Errorf("host variables %q aren't the bindings' %q", l.HostVariables, fromBindings)
	}
	l.Env[0], l.HostVariables[0] = "changed", "changed"
	if n := New().Launch(); n.Env[0] != wantEnv[0] || n.HostVariables[0] != wantHost[0] {
		t.Error("a caller changed the next caller's launch")
	}
}
