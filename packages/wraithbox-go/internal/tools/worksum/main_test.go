package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiffLines(t *testing.T) {
	tests := []struct {
		name                string
		want, have          string
		missing, extraLines []string
	}{
		{name: "equal", want: "a\nb\n", have: "a\nb\n"},
		{name: "both empty", want: "", have: ""},
		{name: "missing", want: "a\nb\nc\n", have: "a\n", missing: []string{"b", "c"}},
		{name: "extra", want: "a\n", have: "b\na\n", extraLines: []string{"b"}},
		{name: "both", want: "a\nc\n", have: "b\na\n", missing: []string{"c"}, extraLines: []string{"b"}},
		{name: "CRLF is the same line", want: "a\n", have: "a\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			missing, extra := diffLines([]byte(tt.want), []byte(tt.have))
			if !reflect.DeepEqual(missing, tt.missing) || !reflect.DeepEqual(extra, tt.extraLines) {
				t.Errorf("diffLines = %q, %q; want %q, %q", missing, extra, tt.missing, tt.extraLines)
			}
		})
	}
}

// isolateGit keeps the developer's git configuration (signing, hooks,
// templates) out of the test repositories.
func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
}

// newWorkspace makes a git repository with a go.work that uses one module
// without dependencies, so its fresh go.work.sum is empty and no test
// needs the network. It returns the repository root and the module
// directory.
func newWorkspace(t *testing.T) (root, mod string) {
	t.Helper()
	isolateGit(t)
	// The test's own workspace and flags must not leak into the go
	// commands that worksum runs for the test workspace.
	t.Setenv("GOWORK", "")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "local")
	root = t.TempDir()
	mod = filepath.Join(root, "mod")
	writeFile(t, filepath.Join(root, "go.work"), "go 1.21\n\nuse ./mod\n")
	writeFile(t, filepath.Join(mod, "go.mod"), "module example.com/mod\n\ngo 1.21\n")
	writeFile(t, filepath.Join(mod, "mod.go"), "package mod\n")
	mustGit(t, root, "init", "--quiet")
	mustGit(t, root, "add", ".")
	mustGit(t, root, "commit", "--quiet", "-m", "first")
	return root, mod
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := gitCmd(context.Background(), dir, args...); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

const staleLine = "example.com/gone v1.0.0/go.mod h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"

func TestCheckPassesForAFreshFile(t *testing.T) {
	_, mod := newWorkspace(t)
	var out bytes.Buffer
	if err := check(context.Background(), mod, &out); err != nil {
		t.Fatalf("check: %v", err)
	}
	if !strings.Contains(out.String(), "worksum: ok:") || !strings.Contains(out.String(), rule) {
		t.Errorf("check printed %q, want the decision and the rule", out.String())
	}
}

// A stale go.work.sum in git's index fails, whatever the working tree
// holds, and the message names the fix.
func TestCheckRefusesAStaleFile(t *testing.T) {
	root, mod := newWorkspace(t)
	sum := filepath.Join(root, "go.work.sum")
	writeFile(t, sum, staleLine)
	mustGit(t, root, "add", "go.work.sum")
	err := check(context.Background(), mod, &bytes.Buffer{})
	if err == nil {
		t.Fatal("check passed a stale go.work.sum")
	}
	for _, want := range []string{"1 no longer needed", "unneeded: example.com/gone", "mise run go:worksum", "Never restore"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("check error %q lacks %q", err, want)
		}
	}
	// A Go task running beside the check may have fixed the working
	// tree's file already. The index is still stale, so it still fails,
	// and says to add the file.
	if err := os.Remove(sum); err != nil {
		t.Fatal(err)
	}
	writeFile(t, sum, "")
	err = check(context.Background(), mod, &bytes.Buffer{})
	if err == nil {
		t.Fatal("check passed a stale go.work.sum in the index")
	}
	if !strings.Contains(err.Error(), "`git add` it") {
		t.Errorf("check error %q doesn't say to add the fresh file", err)
	}
}

func TestWriteReplacesAStaleFile(t *testing.T) {
	root, mod := newWorkspace(t)
	sum := filepath.Join(root, "go.work.sum")
	writeFile(t, sum, staleLine)
	var out bytes.Buffer
	if err := write(context.Background(), mod, &out); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := os.ReadFile(sum)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Errorf("go.work.sum after write = %q, want it empty", data)
	}
	if !strings.Contains(out.String(), "0 checksum lines") {
		t.Errorf("write printed %q", out.String())
	}
}

func TestCopyWorkFileRefusesALocalReplace(t *testing.T) {
	root, _ := newWorkspace(t)
	work := filepath.Join(root, "go.work")
	writeFile(t, work, "go 1.21\n\nuse ./mod\n\nreplace example.com/x => ./x\n")
	_, err := copyWorkFile(context.Background(), work, filepath.Join(t.TempDir(), "go.work"))
	if err == nil || !strings.Contains(err.Error(), "local path") {
		t.Fatalf("copyWorkFile = %v, want a refusal of the local replace", err)
	}
}

func TestOutsideAWorkspaceFails(t *testing.T) {
	t.Setenv("GOWORK", "off")
	if code := run(context.Background(), []string{"check"}, &bytes.Buffer{}, &bytes.Buffer{}); code != 1 {
		t.Errorf("check outside a workspace exited %d, want 1", code)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"nope"}, {"check", "write"}} {
		if code := run(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{}); code != 2 {
			t.Errorf("run(%q) exited %d, want 2", args, code)
		}
	}
}
