// Package agent is the interface between Wraith Box and the agent it runs
// in a guest (S14-00-claude-in-guest, "Agent interface"). Claude Code,
// in internal/agent/claude, is the only agent in V1.
//
// Each program's main constructs the agent and passes an Agent down, so
// no other package imports internal/agent/claude. The interface holds
// what Claude Code needs and no general design. This first part has the
// two parts the image build uses, Install and GuestInstructions. The
// configuration carry-in, the credential bindings, the command, the
// launch and the endpoint profile join it with the work that uses them.
package agent

import "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"

// Agent is what an agent supplies (S14-00-claude-in-guest, "Agent
// interface").
type Agent interface {
	// Install is how the image build gets and checks the agent's build
	// (S14-01-install).
	Install() Install
	// GuestInstructions is the managed instructions file the image
	// installs (S14-04-commands-and-endpoints, "Guest instructions").
	GuestInstructions() GuestInstructions
}

// Install is how the image build gets the agent's release and checks it
// (S14-01-install, "Download" and "Check").
type Install struct {
	// Releases holds the release files for each guest operating system.
	Releases map[platform.OS]Release
	// ReleaseKey is the armored OpenPGP public key that signs each
	// release's manifest. It is compiled in, and never downloaded.
	ReleaseKey []byte
	// MinimumVersion is the oldest release a build installs, as
	// MAJOR.MINOR.PATCH.
	MinimumVersion string
}

// Release is where one guest operating system's files are in a release,
// relative to the release's directory, and where the binary goes in the
// guest.
type Release struct {
	// Manifest is the release's manifest file.
	Manifest string
	// Signature is the manifest's detached signature file.
	Signature string
	// Platform is the manifest's name for the guest's platform, such as
	// darwin-arm64.
	Platform string
	// BinaryName is the binary's file name, which the manifest's entry
	// for Platform must give.
	BinaryName string
	// GuestPath is the absolute path the image installs the binary at.
	GuestPath string
}

// BinaryPath is the binary's path relative to the release's directory:
// Platform/BinaryName.
func (r Release) BinaryPath() string { return r.Platform + "/" + r.BinaryName }

// GuestInstructions is the managed instructions file the image installs
// with the binary (S14-04-commands-and-endpoints, "Guest instructions").
type GuestInstructions struct {
	// Path is the file's absolute path in the guest.
	Path string
	// Text is the file's contents.
	Text string
}
