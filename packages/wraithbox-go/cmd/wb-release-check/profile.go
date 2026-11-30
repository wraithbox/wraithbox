package main

import "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"

// profile is wb-release-check's compiled-in Seatbelt profile
// (S04-05-helper-programs, "`wb-release-check`", SEC12-least-privilege).
// It allows nothing: the check reads and writes only its inherited
// descriptors, which need no rule, and it denies files, the network,
// the secret store and starting programs, so the deny probe's read of
// /etc/passwd fails (internal/platform/selfsandbox). In
// child_darwin_test.go, TestConfined checks the denied file, network
// and program probes and the descriptor reads. A rule added here is a
// change to S04-05-helper-programs first.
var profile = selfsandbox.Profile{
	Name: "wb-release-check",
	Text: `(version 1)
(deny default)
`,
}
