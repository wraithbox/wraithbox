package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/filelimit"
)

// A test that needs wb-download's process runs the test binary again as
// wb-download: TestMain runs run instead of the tests when childEnv is
// set. Confinement can't be undone, so it never runs in the test
// process itself. Only the child replaces executable; the shipped
// binary works out its bundle from its own path.
const (
	childEnv = "WB_DOWNLOAD_TEST_CHILD"
	// childExe is the path the child takes for its own.
	childExe = "WB_DOWNLOAD_TEST_EXE"
	// childArgs, when set, are the child's arguments, split on spaces.
	childArgs = "WB_DOWNLOAD_TEST_ARGS"
	// childVersion is the child's build version: a test binary is
	// unstamped, which no peer accepts.
	childVersion = "WB_DOWNLOAD_TEST_VERSION"
	// childHardLimit, when set, is a file size limit in bytes the child
	// sets before run, below the entry's, which run then can't raise.
	childHardLimit = "WB_DOWNLOAD_TEST_HARD_LIMIT"
	// childProbe, when set, makes the child try what its profile must
	// deny or allow after run, and print one line for each.
	childProbe = "WB_DOWNLOAD_TEST_PROBE"
	// childHome names a file the child's probe reads, outside anything
	// the profile allows.
	childHome = "WB_DOWNLOAD_TEST_HOME"
)

// The prefixes of the probe's lines.
const (
	probeOK   = "PROBE ok "
	probeFail = "PROBE fail "
)

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		os.Exit(runChild())
	}
	os.Exit(m.Run())
}

func runChild() int {
	exe := os.Getenv(childExe)
	executable = func() (string, error) { return exe, nil }
	var args []string
	if a := os.Getenv(childArgs); a != "" {
		args = strings.Fields(a)
	}
	if n := os.Getenv(childHardLimit); n != "" {
		limit, err := strconv.ParseInt(n, 10, 64)
		if err == nil {
			err = filelimit.Set(limit)
		}
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "the test's file size limit:", err)
			return 2
		}
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)
	code := run(context.Background(), log, args, os.Getenv, os.Getenv(childVersion))
	if os.Getenv(childProbe) != "" {
		for _, line := range probes(os.Getenv(childHome)) {
			_, _ = fmt.Fprintln(os.Stderr, line)
		}
	}
	return code
}

// probes tries what S17-03-downloads, "Confinement", denies and what it
// allows, in the confined child, and returns one line for each.
func probes(home string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var d net.Dialer
	var lines []string
	add := func(name string, ok bool, err error) {
		if ok {
			lines = append(lines, probeOK+name)
			return
		}
		lines = append(lines, fmt.Sprintf("%s%s: %v", probeFail, name, err))
	}
	_, err := os.ReadFile(home)
	add("home-denied", errors.Is(err, syscall.EPERM), err)
	_, err = d.DialContext(ctx, "tcp", "127.0.0.1:80")
	add("tcp-80-denied", errors.Is(err, syscall.EPERM), err)
	c, err := d.DialContext(ctx, "udp", "127.0.0.1:123")
	if err == nil {
		_, err = c.Write([]byte("ntp"))
		_ = c.Close()
	}
	add("udp-123-denied", errors.Is(err, syscall.EPERM), err)
	err = exec.CommandContext(ctx, "/bin/echo", "confined").Run()
	add("exec-denied", err != nil, err)
	// Port 443 is allowed: a refused connection, not EPERM, shows that
	// the profile let the connect through.
	c, err = d.DialContext(ctx, "tcp", "127.0.0.1:443")
	if err == nil {
		_ = c.Close()
	}
	add("tcp-443-allowed", !errors.Is(err, syscall.EPERM), err)
	// getifaddrs, which the upstream address rule reads
	// (S07-07-hosts-and-modes, "Upstream address").
	ifs, err := net.InterfaceAddrs()
	add("interfaces-read", err == nil && len(ifs) > 0, err)
	if platformProbes != nil {
		platformProbes(add)
	}
	return lines
}

// platformProbes, when a platform's test file sets it, adds the probes
// only that platform can make.
var platformProbes func(add func(name string, ok bool, err error))

func TestCheckStart(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == record.EntryEnv {
				return v
			}
			return ""
		}
	}
	for _, entry := range []string{record.EntryRestore, record.EntryClaude} {
		if got, r := checkStart(nil, env(entry)); r != nil || got != entry {
			t.Errorf("checkStart(%s) = %q, %v", entry, got, r)
		}
	}
	cases := []struct {
		name  string
		args  []string
		entry string
		rule  record.Rule
	}{
		{"an argument", []string{"--bundle"}, record.EntryRestore, record.RuleArguments},
		{"no entry", nil, "", record.RuleEntryUnknown},
		{"another entry", nil, "build", record.RuleEntryUnknown},
		{"a case variant", nil, "Restore", record.RuleEntryUnknown},
	}
	for _, tc := range cases {
		if _, r := checkStart(tc.args, env(tc.entry)); r == nil || r.Rule != tc.rule {
			t.Errorf("%s: %v, want %s", tc.name, r, tc.rule)
		}
	}
}

// fakeProgram makes a file at <dir>/<rel>, and returns its real path.
func fakeProgram(t *testing.T, rel string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const programRel = "Wraith Box.app/Contents/MacOS/" + programName

func TestBundlePath(t *testing.T) {
	t.Cleanup(func() { executable = os.Executable })
	good := fakeProgram(t, programRel)
	app := filepath.Dir(filepath.Dir(filepath.Dir(good)))
	link := filepath.Join(t.TempDir(), "wb-download")
	if err := os.Symlink(good, link); err != nil {
		t.Skipf("no symbolic link: %v", err)
	}
	for name, exe := range map[string]string{"the program": good, "a link to it": link} {
		executable = func() (string, error) { return exe, nil }
		if got, r := bundlePath(); r != nil || got != app {
			t.Errorf("%s: bundlePath() = %q, %v, want %q", name, got, r, app)
		}
	}
	refused := map[string]string{
		"another name":   fakeProgram(t, "Wraith Box.app/Contents/MacOS/wb-hostd"),
		"not an app":     fakeProgram(t, "Wraith Box/Contents/MacOS/"+programName),
		"not in MacOS":   fakeProgram(t, "Wraith Box.app/Contents/Helpers/"+programName),
		"no such file":   filepath.Join(t.TempDir(), programRel),
		"a bare program": fakeProgram(t, programName),
	}
	for name, exe := range refused {
		executable = func() (string, error) { return exe, nil }
		if got, r := bundlePath(); r == nil || r.Rule != record.RuleBundleUnknown {
			t.Errorf("%s: bundlePath() = %q, %v, want %s", name, got, r, record.RuleBundleUnknown)
		}
	}
	executable = func() (string, error) { return "", errors.New("no path") }
	if _, r := bundlePath(); r == nil || r.Rule != record.RuleBundleUnknown {
		t.Errorf("no own path: %v, want %s", r, record.RuleBundleUnknown)
	}
}
