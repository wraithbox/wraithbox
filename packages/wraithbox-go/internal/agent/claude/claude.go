// Package claude is Claude Code as the agent of internal/agent: every
// Claude Code specific that Wraith Box compiles in (S14-00-claude-in-guest,
// "Agent interface"). Only a program's main imports it, and passes the
// agent.Agent that New returns down.
package claude

import (
	"bytes"
	_ "embed"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"
)

// releaseKey is Anthropic's Claude Code release key, the armored public
// key from https://downloads.claude.ai/keys/claude-code.asc, fetched on
// 2026-11-29. Its v4 fingerprint is
// 31DD DE24 DDFA B679 F42D 7BD2 BAA9 29FF 1A7E CACE, which
// TestReleaseKeyFingerprint checks (S14-01-install, "Check", check 1).
// Wraith Box never downloads it.
//
//go:embed release-key.asc
var releaseKey []byte

// minimumVersion is the oldest release a build installs: the version
// X01-model-credential measured the model API profile with
// (S14-01-install, "Check", check 3).
const minimumVersion = "2.1.289"

// The files of a release, under
// https://downloads.claude.ai/claude-code-releases/<version>/
// (S14-01-install, "Download").
const (
	manifestFile  = "manifest.json"
	signatureFile = "manifest.json.sig"
)

// guestInstructionsPath is Claude Code's managed policy path for
// CLAUDE.md on a macOS guest (S14-04-commands-and-endpoints, "Guest
// instructions").
const guestInstructionsPath = "/Library/Application Support/ClaudeCode/CLAUDE.md"

// guestInstructionsText is the managed CLAUDE.md. It names the limits of
// S14-04-commands-and-endpoints, "Guest instructions": tests through
// xcodebuild and launching a macOS app fail, because the guest has no
// GUI login session; swift test works; and the failure is a Wraith Box
// V1 limit to tell the user about, not to work around.
const guestInstructionsText = `# Wraith Box guest

You are running in a Wraith Box guest: a macOS virtual machine with no
GUI login session.

- Running macOS tests through ` + "`xcodebuild`" + `, such as
  ` + "`xcodebuild test`" + ` of a macOS target, fails here. The error usually
  names ` + "`testmanagerd`" + `. Launching a macOS app fails too. Both need a GUI
  login session, and this guest has none.
- ` + "`swift test`" + ` works. Use it for Swift packages.
- These failures are a limit of Wraith Box V1, not a problem in the
  project. When a task needs one of them, tell the user that Wraith Box
  V1 can't run it, instead of working around it.
`

// The binding names of the model credential, one per kind
// (S09-05-credentials, "Credential kinds"; S14-00-claude-in-guest,
// "Agent interface"). A user stores the credential with
// `wb cred set <name>`.
const (
	bindingOAuthToken = "claude-oauth-token" //nolint:gosec // G101: a binding name, not a credential
	bindingAPIKey     = "anthropic-api-key"  //nolint:gosec // G101: a binding name, not a credential
)

// The guest variables that hold the placeholder of each kind, the ones
// Claude Code reads (S09-05-credentials, "Credential kinds").
const (
	variableOAuthToken = "CLAUDE_CODE_OAUTH_TOKEN" //nolint:gosec // G101: the name of a variable, not a credential
	variableAPIKey     = "ANTHROPIC_API_KEY"       //nolint:gosec // G101: the name of a variable, not a credential
)

// claude is Claude Code as an agent.Agent.
type claude struct{}

// New returns Claude Code as an agent.Agent.
func New() agent.Agent { return claude{} }

// Install is how the image build gets and checks a Claude Code release
// (S14-01-install).
func (claude) Install() agent.Install {
	return agent.Install{
		Releases: map[platform.OS]agent.Release{
			platform.MacOS: {
				Manifest:   manifestFile,
				Signature:  signatureFile,
				Platform:   "darwin-arm64",
				BinaryName: "claude",
				GuestPath:  "/usr/local/bin/claude",
			},
		},
		ReleaseKey:     bytes.Clone(releaseKey),
		MinimumVersion: minimumVersion,
	}
}

// GuestInstructions is the managed CLAUDE.md
// (S14-04-commands-and-endpoints, "Guest instructions").
func (claude) GuestInstructions() agent.GuestInstructions {
	return agent.GuestInstructions{Path: guestInstructionsPath, Text: guestInstructionsText}
}

// CredentialBindings are Claude Code's two kinds of model credential: a
// long-lived token in CLAUDE_CODE_OAUTH_TOKEN, and an API key in
// ANTHROPIC_API_KEY (S09-05-credentials, "Credential kinds"). Each call
// returns a new slice.
func (claude) CredentialBindings() []agent.CredentialBinding {
	return []agent.CredentialBinding{
		{Kind: agent.KindOAuthToken, Binding: bindingOAuthToken, GuestVariable: variableOAuthToken},
		{Kind: agent.KindAPIKey, Binding: bindingAPIKey, GuestVariable: variableAPIKey},
	}
}
