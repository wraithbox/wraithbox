package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// appendFile adds content to the end of the file at path, creating it.
func appendFile(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// refuseBeforeGit resolves dir with a git that doesn't exist, so the
// refusal must come before git runs, and requires rule.
func refuseBeforeGit(t *testing.T, dir string, rule Rule) error {
	t.Helper()
	r, log := testResolver(t, emptyGlobal(t))
	r.Git = filepath.Join(tempDir(t), "no-git")
	repo, err := r.Resolve(t.Context(), dir)
	if repo != nil {
		t.Fatalf("Resolve = %+v, want a refusal", repo)
	}
	requireRule(t, err, rule, log)
	t.Logf("refused: %v", err)
	return err
}

// TestResolveRefusesAlternates: a `.git` directory with
// `objects/info/alternates`, naming project A's objects, as `git clone
// --shared` writes it, empty, or as a link inside the directory, is
// refused before git runs, and the refusal names the fix (C04-projects,
// "Git directories that point elsewhere"; SEC08-proj-isolation).
func TestResolveRefusesAlternates(t *testing.T) {
	tmp := tempDir(t)
	a := newRepo(t, filepath.Join(tmp, "a"))
	shared := filepath.Join(tmp, "shared")
	gitT(t, tmp, "clone", "-q", "--shared", a, shared)

	tests := []struct {
		name  string
		setup func(t *testing.T, gitDir string)
	}{
		{"clone --shared", func(*testing.T, string) {}},
		{"names A", func(t *testing.T, gitDir string) {
			writeFile(t, filepath.Join(gitDir, alternatesEntry), filepath.Join(a, ".git", "objects")+"\n")
		}},
		{"empty", func(t *testing.T, gitDir string) {
			writeFile(t, filepath.Join(gitDir, alternatesEntry), "")
		}},
		{"link inside", func(t *testing.T, gitDir string) {
			writeFile(t, filepath.Join(gitDir, "description"), filepath.Join(a, ".git", "objects")+"\n")
			symlink(t, filepath.Join("..", "..", "description"), filepath.Join(gitDir, alternatesEntry))
		}},
		{"directory", func(t *testing.T, gitDir string) {
			mkdir(t, filepath.Join(gitDir, alternatesEntry))
		}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := shared
			if i > 0 {
				dir = newRepo(t, filepath.Join(tmp, "x"+string(rune('a'+i))))
			}
			tt.setup(t, filepath.Join(dir, ".git"))
			err := refuseBeforeGit(t, dir, RuleGitAlternates)
			if !strings.Contains(err.Error(), "git repack -a -d") {
				t.Errorf("err = %v, want the fix named", err)
			}
		})
	}
}

// TestResolveRefusesConfigIncludes: a `.git` directory whose `config` or
// `config.worktree` has an include or includeIf section, in any letter
// case and in each header form git reads, or that has the text of one
// in a value, is refused before git runs,
// and the refusal names the file, the line and the fix (C04-projects,
// "Git directories that point elsewhere"; SEC08-proj-isolation).
func TestResolveRefusesConfigIncludes(t *testing.T) {
	tmp := tempDir(t)
	aConfig := filepath.Join(newRepo(t, filepath.Join(tmp, "a")), ".git", "config")
	tests := []struct {
		name    string
		file    string
		content string
	}{
		{"include", "config", "[include]\n\tpath = " + aConfig + "\n"},
		{"includeIf gitdir", "config", "[includeIf \"gitdir:/\"]\n\tpath = " + aConfig + "\n"},
		{"includeIf onbranch", "config", "[includeIf \"onbranch:main\"]\n\tpath = " + aConfig + "\n"},
		{"upper case", "config", "[INCLUDEIF \"gitdir:/\"]\n\tpath = " + aConfig + "\n"},
		{"subsection", "config", "[include \"x\"]\n\tpath = " + aConfig + "\n"},
		{"old subsection form", "config", "[includeIf.x]\n\tpath = " + aConfig + "\n"},
		{"in a value, the strict side", "config", "[user] name = x [include] path = " + aConfig + "\n"},
		{"second header on one line", "config", "[core][include]path = " + aConfig + "\n"},
		{"empty section", "config", "[include]\n"},
		{"config.worktree", "config.worktree", "[include]\n\tpath = " + aConfig + "\n"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := newRepo(t, filepath.Join(tmp, "x"+string(rune('a'+i))))
			file := filepath.Join(dir, ".git", tt.file)
			appendFile(t, file, tt.content)
			err := refuseBeforeGit(t, dir, RuleGitConfigInclude)
			if !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "remove the header text") {
				t.Errorf("err = %v, want the file %s and the fix named", err, file)
			}
		})
	}
}

// TestResolveRefusesIndirectionsInWorktreeAndSubmodule: the git
// directory a `.git` file names is checked too: a linked worktree's
// `config.worktree` with an include, its common directory's
// alternates, and a submodule's alternates or include (C04-projects,
// "Git directories that point elsewhere").
func TestResolveRefusesIndirectionsInWorktreeAndSubmodule(t *testing.T) {
	tmp := tempDir(t)
	other := filepath.Join(newRepo(t, filepath.Join(tmp, "other")), ".git")
	tests := []struct {
		name  string
		which string // "wt" or "sub"
		// setup changes the main repository's `.git` directory.
		setup func(t *testing.T, aGit string)
		rule  Rule
	}{
		{"worktree config.worktree include", "wt", func(t *testing.T, aGit string) {
			appendFile(t, filepath.Join(aGit, "worktrees", "wt", "config.worktree"), "[include]\n\tpath = "+filepath.Join(other, "config")+"\n")
		}, RuleGitConfigInclude},
		{"worktree common alternates", "wt", func(t *testing.T, aGit string) {
			writeFile(t, filepath.Join(aGit, alternatesEntry), filepath.Join(other, "objects")+"\n")
		}, RuleGitAlternates},
		{"submodule alternates", "sub", func(t *testing.T, aGit string) {
			writeFile(t, filepath.Join(aGit, "modules", "sub", alternatesEntry), filepath.Join(other, "objects")+"\n")
		}, RuleGitAlternates},
		{"submodule includeIf", "sub", func(t *testing.T, aGit string) {
			appendFile(t, filepath.Join(aGit, "modules", "sub", "config"), "[includeIf \"gitdir:/\"]\n\tpath = "+filepath.Join(other, "config")+"\n")
		}, RuleGitConfigInclude},
	}
	sub := newRepo(t, filepath.Join(tmp, "lib"))
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newRepo(t, filepath.Join(tmp, "a"+string(rune('a'+i))))
			gitT(t, a, "submodule", "add", "-q", sub, "sub")
			wt := filepath.Join(tmp, "wt"+string(rune('a'+i)), "wt")
			mkdir(t, filepath.Dir(wt))
			gitT(t, a, "worktree", "add", "-q", wt)
			tt.setup(t, filepath.Join(a, ".git"))
			dir := filepath.Join(a, "sub")
			if tt.which == "wt" {
				dir = wt
			}
			r, log := testResolver(t, emptyGlobal(t))
			repo, err := r.Resolve(t.Context(), dir)
			if repo != nil {
				t.Fatalf("Resolve = %+v, want a refusal", repo)
			}
			requireRule(t, err, tt.rule, log)
			t.Logf("refused: %v", err)
		})
	}
}

// TestResolveAcceptsNoIndirection: a clone with hard-linked objects
// (`git clone --local`, #606), a section whose name only starts with
// include, and a config with other sections resolve.
func TestResolveAcceptsNoIndirection(t *testing.T) {
	tmp := tempDir(t)
	a := newRepo(t, filepath.Join(tmp, "a"))
	local := filepath.Join(tmp, "local")
	gitT(t, tmp, "clone", "-q", "--local", a, local)
	named := newRepo(t, filepath.Join(tmp, "named"))
	appendFile(t, filepath.Join(named, ".git", "config"), "[include-x]\n\tpath = y\n[includes \"z\"]\n\tpath = y\n[alias]\n\tst = status\n")
	for _, dir := range []string{a, local, named} {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			r, _ := testResolver(t, emptyGlobal(t))
			resolveOK(t, r, dir)
		})
	}
}

// TestResolveRefusesUncheckableConfig: a config file over the cap is
// refused, because what is in the part not read can't be checked
// (SEC13-bounded-resources).
func TestResolveRefusesUncheckableConfig(t *testing.T) {
	dir := newRepo(t, filepath.Join(tempDir(t), "x"))
	appendFile(t, filepath.Join(dir, ".git", "config"), "# "+strings.Repeat("x", maxConfigLen)+"\n")
	refuseBeforeGit(t, dir, RuleDirUnreadable)
}
