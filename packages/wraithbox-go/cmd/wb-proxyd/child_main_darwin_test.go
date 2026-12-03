package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/proxyd/sandbox"
)

// A test that needs wb-proxyd's process runs a copy of the test binary,
// in a fake helper bundle, as wb-proxyd: TestMain runs run instead of
// the tests when childEnv is set. Confinement can't be undone, so it
// never runs in the test process itself.
const (
	childEnv = "WB_PROXYD_TEST_CHILD"
	// childArgs, when set, are the child's arguments, split on spaces.
	childArgs = "WB_PROXYD_TEST_ARGS"
	// childVersion is the child's build version: a test binary is
	// unstamped, which no peer accepts.
	childVersion = "WB_PROXYD_TEST_VERSION"
	// childHardLimit, when set, is a hard descriptor limit the child sets
	// before run, below the bound, which run then can't raise.
	childHardLimit = "WB_PROXYD_TEST_HARD_LIMIT"
	// childOutside names a file the child's probe reads after run,
	// outside anything the profile allows.
	childOutside = "WB_PROXYD_TEST_OUTSIDE"
	// childUpstream is the address of a test server the child's probe
	// connects to after run.
	childUpstream = "WB_PROXYD_TEST_UPSTREAM"
)

// The prefixes of the probe's lines.
const (
	probeOK   = "PROBE ok "
	probeFail = "PROBE fail "
)

// The copy of the test binary in a fake app bundle, which TestMain makes
// and removes: bundleExe is its path, errBundle the error that kept it
// from being made.
var (
	bundleExe string
	errBundle error
)

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		os.Exit(runChild())
	}
	dir, err := os.MkdirTemp("", "wb-proxyd-test")
	if err == nil {
		bundleExe, errBundle = copyToBundle(dir)
	} else {
		errBundle = err
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

// copyToBundle copies the test binary to
// <dir>/Wraith Box.app/Contents/Helpers/wb-proxyd.app/Contents/MacOS/wb-proxyd,
// where the shipped program runs (internal/appbundle), and returns its
// path. wb-proxyd works out its BUNDLE parameter from its real path.
func copyToBundle(dir string) (string, error) {
	exe := filepath.Join(dir, "Wraith Box.app", "Contents", "Helpers", sandbox.Program+".app",
		"Contents", "MacOS", sandbox.Program)
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		return "", err
	}
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		return "", err
	}
	return exe, os.WriteFile(exe, b, 0o700)
}

func runChild() int {
	var args []string
	if a := os.Getenv(childArgs); a != "" {
		args = strings.Fields(a)
	}
	if n := os.Getenv(childHardLimit); n != "" {
		limit, err := strconv.ParseUint(n, 10, 64)
		if err == nil {
			err = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &syscall.Rlimit{Cur: limit, Max: limit})
		}
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "the test's descriptor limit:", err)
			return 2
		}
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)
	code := run(context.Background(), log, args, os.Getenv(childVersion))
	if up := os.Getenv(childUpstream); up != "" {
		for _, line := range probes(os.Getenv(childOutside), up) {
			_, _ = fmt.Fprintln(os.Stderr, line)
		}
	}
	return code
}

// probes tries, in the confined child, what S04-03-self-sandboxing
// denies wb-proxyd and the upstream connection it allows, and returns one
// line for each.
func probes(outside, upstream string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var lines []string
	add := func(name string, ok bool, err error) {
		if ok {
			lines = append(lines, probeOK+name)
			return
		}
		lines = append(lines, fmt.Sprintf("%s%s: %v", probeFail, name, err))
	}
	_, err := os.ReadFile(outside)
	add("outside-denied", errors.Is(err, syscall.EPERM), err)
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err == nil {
		_ = l.Close()
	}
	add("listen-denied", errors.Is(err, syscall.EPERM), err)
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", upstream)
	if err == nil {
		_, err = c.Write([]byte("upstream"))
		_ = c.Close()
	}
	add("upstream-allowed", err == nil, err)
	return lines
}
