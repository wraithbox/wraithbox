package shell

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
)

// terminfoDB returns a terminfo database with an empty entry for each
// name, filed under its first byte's two hex digits, as macOS does.
func terminfoDB(t testing.TB, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		writeEntry(t, filepath.Join(dir, fmt.Sprintf("%02x", name[0])), name)
	}
	return dir
}

func writeEntry(t testing.TB, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestGuestTerm: a known TERM crosses unchanged, and an unknown or a
// malformed one becomes FallbackTerm with its rule (I474). Nothing
// outside the database's directories counts as an entry.
func TestGuestTerm(t *testing.T) {
	db := terminfoDB(t, "xterm-256color", "screen.xterm-256color", "lterm")
	// The layout of most systems: the first byte itself.
	letters := t.TempDir()
	writeEntry(t, filepath.Join(letters, "k"), "kitty")
	// A directory with an entry's name isn't an entry.
	if err := os.MkdirAll(filepath.Join(db, "64", "dir-entry"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A file next to the database, which a lookup by a path could reach.
	outside := filepath.Join(filepath.Dir(db), "outside")
	writeEntry(t, filepath.Dir(db), "outside")
	// A link to a file out of the database, and a first-letter
	// directory that is a link out of it, aren't entries.
	if err := os.Symlink(outside, filepath.Join(db, "6c", "linked")); err != nil {
		t.Fatal(err)
	}
	away := t.TempDir()
	writeEntry(t, away, "away")
	if err := os.Symlink(away, filepath.Join(letters, "a")); err != nil {
		t.Fatal(err)
	}
	dirs := []string{letters, db}
	for _, tc := range []struct {
		name, term, want, rule string
	}{
		{"known", "xterm-256color", "xterm-256color", ""},
		{"known with a dot", "screen.xterm-256color", "screen.xterm-256color", ""},
		{"known by first letter", "kitty", "kitty", ""},
		{"unknown", "xterm-ghostty", FallbackTerm, RuleTermUnknown},
		{"other case", "XTERM-256color", FallbackTerm, RuleTermUnknown},
		{"directory", "dir-entry", FallbackTerm, RuleTermUnknown},
		{"link to a file", "linked", FallbackTerm, RuleTermUnknown},
		{"in a linked directory", "away", FallbackTerm, RuleTermUnknown},
		{"at the cap", strings.Repeat("a", maxTermName), FallbackTerm, RuleTermUnknown},
		{"empty", "", FallbackTerm, RuleTermMalformed},
		{"over the cap", strings.Repeat("a", maxTermName+1), FallbackTerm, RuleTermMalformed},
		{"dot dot", "..", FallbackTerm, RuleTermMalformed},
		{"dot", ".", FallbackTerm, RuleTermMalformed},
		{"traversal", "../../outside", FallbackTerm, RuleTermMalformed},
		{"absolute", outside, FallbackTerm, RuleTermMalformed},
		{"slash", "78/xterm-256color", FallbackTerm, RuleTermMalformed},
		{"leading dash", "-xterm", FallbackTerm, RuleTermMalformed},
		{"space", "xterm 256color", FallbackTerm, RuleTermMalformed},
		{"pipe", "xterm|ghostty", FallbackTerm, RuleTermMalformed},
		{"control byte", "xterm\x1b", FallbackTerm, RuleTermMalformed},
		{"high byte", "xterm-\xc3\xa9", FallbackTerm, RuleTermMalformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, rule := guestTerm(dirs, tc.term)
			if got != tc.want || rule != tc.rule {
				t.Errorf("guestTerm(%q) = %q, %q, want %q, %q", tc.term, got, rule, tc.want, tc.rule)
			}
		})
	}
}

// TestGuestTermNoDatabase: with no database, every TERM is replaced.
func TestGuestTermNoDatabase(t *testing.T) {
	if got, rule := guestTerm(nil, "xterm-256color"); got != FallbackTerm || rule != RuleTermUnknown {
		t.Errorf("guestTerm = %q, %q, want %q, %q", got, rule, FallbackTerm, RuleTermUnknown)
	}
}

// TestWithGuestTerm: only TERM changes, in its place, the setup itself
// doesn't, and a setup without TERM stays without it.
func TestWithGuestTerm(t *testing.T) {
	db := []string{terminfoDB(t, "xterm-256color")}
	env := []*terminalv1.EnvVar{
		{Name: "LANG", Value: "en_US.UTF-8"}, {Name: "TERM", Value: "xterm-ghostty"}, {Name: "COLORTERM", Value: "truecolor"},
	}
	got, sub := withGuestTerm(db, env)
	want := []string{"LANG=en_US.UTF-8", "TERM=xterm-256color", "COLORTERM=truecolor"}
	if s := pairs(got); !slices.Equal(s, want) {
		t.Errorf("env %q, want %q", s, want)
	}
	if sub == nil || sub.rule != RuleTermUnknown || sub.requested != "xterm-ghostty" {
		t.Errorf("substitution %+v, want %s of xterm-ghostty", sub, RuleTermUnknown)
	}
	if env[1].GetValue() != "xterm-ghostty" {
		t.Error("the setup's own TERM changed")
	}
	got, sub = withGuestTerm(db, env[:1])
	if s := pairs(got); !slices.Equal(s, []string{"LANG=en_US.UTF-8"}) || sub != nil {
		t.Errorf("env without TERM %q, substitution %+v", s, sub)
	}
	if _, sub = withGuestTerm(db, []*terminalv1.EnvVar{{Name: "TERM", Value: "xterm-256color"}}); sub != nil {
		t.Errorf("known TERM substituted: %+v", sub)
	}
}

func pairs(env []*terminalv1.EnvVar) []string {
	out := make([]string, 0, len(env))
	for _, v := range env {
		out = append(out, v.GetName()+"="+v.GetValue())
	}
	return out
}

// FuzzGuestTerm: whatever the host sends, the session's TERM is the
// value itself only when it is a well-formed name with an entry, and
// FallbackTerm otherwise. A name is looked up only when it has the form
// S16-03-around-the-stream gives, which the fuzz body states on its own.
func FuzzGuestTerm(f *testing.F) {
	for _, s := range []string{"xterm-256color", "kitty", "xterm-ghostty", "", "..", "../x", "/etc/passwd", "a\x00b", "x/../78/xterm-256color"} {
		f.Add(s)
	}
	letters := f.TempDir()
	writeEntry(f, filepath.Join(letters, "k"), "kitty")
	dirs := []string{letters, terminfoDB(f, "xterm-256color")}
	f.Fuzz(func(t *testing.T, term string) {
		got, rule := guestTerm(dirs, term)
		switch {
		case rule == "" && (got != term || term != "xterm-256color" && term != "kitty"):
			t.Fatalf("guestTerm(%q) kept %q", term, got)
		case rule != "" && got != FallbackTerm:
			t.Fatalf("guestTerm(%q) = %q with rule %s", term, got, rule)
		case rule != RuleTermMalformed && !wellFormed(term):
			t.Fatalf("guestTerm(%q) looked up a malformed name", term)
		case rule == RuleTermMalformed && wellFormed(term):
			t.Fatalf("guestTerm(%q) called a well-formed name malformed", term)
		}
	})
}

// wellFormed is the name form of S16-03-around-the-stream, "Terminfo",
// written apart from termNameOK: 1 to 128 bytes of [A-Za-z0-9._+-],
// starting with a letter or a digit.
var wellFormed = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`).MatchString
