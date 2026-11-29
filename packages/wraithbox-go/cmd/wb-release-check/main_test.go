package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// A test that needs wb-release-check's process runs the test binary
// again as wb-release-check: TestMain runs run instead of the tests when
// childEnv is set. Confinement can't be undone, so it never runs in the
// test process itself.
const (
	childEnv = "WB_RELEASE_CHECK_TEST_CHILD"
	// childKey is the armored public key the child's agent holds in
	// place of Anthropic's, so the test can sign releases.
	childKey = "WB_RELEASE_CHECK_TEST_KEY"
	// childArgs, when set, are the child's arguments, split on spaces.
	childArgs = "WB_RELEASE_CHECK_TEST_ARGS"
	// childVersion is the child's build version: a test binary is
	// unstamped, which no peer accepts.
	childVersion = "WB_RELEASE_CHECK_TEST_VERSION"
	// childProbe, when set, makes the child try what its profile must
	// deny after run, and print one line for each.
	childProbe = "WB_RELEASE_CHECK_TEST_PROBE"
	// childHome names a file the child's probe reads.
	childHome = "WB_RELEASE_CHECK_TEST_HOME"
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

// testAgent is Claude Code with another release key.
type testAgent struct {
	agent.Agent
	key []byte
}

func (a testAgent) Install() agent.Install {
	in := a.Agent.Install()
	in.ReleaseKey = a.key
	return in
}

func runChild() int {
	var args []string
	if a := os.Getenv(childArgs); a != "" {
		args = strings.Fields(a)
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)
	ag := testAgent{Agent: claude.New(), key: []byte(os.Getenv(childKey))}
	code := run(context.Background(), log, args, ag, os.Getenv(childVersion))
	if os.Getenv(childProbe) != "" {
		for _, line := range probes(os.Getenv(childHome)) {
			_, _ = fmt.Fprintln(os.Stderr, line)
		}
	}
	return code
}

// probes tries what S04-05-helper-programs, "`wb-release-check`",
// denies, in the confined child, and returns one line for each.
func probes(home string) []string {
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
	_, err := os.ReadFile(home)
	add("home-denied", errors.Is(err, syscall.EPERM), err)
	var d net.Dialer
	_, err = d.DialContext(ctx, "tcp", "127.0.0.1:443")
	add("tcp-denied", errors.Is(err, syscall.EPERM), err)
	err = exec.CommandContext(ctx, "/bin/echo", "confined").Run()
	add("exec-denied", err != nil, err)
	return lines
}

// TestArguments: an argument refuses the start before confinement, and
// writes no record.
func TestArguments(t *testing.T) {
	var log bytes.Buffer
	code := run(t.Context(), slog.New(slog.NewJSONHandler(&log, nil)), []string{"--version"}, claude.New(), "0.0.1")
	if code != 1 || !strings.Contains(log.String(), `"rule":"`+string(record.RuleArguments)+`"`) {
		t.Fatalf("exit %d, log %s", code, log.String())
	}
	if strings.Contains(log.String(), "sandbox") {
		t.Errorf("confined before the arguments: %s", log.String())
	}
}

// TestFromStart: the check reads a release file from offset 0, wherever
// the shared offset is, and leaves the offset where it was.
func TestFromStart(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "manifest")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString("the manifest"); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(fromStart(f))
	if err != nil || string(b) != "the manifest" {
		t.Fatalf("read %q, %v", b, err)
	}
	if off, err := f.Seek(0, io.SeekCurrent); err != nil || off != int64(len(b)) {
		t.Errorf("offset %d, %v", off, err)
	}
}
