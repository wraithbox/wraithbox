package main

import "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"

// profile is wb-download's compiled-in Seatbelt profile, the text of
// S17-03-downloads, "Confinement" (SEC12-least-privilege). Its one
// parameter, BUNDLE, is the real path of the bundle whose program it is,
// worked out before confinement.
//
// It allows HTTPS out on port 443, DNS, the resolver's files, trustd for
// the TLS check against the system roots, the bundle's metadata, and the
// routing table sysctl that getifaddrs reads for the upstream address
// rule (S07-07-hosts-and-modes, "Upstream address"). The inherited
// descriptors need no rule. It denies files, the secret store and
// starting programs, so the deny probe's read of /etc/passwd fails
// (internal/platform/selfsandbox). In child_darwin_test.go,
// TestConfined checks the denied file, network and program probes and
// the interface read, and TestLiveChannel, opt-in, checks DNS, TLS and
// port 443. Without the sysctl rule the interface read fails with
// EPERM (measured on macOS 27.2). A rule beyond this list is a change to
// S17-03-downloads first.
var profile = selfsandbox.Profile{
	Name: "wb-download",
	Text: `(version 1)
(deny default)
(allow network-outbound (remote tcp "*:443"))
(allow network-outbound (remote udp "*:53"))
(allow network-outbound (literal "/private/var/run/mDNSResponder"))
(allow file-read-metadata (literal "/etc") (literal "/var"))
(allow file-read* (literal "/private/etc/resolv.conf")
  (literal "/private/var/run/resolv.conf") (literal "/private/etc/hosts"))
(allow mach-lookup (global-name "com.apple.trustd.agent"))
(allow file-read-metadata (literal (param "BUNDLE")))
(allow sysctl-read (sysctl-name-prefix "net.routetable"))
`,
}
