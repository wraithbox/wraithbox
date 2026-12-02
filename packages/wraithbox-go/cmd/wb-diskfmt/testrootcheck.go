package main

import (
	"errors"
	"log/slog"
	"path/filepath"
)

// testDataDir is the decision of a test build's dataDir (testroot.go):
// it takes the test data root linked into the build, and returns it as
// <data> when it is an absolute path (S06-05-disks, "Test data root").
// Any other root is an error, which checkStart refuses with rulePaths,
// so a test build never falls back to the real <data>. It is in an
// untagged file so that the tests and the linters of every build cover
// it. Only a build with the tag wbtestdataroot calls it.
func testDataDir(log *slog.Logger, root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", errors.New("the test build has no absolute test data root")
	}
	log.Info("test data root", slog.String("data", root))
	return root, nil
}
