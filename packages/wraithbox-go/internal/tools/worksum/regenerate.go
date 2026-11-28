package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// checksumEnv is the environment of every go command that makes the
// fresh file, so a setting on the machine that runs it can't change what
// the file holds or skip a check. It clears GOFLAGS (a -mod or -tags
// there would change the module graph), verifies every module against
// the public checksum database, and fetches modules only through the
// proxy: GOVCS turns off direct version control fetches. The go command
// prefers these variables to a go env file.
//
// GOTOOLCHAIN stays the caller's: a Go update raises the go line of
// go.work, and the go command then has to switch to that toolchain.
var checksumEnv = []string{
	"GOFLAGS=",
	"GOSUMDB=sum.golang.org",
	"GONOSUMDB=",
	"GONOPROXY=",
	"GOPRIVATE=",
	"GOINSECURE=",
	"GOVCS=*:off",
}

// platform is one build configuration whose packages need checksums.
type platform struct {
	goos, goarch, cgo, tags string
}

// platforms are the build configurations whose packages the code base
// builds: each GOOS of `mise run go:cross`, darwin with and without cgo,
// and the build tags that select files (conformance, wbstorehost). Only
// darwin files depend on cgo (`darwin && cgo`, `darwin && !cgo`), so
// linux and windows are listed without it. Package loading doesn't run a
// C compiler, so this runs on any host.
var platforms = []platform{
	{goos: "darwin", goarch: "arm64", cgo: "0"},
	{goos: "darwin", goarch: "arm64", cgo: "1", tags: "conformance,wbstorehost"},
	{goos: "linux", goarch: "amd64", cgo: "0"},
	{goos: "windows", goarch: "amd64", cgo: "0"},
}

// goStep is one go command, with the environment it adds.
type goStep struct {
	env, args []string
}

// steps returns the go commands that make go.work.sum: the module graph,
// then the packages, tests and `tool` directives of each platform, which
// add the checksums of module zips that only a package load needs.
func steps() []goStep {
	out := []goStep{{args: []string{"list", "-m", "all"}}}
	for _, p := range platforms {
		out = append(out, goStep{
			env:  []string{"GOOS=" + p.goos, "GOARCH=" + p.goarch, "CGO_ENABLED=" + p.cgo},
			args: []string{"list", "-deps", "-test", "-tags=" + p.tags, "./...", "tool"},
		})
	}
	return out
}

// workspace is a go.work and the modules it uses.
type workspace struct {
	workFile string    // absolute path of go.work
	uses     []workUse // its use directives
}

// workUse is one use directive: the path as written, and absolute.
type workUse struct {
	diskPath, dir string
}

func (w workspace) sumFile() string { return w.workFile + ".sum" }

// workJSON is the part of `go work edit -json` that loadWorkspace reads.
type workJSON struct {
	Use []struct {
		DiskPath string
	}
	Replace []struct {
		Old struct{ Path string }
		New struct{ Path, Version string }
	}
}

// loadWorkspace finds the go.work that dir is in and reads its modules.
// A `replace` with a local path would need its path rewritten in the
// copy that regenerate makes, and there is none yet, so it is refused.
func loadWorkspace(ctx context.Context, dir string) (workspace, error) {
	out, err := goCmd(ctx, dir, nil, "env", "GOWORK")
	if err != nil {
		return workspace{}, err
	}
	workFile := strings.TrimSpace(out)
	if workFile == "" || workFile == "off" {
		return workspace{}, fmt.Errorf("%s is in no Go workspace (go env GOWORK is %q)", dir, workFile)
	}
	out, err = goCmd(ctx, dir, nil, "work", "edit", "-json", workFile)
	if err != nil {
		return workspace{}, err
	}
	var wj workJSON
	if err := json.Unmarshal([]byte(out), &wj); err != nil {
		return workspace{}, fmt.Errorf("go work edit -json %s: %w", workFile, err)
	}
	for _, r := range wj.Replace {
		if r.New.Version == "" {
			return workspace{}, fmt.Errorf("%s replaces %s with the local path %s, which worksum doesn't rewrite", workFile, r.Old.Path, r.New.Path)
		}
	}
	w := workspace{workFile: workFile}
	for _, u := range wj.Use {
		path := filepath.FromSlash(u.DiskPath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(workFile), path)
		}
		w.uses = append(w.uses, workUse{diskPath: u.DiskPath, dir: path})
	}
	if len(w.uses) == 0 {
		return workspace{}, fmt.Errorf("%s uses no module", workFile)
	}
	return w, nil
}

// inputsStaged refuses a working tree whose go.work, go.mod or go.sum
// differs from git's index: the fresh file follows the working tree, and
// check compares it with the index.
func inputsStaged(ctx context.Context, w workspace) error {
	args := []string{"diff", "--name-only", "--", w.workFile}
	for _, u := range w.uses {
		args = append(args, filepath.Join(u.dir, "go.mod"), filepath.Join(u.dir, "go.sum"))
	}
	out, err := gitCmd(ctx, filepath.Dir(w.workFile), args...)
	if err != nil {
		return err
	}
	if changed := lines(out); len(changed) > 0 {
		return fmt.Errorf("the working tree's %s differ from git's index, so the module graph to check go.work.sum against is unclear. "+
			"`git add` them first, or check a clean tree", strings.Join(changed, ", "))
	}
	return nil
}

// regenerate makes go.work.sum from nothing, for a copy of the workspace's
// go.work in a temporary directory, and returns its bytes. No go.work.sum
// at all is returned as no bytes.
func regenerate(ctx context.Context, w workspace) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "worksum-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	copyFile := filepath.Join(tmp, "go.work")
	if err := copyWorkFile(ctx, w, copyFile); err != nil {
		return nil, err
	}
	env := append([]string{"GOWORK=" + copyFile}, checksumEnv...)
	for _, u := range w.uses {
		for _, s := range steps() {
			if _, err := goCmd(ctx, u.dir, slices.Concat(env, s.env), s.args...); err != nil {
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

// copyWorkFile copies go.work to dst with each `use` path made absolute.
func copyWorkFile(ctx context.Context, w workspace, dst string) error {
	data, err := os.ReadFile(w.workFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil { //nolint:gosec // G703: dst is in the directory regenerate just made with os.MkdirTemp
		return err
	}
	for _, u := range w.uses {
		if _, err := goCmd(ctx, ".", nil, "work", "edit", "-dropuse="+u.diskPath, "-use="+u.dir, dst); err != nil {
			return err
		}
	}
	return nil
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
