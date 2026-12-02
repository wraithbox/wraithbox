//go:build wbtestdataroot

package main

import "log/slog"

// testDataRoot is <data> of a test build: the needs-vm test builds
// wb-diskfmt with the tag wbtestdataroot and sets this with
// `-ldflags=-X main.testDataRoot=<data>` (S06-05-disks, "Test data
// root"). A build without the tag has neither this file nor any other
// source of <data> than the user database. The bundle check refuses a
// Go program built with the tag (S17-01-bundle, "The entitlement
// check").
var testDataRoot string

// init replaces dataDir with the test data root, which testDataDir
// checks.
func init() {
	dataDir = func(log *slog.Logger) (string, error) {
		return testDataDir(log, testDataRoot)
	}
}
