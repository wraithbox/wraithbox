package main

import "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"

// DEMO SHORTCUT, branch demo/2026-12-07 only, never to be merged: main's
// profile is (deny default) alone. The demo pass-through dials upstream
// itself, so it needs outbound network and name resolution.
var profile = selfsandbox.Profile{
	Name: "wb-netd",
	Text: `(version 1)
(deny default)
(allow network-outbound)
(allow system-socket)
(allow file-write* file-read* (literal "/private/tmp/wbnetd-demo.log"))
(allow mach-lookup (global-name "com.apple.dnssd.service"))
(allow file-read* (literal "/private/etc/hosts") (literal "/private/etc/resolv.conf") (literal "/private/var/run/resolv.conf") (literal "/private/etc/services"))
`,
}
