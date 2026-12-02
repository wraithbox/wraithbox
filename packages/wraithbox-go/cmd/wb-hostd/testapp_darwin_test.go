package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/appbundle"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/setup"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/version"
)

// testApp clones the built bundle into the scratch directory, with a
// wb-vmd and a wb-diskfmt built to take <data> from the test data root,
// and returns the clone (S06-05-disks, "Test data root"). wb-hostd starts
// both from its own Contents/MacOS. The bundle check refuses the clone
// (appbundle.RuleTestBuild), and the clone's seal is broken, which
// neither wb-hostd nor wb-vmd checks. The test fails unless the check
// reads both programs as test builds.
func (r *vmRun) testApp(built string) string {
	t := r.t
	dir := filepath.Join(r.scratch, "test-app")
	app := filepath.Join(dir, "Wraith Box.app")
	if err := os.RemoveAll(app); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.command("cp", "-Rc", built, app)
	macos := filepath.Join(app, "Contents", "MacOS")
	vmd, diskfmt := filepath.Join(macos, "wb-vmd"), filepath.Join(macos, "wb-diskfmt")
	r.buildTestVMD(dir, vmd)
	r.buildTestDiskfmt(diskfmt)
	for _, program := range []string{vmd, diskfmt} {
		linked, err := appbundle.ReadLinked(program)
		if err != nil {
			t.Fatal(err)
		}
		if linked.TestBuild == "" {
			t.Fatalf("%s is not a test build, so it would take <data> from the user database", program)
		}
		t.Logf("%s %s", filepath.Base(program), linked.TestBuild)
	}
	return app
}

// repoRoot is the repository's root, from the test's directory,
// packages/wraithbox-go/cmd/wb-hostd.
func (r *vmRun) repoRoot() string {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		r.t.Fatal(err)
	}
	return root
}

// buildTestVMD builds wb-vmd as step 3 of scripts/app-bundle.sh builds
// it, in release for the bundle's macOS target, with the compile
// condition WB_TEST_DATA_ROOT and the test data root linked in as well.
// It builds into its own SwiftPM scratch directory under dir, and signs
// the program to out as app:bundle signs wb-vmd. SwiftPM doesn't track
// what is in a linked file, so the test removes the program first to
// make SwiftPM link it again with this run's data root.
func (r *vmRun) buildTestVMD(dir, out string) {
	t := r.t
	root := r.repoRoot()
	stamp, data := filepath.Join(dir, "version"), filepath.Join(dir, "data")
	if err := os.WriteFile(stamp, []byte(version.Build()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte(r.paths.Data), 0o600); err != nil {
		t.Fatal(err)
	}
	swift := []string{
		"build", "--package-path", filepath.Join(root, "packages", "wraithbox-swift"),
		"-c", "release", "--force-resolved-versions", "--scratch-path", filepath.Join(dir, "swift-build"),
	}
	bin := r.output("swift", append(swift, "--show-bin-path")...)
	program := filepath.Join(bin, "wb-vmd")
	if err := os.RemoveAll(program); err != nil {
		t.Fatal(err)
	}
	target := "arm64-apple-macos" + appbundle.MinSystemVersion(setup.MinMacOS)
	r.command("swift", append(swift, "--product", "wb-vmd", "-Xswiftc", "-target", "-Xswiftc", target, "-Xswiftc", "-DWB_TEST_DATA_ROOT",
		"-Xlinker", "-sectcreate", "-Xlinker", "__TEXT", "-Xlinker", "__wb_version", "-Xlinker", stamp,
		"-Xlinker", "-sectcreate", "-Xlinker", "__TEXT", "-Xlinker", appbundle.TestDataSection, "-Xlinker", data)...)
	// A new file, not one written over the clone's signed wb-vmd: the
	// kernel keeps the signature of an inode it has seen.
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	r.command("cp", program, out)
	r.command("codesign", "--force", "--sign", "-", "--options", "runtime",
		"--entitlements", filepath.Join(root, filepath.FromSlash(appbundle.VirtualizationEntitlementsFile)), out)
}

// buildTestDiskfmt builds wb-diskfmt with the tag of the test data root
// and the root in its main.testDataRoot, for the bundle's target as
// go-build builds it, and signs it as app:bundle does.
func (r *vmRun) buildTestDiskfmt(out string) {
	t := r.t
	if err := os.Remove(out); err != nil {
		t.Fatal(err)
	}
	ldflags := "-ldflags=-X " + version.StampVar + "=" + version.Build() + " -X 'main.testDataRoot=" + r.paths.Data + "'"
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath=false", "-tags", appbundle.TestDataRootTag,
		ldflags, "-o", out, "../wb-diskfmt")
	build.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=1", "GOFLAGS=")
	if msg, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build wb-diskfmt: %v\n%s", err, msg)
	}
	r.command("codesign", "--force", "--sign", "-", "--options", "runtime", out)
}

// output runs a program, fails the test when it fails, and returns its
// standard output without the trailing newline.
func (r *vmRun) output(name string, args ...string) string {
	r.t.Helper()
	out, err := exec.CommandContext(r.t.Context(), name, args...).Output()
	if err != nil {
		r.t.Fatalf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out))
}
