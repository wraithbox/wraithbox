package sandbox

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestBundle checks the paths Bundle takes and the ones it refuses.
func TestBundle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Wraith Box.app", "Contents", "Helpers")
	app := filepath.Join(root, "wb-proxyd.app")
	good := filepath.Join(app, "Contents", "MacOS", "wb-proxyd")
	if got, err := Bundle(good); err != nil || got != app {
		t.Errorf("Bundle(%q) = %q, %v, want %q", good, got, err, app)
	}
	for _, bad := range []string{
		filepath.Join(root, "wb-proxyd.app", "Contents", "MacOS", "wb-netd"),
		filepath.Join(root, "wb-netd.app", "Contents", "MacOS", "wb-proxyd"),
		filepath.Join(root, "wb-proxyd.app", "Contents", "Resources", "wb-proxyd"),
		filepath.Join(root, "wb-proxyd.app", "Other", "MacOS", "wb-proxyd"),
		filepath.Join(t.TempDir(), "wb-proxyd"),
		filepath.Join("wb-proxyd.app", "Contents", "MacOS", "wb-proxyd"),
		"",
	} {
		if got, err := Bundle(bad); err == nil {
			t.Errorf("Bundle(%q) = %q, want an error", bad, got)
		}
	}
}

// TestProfileParam checks that the profile names its one parameter as
// ParamBundle, the name each caller gives.
func TestProfileParam(t *testing.T) {
	if n := strings.Count(Profile.Text, "(param "); n != 1 ||
		!strings.Contains(Profile.Text, `(param "`+ParamBundle+`")`) {
		t.Errorf("the profile names %d parameters, want only %s:\n%s", n, ParamBundle, Profile.Text)
	}
}
