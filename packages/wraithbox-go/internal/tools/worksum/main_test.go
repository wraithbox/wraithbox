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

// write renames a new file over go.work.sum, so neither a symlink at
// go.work.sum nor one planted at the old fixed temporary name makes it
// write outside the workspace.
func TestWriteFollowsNoSymlink(t *testing.T) {
	root, mod := newWorkspace(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "target")
	planted := filepath.Join(outside, "planted")
	writeFile(t, target, staleLine)
	writeFile(t, planted, staleLine)
	sum := filepath.Join(root, "go.work.sum")
	if err := os.Symlink(target, sum); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(planted, sum+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := write(context.Background(), mod, &bytes.Buffer{}); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, f := range []string{target, planted} {
		if data, err := os.ReadFile(f); err != nil || string(data) != staleLine {
			t.Errorf("write changed %s outside the workspace to %q (%v)", f, data, err)
		}
	}
	fi, err := os.Lstat(sum)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() || fi.Size() != 0 {
		t.Errorf("go.work.sum after write: mode %v, size %d; want an empty regular file", fi.Mode(), fi.Size())
	}
}

// check refuses to compare while an input of the module graph differs
// from git's index: the fresh file would follow the working tree.
func TestCheckRefusesUnstagedInputs(t *testing.T) {
	root, mod := newWorkspace(t)
	for _, f := range []string{filepath.Join(root, "go.work"), filepath.Join(mod, "go.mod")} {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, f, string(data)+"// changed\n")
			t.Cleanup(func() { writeFile(t, f, string(data)) })
			err = check(context.Background(), mod, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), "differ from git's index") || !strings.Contains(err.Error(), filepath.Base(f)) {
				t.Fatalf("check = %v, want a refusal that names %s", err, filepath.Base(f))
			}
		})
	}
}

// A module version whose hash differs between the index and the fresh
// file is a checksum mismatch, not staleness, and says so.
func TestCompare(t *testing.T) {
	const (
		modA  = "example.com/a v1.0.0/go.mod h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"
		modA2 = "example.com/a v1.0.0/go.mod h1:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=\n"
		modB  = "example.com/b v1.0.0/go.mod h1:CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC=\n"
	)
	sumFile := filepath.Join(t.TempDir(), "go.work.sum")
	if err := compare(sumFile, []byte(modA+modB), []byte(modA+modB)); err != nil {
		t.Fatalf("compare of equal files: %v", err)
	}
	tests := []struct {
		name          string
		fresh, staged string
		want          []string // in the error
		notWant       string
	}{
		{name: "stale", fresh: modA + modB, staged: modA, want: []string{"is stale", "missing:  example.com/b", "mise run go:worksum"}, notWant: "mismatch"},
		{
			name: "mismatch", fresh: modA + modB, staged: modA2 + modB,
			want:    []string{"checksum mismatch for 1 module versions", "mismatch: example.com/a v1.0.0/go.mod: committed h1:BBB", "verified h1:AAA", "git log -p"},
			notWant: "Fix: run",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := compare(sumFile, []byte(tt.fresh), []byte(tt.staged))
			if err == nil {
				t.Fatal("compare passed")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("compare error %q lacks %q", err, w)
				}
			}
			if strings.Contains(err.Error(), tt.notWant) {
				t.Errorf("compare error %q has %q", err, tt.notWant)
			}
		})
	}
}

// worksum runs with the Renovate App token in the environment, so it
// compiles no code but its own and the standard library's
// (renovate.json, postUpgradeTasks).
func TestStandardLibraryOnly(t *testing.T) {
	out, err := goCmd(context.Background(), ".", nil, "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	if err != nil {
		t.Fatal(err)
	}
	if got := lines([]byte(out)); len(got) != 1 || !strings.HasSuffix(got[0], "/internal/tools/worksum") {
		t.Errorf("worksum imports packages outside the standard library: %q", got)
	}
}

func TestLoadWorkspaceRefusesALocalReplace(t *testing.T) {
	root, mod := newWorkspace(t)
	writeFile(t, filepath.Join(root, "go.work"), "go 1.21\n\nuse ./mod\n\nreplace example.com/x => ./x\n")
	_, err := loadWorkspace(context.Background(), mod)
	if err == nil || !strings.Contains(err.Error(), "local path") {
		t.Fatalf("loadWorkspace = %v, want a refusal of the local replace", err)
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
