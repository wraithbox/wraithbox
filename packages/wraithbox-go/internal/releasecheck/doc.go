// Package releasecheck is the check of a Claude Code release that
// wb-release-check runs (S14-01-install, "Check";
// S04-05-helper-programs, "`wb-release-check`"). The records between it
// and wb-hostd are in internal/releasecheck/record.
//
// The manifest, its signature and the binary are bytes from the
// network. Only wb-release-check, confined, parses them
// (SEC12-least-privilege). Every parser here has a fuzz target.
package releasecheck
