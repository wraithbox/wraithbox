// Command worksum keeps go.work.sum, the checksums of the Go workspace's
// module graph that no go.sum holds, in step with the module graph
// (S02-03-dependency-updates, "go.work.sum"). `mise run` runs it from the
// module directory:
//
//	worksum check  # go:worksum-check: fail when git's go.work.sum isn't the one write makes
//	worksum write  # go:worksum: write a fresh go.work.sum next to go.work
//
// The go command adds lines to go.work.sum but never removes one, so a
// file kept up to date by hand only grows, and a dependency update that
// doesn't refresh it leaves it stale. Every later `go list -m all`
// (golangci-lint, govulncheck) then adds lines to the working tree, and
// the build-version check of swift:build refuses the changed tree (#759).
//
// So worksum makes the file from nothing, in a temporary copy of the
// workspace (regenerate.go). The working tree's go.work.sum is never read
// or written while it does that, so `check` doesn't race the Go tasks
// that `mise run ci` runs at the same time. Renovate runs `write` after
// each Go update (renovate.json, postUpgradeTasks), so its pull request
// carries the fresh file.
//
// `check` compares the fresh file with the one in git's index, not the
// one in the working tree: a Go task running beside it may already have
// added the missing lines to the working tree, and the index is what the
// next commit holds. For the same reason it refuses to run while go.work,
// a go.mod or a go.sum differs from the index: the fresh file follows the
// working tree's module graph, and the comparison would mix the two.
//
// It is a Go program, not a shell script, so the tasks run under Windows
// cmd.exe as S02-04-go requires. It imports only the standard
// library, so the Renovate run that holds the App token compiles no
// dependency's code to run `write`. TestStandardLibraryOnly enforces that.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// rule names the requirement in every decision worksum prints.
const rule = "S02-03-dependency-updates, go.work.sum"

// fix is what to do about a stale go.work.sum. Agents restored the old
// file from git twice (#759), which puts the stale file back.
const fix = "Fix: run `mise run go:worksum` and commit the go.work.sum it writes. " +
	"Never restore the old go.work.sum from git: that puts the stale file back, and the next run fails the same way."

// mismatchFix is what to do when a committed checksum differs from the
// one the go command verified. That is not staleness: someone changed the
// line, or the module behind it changed.
const mismatchFix = "A committed line has another hash than the go command verified for the same module and version. " +
	"That doesn't happen by a dependency update: the line was edited, or the module's content changed. " +
	"Don't regenerate it away unread: find the commit that changed the line (`git log -p -- go.work.sum`) and ask the maintainer."

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const usage = "usage: worksum check | write"
	if len(args) != 1 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "check":
		err = check(ctx, ".", stdout)
	case "write":
		err = write(ctx, ".", stdout)
	default:
		fmt.Fprintf(stderr, "worksum: unknown command %q\n%s\n", args[0], usage)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "worksum: FAIL: %v (%s)\n", err, rule)
		return 1
	}
	return 0
}

// check fails when the go.work.sum in git's index differs from a fresh one.
func check(ctx context.Context, dir string, stdout io.Writer) error {
	w, err := loadWorkspace(ctx, dir)
	if err != nil {
		return err
	}
	if err := inputsStaged(ctx, w); err != nil {
		return err
	}
	fresh, err := regenerate(ctx, w)
	if err != nil {
		return err
	}
	sumFile := w.sumFile()
	staged, err := stagedFile(ctx, sumFile)
	if err != nil {
		return err
	}
	if err := compare(sumFile, fresh, staged); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "worksum: ok: %s in git's index matches the workspace's module graph (%s)\n", sumFile, rule)
	return nil
}

// compare returns nil when staged is fresh, and otherwise an error that
// lists the lines that differ and says what to do.
func compare(sumFile string, fresh, staged []byte) error {
	if bytes.Equal(staged, fresh) {
		return nil
	}
	var b strings.Builder
	if changed := hashMismatches(fresh, staged); len(changed) > 0 {
		fmt.Fprintf(&b, "%s in git's index has a checksum mismatch for %d module versions", sumFile, len(changed))
		for _, l := range changed {
			fmt.Fprintf(&b, "\n  mismatch: %s", l)
		}
		b.WriteString("\n" + mismatchFix)
		return errors.New(b.String())
	}
	missing, unneeded := diffLines(fresh, staged)
	fmt.Fprintf(&b, "%s in git's index is stale: %d checksum lines missing, %d no longer needed", sumFile, len(missing), len(unneeded))
	for _, l := range missing {
		fmt.Fprintf(&b, "\n  missing:  %s", l)
	}
	for _, l := range unneeded {
		fmt.Fprintf(&b, "\n  unneeded: %s", l)
	}
	if tree, err := os.ReadFile(sumFile); err == nil && bytes.Equal(tree, fresh) {
		b.WriteString("\nThe working tree's go.work.sum is already the fresh one: `git add` it and commit it.")
	}
	b.WriteString("\n" + fix)
	return errors.New(b.String())
}

// write replaces the go.work.sum next to go.work with a fresh one. It
// writes a new file with a random name in the same directory and renames
// it over go.work.sum, so it follows no symlink: neither one planted at a
// fixed temporary name nor go.work.sum itself.
func write(ctx context.Context, dir string, stdout io.Writer) error {
	w, err := loadWorkspace(ctx, dir)
	if err != nil {
		return err
	}
	fresh, err := regenerate(ctx, w)
	if err != nil {
		return err
	}
	sumFile := w.sumFile()
	if err := replaceFile(sumFile, fresh); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "worksum: wrote %s, %d checksum lines (%s)\n", sumFile, len(lines(fresh)), rule)
	return nil
}

// replaceFile puts data at path through a new file in the same directory.
// It keeps the mode of a regular file it replaces (git checks go.work.sum
// out 0644), and gives a new file 0644 too.
func replaceFile(path string, data []byte) error {
	perm := fs.FileMode(0o644)
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() {
		perm = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	err = errors.Join(err, f.Chmod(perm), f.Close())
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	return nil
}

// sumLine is one line of a go.sum file: module, version, hash.
type sumLine struct {
	key  string // module and version, the version with its /go.mod suffix
	hash string
}

func parseSum(data []byte) []sumLine {
	var out []sumLine
	for _, l := range lines(data) {
		f := strings.Fields(l)
		if len(f) != 3 {
			continue // not a checksum line: diffLines reports it
		}
		out = append(out, sumLine{key: f[0] + " " + f[1], hash: f[2]})
	}
	return out
}

// hashMismatches returns, sorted, each module version that want and have
// both hold with different hashes, as
// "<module> <version>: committed <have hash>, verified <want hash>".
func hashMismatches(want, have []byte) []string {
	wantHash := map[string]string{}
	for _, s := range parseSum(want) {
		wantHash[s.key] = s.hash
	}
	var out []string
	for _, s := range parseSum(have) {
		if h, ok := wantHash[s.key]; ok && h != s.hash {
			out = append(out, fmt.Sprintf("%s: committed %s, verified %s", s.key, s.hash, h))
		}
	}
	sort.Strings(out)
	return out
}

// diffLines returns the lines of want that have lacks, and the lines of
// have that want lacks, each sorted.
func diffLines(want, have []byte) (missing, extra []string) {
	wantSet := lineSet(want)
	haveSet := lineSet(have)
	for l := range wantSet {
		if !haveSet[l] {
			missing = append(missing, l)
		}
	}
	for l := range haveSet {
		if !wantSet[l] {
			extra = append(extra, l)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return missing, extra
}

func lineSet(data []byte) map[string]bool {
	set := map[string]bool{}
	for _, l := range lines(data) {
		set[l] = true
	}
	return set
}

// lines returns the non-empty lines of data.
func lines(data []byte) []string {
	var out []string
	for l := range strings.SplitSeq(string(data), "\n") {
		if l = strings.TrimRight(l, "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out
}
