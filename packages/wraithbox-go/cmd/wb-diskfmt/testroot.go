//go:build wbtestdataroot

package main

import (
	"errors"
	"log/slog"
	"path/filepath"
)

// testDataRoot is <data> of a test build: the needs-vm test builds
// wb-diskfmt with the tag wbtestdataroot and sets this with
// `-ldflags=-X main.testDataRoot=<data>` (S06-05-disks, "Test data
// root"). A build without the tag has neither this file nor any other
// source of <data> than the user database. The bundle check refuses a
// Go program built with the tag (S17-01-bundle, "The entitlement
// check").
var testDataRoot string

// init replaces dataDir with the test data root. A test build without
// an absolute root refuses to start (rulePaths), so it never falls back
// to the real <data>.
func init() {
	dataDir = func(log *slog.Logger) (string, error) {
		if !filepath.IsAbs(testDataRoot) {
			return "", errors.New("the test build has no absolute test data root")
		}
		log.Info("test data root", slog.String("data", testDataRoot))
		return testDataRoot, nil
	}
}
