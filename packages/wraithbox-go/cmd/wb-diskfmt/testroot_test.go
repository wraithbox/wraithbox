//go:build wbtestdataroot

package main

import (
	"log/slog"
	"testing"
)

// TestTestDataRoot runs only with `go test -tags wbtestdataroot`. A test
// build takes <data> from testDataRoot, and refuses to start without an
// absolute one rather than fall back to the user database
// (S06-05-disks, "Test data root"). The appbundle tests build wb-diskfmt
// with the tag on every run, so this file always compiles.
func TestTestDataRoot(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	old := testDataRoot
	t.Cleanup(func() { testDataRoot = old })
	for _, root := range []string{"", "relative/data"} {
		testDataRoot = root
		if got, err := dataDir(log); err == nil {
			t.Errorf("test data root %q: dataDir = %q, want a refusal", root, got)
		}
	}
	testDataRoot = "/scratch/data"
	if got, err := dataDir(log); err != nil || got != testDataRoot {
		t.Errorf("dataDir = %q, %v; want %q", got, err, testDataRoot)
	}
}
