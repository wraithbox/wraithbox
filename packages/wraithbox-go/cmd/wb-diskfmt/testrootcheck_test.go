package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

// TestTestDataDir: a test build refuses to start without an absolute
// test data root rather than fall back to the user database, and logs
// the root it takes (S06-05-disks, "Test data root").
func TestTestDataDir(t *testing.T) {
	for _, root := range []string{"", "relative/data", "./data"} {
		requireRefused(t, root)
	}
	// t.TempDir is absolute on every GOOS: on Windows it has a volume,
	// which filepath.IsAbs needs there.
	root := t.TempDir()
	var out bytes.Buffer
	if got, err := testDataDir(slog.New(slog.NewJSONHandler(&out, nil)), root); err != nil || got != root {
		t.Errorf("testDataDir = %q, %v; want %q", got, err, root)
	}
	// Decode the record rather than match its text: JSON escapes the
	// backslashes of a Windows path.
	var record struct{ Data string }
	if err := json.Unmarshal(out.Bytes(), &record); err != nil || record.Data != root {
		t.Errorf("testDataDir logged %s (%v), want the root %q", out.String(), err, root)
	}
}

// requireRefused fails the test unless testDataDir refuses root and
// logs nothing for it.
func requireRefused(t *testing.T, root string) {
	t.Helper()
	var out bytes.Buffer
	if got, err := testDataDir(slog.New(slog.NewJSONHandler(&out, nil)), root); err == nil || got != "" {
		t.Errorf("test data root %q: testDataDir = %q, %v; want a refusal", root, got, err)
	}
	if out.Len() != 0 {
		t.Errorf("test data root %q: logged %s for a root it refused", root, out.String())
	}
}
