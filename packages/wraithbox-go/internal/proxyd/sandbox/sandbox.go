// Package sandbox holds wb-proxyd's compiled-in Seatbelt profile and
// works out its BUNDLE parameter (S04-03-self-sandboxing, "`wb-proxyd`
// and the secret store on macOS"; S04-13-proxyd-start, "Profile";
// SEC12-least-privilege). cmd/wb-proxyd confines itself with it, and
// the host test of internal/proxyd/ca (TestC02HostConfined) runs the CA
// round trip under it, so both use the one profile.
package sandbox

import (
	"fmt"
	"path/filepath"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
)

// ParamBundle names the profile's one parameter: the real path of
// wb-proxyd's helper bundle, Contents/Helpers/wb-proxyd.app.
const ParamBundle = "BUNDLE"

// Program is the name of wb-proxyd's executable and of its helper
// bundle (internal/appbundle, Programs).
const Program = "wb-proxyd"

// Profile is wb-proxyd's profile, the list of S04-03-self-sandboxing,
// "`wb-proxyd` and the secret store on macOS", as X23-sandboxed-daemons
// measured it for I61:
//
//   - outbound TCP to any port, for the upstream connections;
//   - DNS: UDP to port 53, mDNSResponder's socket, the metadata of /etc
//     and /var and the resolver's files, as in S17-03-downloads,
//     "Confinement";
//   - certificate checks: trustd, and the metadata of the bundle;
//   - the two Mach services of the secret store.
//
// It denies files, listening, starting programs, UDP other than DNS and
// the login keychain. The inherited descriptors need no rule. The child
// tests of cmd/wb-proxyd run the program under it and check the deny
// probe, a read outside it, a listen and a connection upstream
// (child_darwin_test.go). A rule beyond this list is a change to
// S04-03-self-sandboxing first.
var Profile = selfsandbox.Profile{
	Name: Program,
	Text: `(version 1)
(deny default)
(allow network-outbound (remote tcp))
(allow network-outbound (remote udp "*:53"))
(allow network-outbound (literal "/private/var/run/mDNSResponder"))
(allow file-read-metadata (literal "/etc") (literal "/var"))
(allow file-read* (literal "/private/etc/resolv.conf")
  (literal "/private/var/run/resolv.conf") (literal "/private/etc/hosts"))
(allow mach-lookup (global-name "com.apple.trustd.agent"))
(allow file-read-metadata (literal (param "` + ParamBundle + `")))
(allow mach-lookup (global-name "com.apple.securityd.xpc" "com.apple.ctkd.token-client"))
`,
}

// Bundle returns the helper bundle of the program at resolved, the
// program's real path: resolved must be
// <dir>/wb-proxyd.app/Contents/MacOS/wb-proxyd, and the bundle is
// <dir>/wb-proxyd.app. The caller resolves the path with
// filepath.EvalSymlinks before it confines itself, as the profile then
// denies the metadata of the bundle's parents.
//
// It doesn't check that the bundle's parent is Contents/Helpers. The
// host tests of `mise run store:host-test` run a team-signed test binary
// from a bundle of its own named wb-proxyd.app, and the parameter only
// lets the profile read the metadata of that one directory.
func Bundle(resolved string) (string, error) {
	macos := filepath.Dir(resolved)
	contents := filepath.Dir(macos)
	app := filepath.Dir(contents)
	if !filepath.IsAbs(resolved) || filepath.Base(resolved) != Program || filepath.Base(macos) != "MacOS" ||
		filepath.Base(contents) != "Contents" || filepath.Base(app) != Program+".app" {
		return "", fmt.Errorf("%s isn't <dir>/%s.app/Contents/MacOS/%s", resolved, Program, Program)
	}
	return app, nil
}
