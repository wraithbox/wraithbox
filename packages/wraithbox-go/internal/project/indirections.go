package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// alternatesEntry is the file, in a common directory, that names other
// object directories git reads objects from.
var alternatesEntry = filepath.Join("objects", "info", "alternates")

// maxConfigLen bounds the git config file the include check reads
// (SEC13-bounded-resources). A repository's config with many remotes
// and branches is a few tens of kilobytes. A larger one is refused, never
// read in part.
const maxConfigLen = 4 << 20

// checkGitIndirections refuses a repository whose files make git read
// another repository's objects or configuration (S05-04-naming, "Which
// directory"; SEC08-proj-isolation). The link walk sees links, but not
// these, which are file contents:
//
//   - `objects/info/alternates` in the common directory, which adds
//     another object directory, such as project A's `.git/objects`;
//   - an `include` or `includeIf` section in the common directory's
//     `config` or the git directory's `config.worktree`, whose path can
//     be project A's `.git/config`, with its remotes and credential
//     helpers.
//
// Both are refused when present, whatever they name (the maintainer's
// decision on #616). An alternates file of any type is refused, as is an
// empty one, so wb never reads it. common and gitDir are the same for a
// `.git` directory and a submodule.
func checkGitIndirections(common, gitDir string) *Refusal {
	if ref := checkAlternates(common); ref != nil {
		return ref
	}
	for _, file := range []string{filepath.Join(common, "config"), filepath.Join(gitDir, "config.worktree")} {
		if ref := checkConfigIncludes(file); ref != nil {
			return ref
		}
	}
	return nil
}

// checkAlternates refuses a common directory with an
// `objects/info/alternates` entry. Lstat doesn't follow the entry
// itself, so a link there is refused as present too.
func checkAlternates(common string) *Refusal {
	path := filepath.Join(common, alternatesEntry)
	_, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return &Refusal{Rule: RuleDirUnreadable, err: err, msg: fmt.Sprintf("%q can't be checked: %v", path, err)}
	}
	return &Refusal{
		Rule: RuleGitAlternates,
		msg: fmt.Sprintf("the repository has %q, which makes git read objects from another directory, such as another project's repository. "+
			"To keep the objects and drop the file, run `git repack -a -d` and then remove %q", path, path),
	}
}

// checkConfigIncludes refuses a git config file that has the text of an
// include or includeIf section header (findInclude). A file that
// doesn't exist has none. One that exists but isn't a regular file that
// can be read, or is over maxConfigLen, is refused, because it can't be
// checked.
func checkConfigIncludes(file string) *Refusal {
	present, ref := checkConfigFile(file)
	if ref != nil || !present {
		return ref
	}
	content, err := readConfig(file)
	if err != nil {
		return &Refusal{Rule: RuleDirUnreadable, err: err, msg: fmt.Sprintf("the git config file %q can't be checked for includes: %v", file, err)}
	}
	line, found := findInclude(content)
	if !found {
		return nil
	}
	return &Refusal{
		Rule: RuleGitConfigInclude,
		msg: fmt.Sprintf("the git config file %q has the text of an include or includeIf section header on line %d. Such a section makes git read another file, such as another project's config. "+
			"Copy the settings you need from the included file into %q and remove the header text, even from a comment or a value, where Wraith Box refuses it too", file, line, file),
	}
}

// readConfig reads a config file of at most maxConfigLen bytes.
func readConfig(file string) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxConfigLen+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxConfigLen {
		return nil, fmt.Errorf("it is longer than %d bytes", maxConfigLen)
	}
	return b, nil
}

// findInclude reports whether a git config file's content may have an
// include or includeIf section, and the line of the first one, counted
// from 1.
//
// git honors only `include.path` and `includeIf.<condition>.path`, and
// a section header is the only way a file names them. git's parser
// reads a header as `[`, then the section name with no space before it,
// in any letter case, and then `]`, a space before a subsection in
// quotes, or `.` in the old `[section.subsection]` form. It doesn't
// unescape the name. So any header of these sections holds `[include`
// or `[includeif`, in any case, followed by a byte that can't continue
// a section name (a letter, a digit or `-`), or the end of the file.
//
// findInclude looks for that text anywhere, not only where a header can
// be. It doesn't parse values, comments or line continuations, and git's
// parser can't drift from it there. The text in a value or a comment
// refuses the repository too, which is the strict side.
func findInclude(content []byte) (line int, found bool) {
	for i := range content {
		if content[i] != '[' {
			continue
		}
		if startsWithIncludeName(content[i+1:]) {
			return 1 + bytes.Count(content[:i], []byte("\n")), true
		}
	}
	return 0, false
}

// startsWithIncludeName reports whether b starts with `include` or
// `includeif`, in any letter case, and no section name byte follows.
func startsWithIncludeName(b []byte) bool {
	for _, name := range []string{"includeif", "include"} {
		n := len(name)
		if len(b) < n || !bytes.EqualFold(b[:n], []byte(name)) {
			continue
		}
		if len(b) == n || !isSectionByte(b[n]) {
			return true
		}
	}
	return false
}

// isSectionByte reports whether git accepts c in a section name: an
// ASCII letter or digit, or `-`. `.` starts the old subsection form, so
// it ends the name.
func isSectionByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}
