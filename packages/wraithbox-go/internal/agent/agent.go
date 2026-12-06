// Package agent is the interface between Wraith Box and the agent it runs
// in a guest (S14-00-claude-in-guest, "Agent interface"). Claude Code,
// in internal/agent/claude, is the only agent in V1.
//
// Each program's main constructs the agent and passes an Agent down, so
// no other package imports internal/agent/claude. The interface holds
// what Claude Code needs and no general design. It has the two parts the
// image build uses, Install and GuestInstructions, and the parts the
// session start uses: the credential bindings, the command and the
// launch. The configuration carry-in and the endpoint profile join it
// with the work that uses them.
package agent

import "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform"

// Agent is what an agent supplies (S14-00-claude-in-guest, "Agent
// interface").
type Agent interface {
	// Command is the agent's command name and the program wb-guestd
	// starts.
	Command() Command
	// Install is how the image build gets and checks the agent's build
	// (S14-01-install).
	Install() Install
	// GuestInstructions is the managed instructions file the image
	// installs (S14-04-commands-and-endpoints, "Guest instructions").
	GuestInstructions() GuestInstructions
	// CredentialBindings are the kinds of model credential, one binding
	// each (S09-05-credentials, "Credential kinds").
	CredentialBindings() []CredentialBinding
	// Launch is what wb-guestd adds to a session's environment
	// (S06-08-projects-and-sessions, "The environment").
	Launch() Launch
}

// Command is the agent's command name and its program
// (S14-00-claude-in-guest, "Agent interface").
type Command struct {
	// Name is the agent command name for wb (S05-01-agent-commands), and
	// the name the session helper's agent form gives
	// (S06-09-session-lifecycle, "The helper's form").
	Name string
	// Program is the absolute path of the program wb-guestd starts. It
	// is the path the image installs the binary at, and nothing looks it
	// up through PATH (S14-01-install, "Into the image").
	Program string
}

// Launch is what wb-guestd adds to the session's environment
// allowlist (S06-08-projects-and-sessions, "The environment").
type Launch struct {
	// Env are the variables every session of the agent gets, each as
	// NAME=value.
	Env []string
	// HostVariables are the names the host may send in a session start's
	// agent_env: the guest variables of the credential bindings. Their
	// values are placeholders, never credentials
	// (SEC04-no-guest-secrets). wb-guestd refuses any other name with
	// agent-env-name.
	HostVariables []string
}

// Lookup returns the agent of agents whose command name is name.
func Lookup(agents []Agent, name string) (Agent, bool) {
	for _, a := range agents {
		if a.Command().Name == name {
			return a, true
		}
	}
	return nil, false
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

// CredentialKind is a kind of model credential (S09-05-credentials,
// "Credential kinds").
type CredentialKind string

// The kinds of model credential.
const (
	// KindOAuthToken is a long-lived token from `claude setup-token`.
	KindOAuthToken CredentialKind = "oauth-token" //nolint:gosec // G101: the name of a kind, not a credential
	// KindAPIKey is an API key.
	KindAPIKey CredentialKind = "api-key"
)

// CredentialBinding is one kind of model credential: the binding that
// holds it and the guest variable that holds its placeholder
// (S14-00-claude-in-guest, "Agent interface"). The kind is whichever
// binding holds an item: a session start is refused with
// model-credential-missing when none does, and with
// model-credential-ambiguous when more than one does. The header each
// kind injects is with the binding in the built-in policy, because
// wb-proxyd doesn't call the agent interface.
type CredentialBinding struct {
	Kind CredentialKind
	// Binding is the binding name, the <name> of the store item
	// binding/<name> (storeitem.ValidPart).
	Binding string
	// GuestVariable is the environment variable that holds the
	// placeholder in the guest. It never holds the credential
	// (SEC04-no-guest-secrets).
	GuestVariable string
}
