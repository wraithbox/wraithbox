// Command worksum keeps go.work.sum, the checksums of the Go workspace's
// module graph that no go.sum holds, in step with the module graph
// (S02-toolchain, "Dependency updates"). `mise run` runs it from the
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
// So worksum makes the file from nothing: it copies go.work into a
// temporary directory, with absolute `use` paths, points GOWORK at the
// copy, and runs the go commands below. go.work.sum appears next to the
// copy. The working tree's go.work.sum is never read or written while it
// does that, so `check` doesn't race the Go tasks that `mise run ci` runs
// at the same time. Renovate runs `write` after each Go update
// (renovate.json, postUpgradeTasks), so its pull request carries the
// fresh file.
//
// `check` compares the fresh file with the one in git's index, not the
// one in the working tree: a Go task running beside it may already have
// added the missing lines to the working tree, and the index is what the
// next commit holds.
//
// It is a Go program, not a shell script, so the tasks run under Windows
// cmd.exe as S02-toolchain requires. It imports only the standard
// library, so Renovate, which runs `write` with its App token in the
// environment, compiles no dependency's code to run it.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// rule names the requirement in every decision worksum prints.
const rule = "S02-toolchain, Dependency updates"

// fix is what to do about a stale go.work.sum. Agents restored the old
// file from git twice (#759), which puts the stale file back.
const fix = "Fix: run `mise run go:worksum` and commit the go.work.sum it writes. " +
	"Never restore the old go.work.sum from git: that puts the stale file back, and the next run fails the same way."

// goStep is one go command that adds checksums to go.work.sum.
type goStep struct {
	env  []string
	args []string
}

// goSteps are the go commands whose checksums the Go tasks of `mise run
// ci` need. `go list -m all` reads the go.mod of every module in the
// graph, as golangci-lint and govulncheck do. Loading the packages, as
// go vet, go build and go test do, adds the checksum of the module zip
// that resolves an import, such as the monolithic genproto one. Each
// host OS loads other files, and conformance:build loads the
// conformance packages for darwin/arm64.
var goSteps = []goStep{
	{args: []string{"list", "-m", "all"}},
	{env: []string{"GOOS=darwin"}, args: []string{"list", "-deps", "-test", "./..."}},
	{env: []string{"GOOS=linux"}, args: []string{"list", "-deps", "-test", "./..."}},
	{env: []string{"GOOS=windows"}, args: []string{"list", "-deps", "-test", "./..."}},
	{env: []string{"GOOS=darwin", "GOARCH=arm64"}, args: []string{"list", "-deps", "-test", "-tags", "conformance", "./..."}},
}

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
	workFile, err := findWorkFile(ctx, dir)
	if err != nil {
		return err
	}
	fresh, err := regenerate(ctx, workFile)
	if err != nil {
		return err
	}
	sumFile := workFile + ".sum"
	staged, err := stagedFile(ctx, sumFile)
	if err != nil {
		return err
	}
	if bytes.Equal(staged, fresh) {
		fmt.Fprintf(stdout, "worksum: ok: %s in git's index matches the workspace's module graph (%s)\n", sumFile, rule)
		return nil
	}
	missing, unneeded := diffLines(fresh, staged)
	var b strings.Builder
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

// write replaces the go.work.sum next to go.work with a fresh one.
func write(ctx context.Context, dir string, stdout io.Writer) error {
	workFile, err := findWorkFile(ctx, dir)
	if err != nil {
		return err
	}
	fresh, err := regenerate(ctx, workFile)
	if err != nil {
		return err
	}
	sumFile := workFile + ".sum"
	// Keep the mode of the file it replaces: git checks it out 0644.
	perm := fs.FileMode(0o600)
	if fi, err := os.Stat(sumFile); err == nil {
		perm = fi.Mode().Perm()
	}
	tmp := sumFile + ".tmp"
	if err := os.WriteFile(tmp, fresh, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, sumFile); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	fmt.Fprintf(stdout, "worksum: wrote %s, %d checksum lines (%s)\n", sumFile, len(lines(fresh)), rule)
	return nil
}

// findWorkFile asks the go command for the go.work that dir is in.
func findWorkFile(ctx context.Context, dir string) (string, error) {
	out, err := goCmd(ctx, dir, nil, "env", "GOWORK")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(out)
	if path == "" || path == "off" {
		return "", fmt.Errorf("%s is in no Go workspace (go env GOWORK is %q)", dir, path)
	}
	return path, nil
}

// regenerate makes go.work.sum from nothing, for a copy of workFile in a
// temporary directory, and returns its bytes. No go.work.sum at all is
// returned as no bytes.
func regenerate(ctx context.Context, workFile string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "worksum-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	copyFile := filepath.Join(tmp, "go.work")
	modules, err := copyWorkFile(ctx, workFile, copyFile)
	if err != nil {
		return nil, err
	}
	for _, mod := range modules {
		for _, s := range goSteps {
			env := append([]string{"GOWORK=" + copyFile}, s.env...)
			if _, err := goCmd(ctx, mod, env, s.args...); err != nil {
				return nil, err
			}
		}
	}
	data, err := os.ReadFile(copyFile + ".sum")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// workJSON is the part of `go work edit -json` that copyWorkFile reads.
type workJSON struct {
	Use []struct {
		DiskPath string
	}
	Replace []struct {
		Old struct{ Path string }
		New struct{ Path, Version string }
	}
}

// copyWorkFile copies workFile to dst with each `use` path made
// absolute, and returns those paths. A `replace` with a local path would
// need the same rewrite, and there is none yet, so it is refused rather
// than copied with a path that points elsewhere.
func copyWorkFile(ctx context.Context, workFile, dst string) ([]string, error) {
	data, err := os.ReadFile(workFile)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil { //nolint:gosec // G703: dst is in the directory regenerate just made with os.MkdirTemp
		return nil, err
	}
	out, err := goCmd(ctx, ".", nil, "work", "edit", "-json", dst)
	if err != nil {
		return nil, err
	}
	var w workJSON
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		return nil, fmt.Errorf("go work edit -json %s: %w", dst, err)
	}
	for _, r := range w.Replace {
		if r.New.Version == "" {
			return nil, fmt.Errorf("%s replaces %s with the local path %s, which worksum doesn't rewrite", workFile, r.Old.Path, r.New.Path)
		}
	}
	root := filepath.Dir(workFile)
	modules := make([]string, 0, len(w.Use))
	for _, u := range w.Use {
		path := filepath.FromSlash(u.DiskPath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if _, err := goCmd(ctx, ".", nil, "work", "edit", "-dropuse="+u.DiskPath, "-use="+path, dst); err != nil {
			return nil, err
		}
		modules = append(modules, path)
	}
	if len(modules) == 0 {
		return nil, fmt.Errorf("%s uses no module", workFile)
	}
	return modules, nil
}

// stagedFile returns the bytes of path in git's index. A path git doesn't
// track is returned as no bytes, as regenerate returns a go.work.sum that
// the go command didn't write.
func stagedFile(ctx context.Context, path string) ([]byte, error) {
	dir, name := filepath.Split(path)
	tracked, err := gitCmd(ctx, dir, "ls-files", "--", name)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(tracked)) == 0 {
		return nil, nil
	}
	return gitCmd(ctx, dir, "show", ":./"+name)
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

// goCmd runs the go command in dir, with env added to worksum's own, and
// returns its standard output.
func goCmd(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s go %s in %s: %w: %s", strings.Join(env, " "), strings.Join(args, " "), dir, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// gitCmd runs git in dir and returns its standard output.
func gitCmd(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
