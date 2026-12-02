package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// TestTestDataDir: a test build refuses to start without an absolute
// test data root rather than fall back to the user database, and logs
// the root it takes (S06-05-disks, "Test data root").
func TestTestDataDir(t *testing.T) {
	for _, root := range []string{"", "relative/data", "./data"} {
		var out bytes.Buffer
		if got, err := testDataDir(slog.New(slog.NewJSONHandler(&out, nil)), root); err == nil || got != "" {
			t.Errorf("test data root %q: testDataDir = %q, %v; want a refusal", root, got, err)
		}
		if out.Len() != 0 {
			t.Errorf("test data root %q: logged %s for a root it refused", root, out.String())
		}
	}
	var out bytes.Buffer
	const root = "/scratch/data"
	if got, err := testDataDir(slog.New(slog.NewJSONHandler(&out, nil)), root); err != nil || got != root {
		t.Errorf("testDataDir = %q, %v; want %q", got, err, root)
	}
	if !strings.Contains(out.String(), `"data":"`+root+`"`) {
		t.Errorf("testDataDir logged %s, want the root", out.String())
	}
}
