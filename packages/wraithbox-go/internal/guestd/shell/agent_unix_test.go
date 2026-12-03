//go:build darwin || linux

package shell

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	terminalv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/terminal/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sessionproc"
)

// agentRoot returns a temporary root with this test executable
// installed as Claude Code's program, /usr/local/bin/claude under it,
// with the properties ProgramCheck checks: a regular file of mode 0755
// in directories of mode 0755, all owned by the test's user.
func agentRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "usr", "local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for d := dir; d != root; d = filepath.Dir(d) {
		chmod(t, d, 0o755)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyFile(t, exe, filepath.Join(dir, "claude"))
	return root
}

func chmod(t *testing.T, name string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	chmod(t, to, 0o755)
}

// newAgentHarness returns a Server that starts Claude Code's program
// under root.
func newAgentHarness(t *testing.T, root string) *harness {
	t.Helper()
	h := newHarness(t, root)
	h.srv.cfg.Agents = []agent.Agent{claude.New()}
	h.srv.cfg.ProgramCheck = ProgramCheck{Root: root, Owner: uint32(os.Getuid())}
	return h
}

// startAgent sends the start, and runs the agent session.
func (h *harness) startAgent(setup *terminalv1.Setup, a AgentStart) {
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.t.Cleanup(cancel)
	h.st = &fakeStream{ctx: ctx, in: make(chan *guestv1.ShellRequest, 16), out: make(chan *terminalv1.ServerFrame, 1024)}
	h.done = make(chan error, 1)
	h.st.in <- &guestv1.ShellRequest{Msg: &guestv1.ShellRequest_Start{Start: &guestv1.ShellStart{
		ShellId: testShellID, User: h.users.u.Name, Setup: setup,
	}}}
	go func() { h.done <- h.srv.Agent(h.st, a) }()
}

// testArgs are the agent arguments that make the test executable run
// as the test program in mode.
func testArgs(mode string, more ...string) [][]byte {
	out := [][]byte{[]byte(testProgramArg), []byte(mode)}
	for _, m := range more {
		out = append(out, []byte(m))
	}
	return out
}

// TestAgentEnvironment: the agent's environment is exactly the
// session's allowlist, the terminal variables of the setup, the
// Launch's two variables and the checked agent_env, and it starts in
// the home directory (S06-08-projects-and-sessions, "The environment").
func TestAgentEnvironment(t *testing.T) {
	h := newAgentHarness(t, agentRoot(t))
	h.startAgent(&terminalv1.Setup{Env: []*terminalv1.EnvVar{
		{Name: "TERM", Value: "xterm-256color"}, {Name: "LANG", Value: "en_US.UTF-8"},
	}}, AgentStart{
		Name: "claude", Args: testArgs("env"),
		Env: []*guestv1.AgentEnv{{Name: "CLAUDE_CODE_OAUTH_TOKEN", Value: "wb-placeholder-0123"}},
	})
	wantExitCode(t, h.end(), 0)
	u := h.users.u
	want := []string{
		"HOME=" + u.Home, "LANG=en_US.UTF-8", "LOGNAME=" + u.Name, "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"SHELL=/bin/zsh", "TERM=xterm-256color", "USER=" + u.Name,
		"SSL_CERT_FILE=/etc/wraithbox/trust/bundle.pem",
		"REQUESTS_CA_BUNDLE=/etc/wraithbox/trust/bundle.pem",
		"GIT_SSL_CAINFO=/etc/wraithbox/trust/bundle.pem",
		"CARGO_HTTP_CAINFO=/etc/wraithbox/trust/bundle.pem",
		"NODE_EXTRA_CA_CERTS=/etc/wraithbox/trust/ca.pem",
		"JAVA_TOOL_OPTIONS=-Djavax.net.ssl.trustStore=/etc/wraithbox/trust/java-truststore.p12",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_UPDATES=1",
		"CLAUDE_CODE_OAUTH_TOKEN=wb-placeholder-0123",
	}
	tmp, err := sessionproc.UserTempDir(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if tmp != "" {
		want = append(want, "TMPDIR="+tmp)
	}
	slices.Sort(want)
	lines := strings.Split(strings.TrimSpace(h.output(stdout)), "\n")
	cwd := lines[len(lines)-1]
	if got := lines[:len(lines)-1]; !slices.Equal(got, want) {
		t.Errorf("environment\n%q\nwant\n%q", got, want)
	}
	home, _ := filepath.EvalSymlinks(u.Home)
	wd, _ := filepath.EvalSymlinks(strings.TrimPrefix(cwd, "cwd="))
	if wd != home {
		t.Errorf("working directory %q, want %q", wd, home)
	}
	if !strings.Contains(h.log.String(), "shell started") {
		t.Error("the log has no start")
	}
}

// TestAgentArgs: the agent's program gets its guest path as argv[0] and
// the start's arguments byte for byte, the empty one, spaces, --, a
// non-UTF-8 byte and words of the helper's own forms included.
func TestAgentArgs(t *testing.T) {
	h := newAgentHarness(t, agentRoot(t))
	more := []string{"", "a b", "--", "-p", "\xff\x01\t", "shell", "agent", "session-helper"}
	h.startAgent(&terminalv1.Setup{}, AgentStart{Name: "claude", Args: testArgs("args", more...)})
	wantExitCode(t, h.end(), 0)
	var want strings.Builder
	for _, a := range append([]string{"/usr/local/bin/claude", testProgramArg, "args"}, more...) {
		fmt.Fprintf(&want, "%q\n", a)
	}
	if got := h.output(stdout); got != want.String() {
		t.Errorf("arguments\n%s\nwant\n%s", got, want.String())
	}
}

// TestAgentRefusals: each refusal of an agent start's form comes back
// with its rule, which the log has too with the agent or variable it
// refused, and starts nothing.
func TestAgentRefusals(t *testing.T) {
	env := func(vs ...string) []*guestv1.AgentEnv {
		var out []*guestv1.AgentEnv
		for i := 0; i < len(vs); i += 2 {
			out = append(out, &guestv1.AgentEnv{Name: vs[i], Value: vs[i+1]})
		}
		return out
	}
	tests := []struct {
		name    string
		agent   string
		args    [][]byte
		env     []*guestv1.AgentEnv
		rule    string
		refused string
	}{
		{name: "unknown agent", agent: "codex", rule: RuleAgentUnknown, refused: "codex"},
		{name: "agent path", agent: "/usr/local/bin/claude", rule: RuleAgentUnknown, refused: "/usr/local/bin/claude"},
		{name: "NUL in an argument", args: [][]byte{[]byte("a\x00b")}, rule: RuleStartInvalid, refused: "claude"},
		{name: "env name", env: env("PATH", "/tmp"), rule: RuleAgentEnvName, refused: "PATH"},
		{name: "env launch name", env: env("DISABLE_UPDATES", "0"), rule: RuleAgentEnvName, refused: "DISABLE_UPDATES"},
		{name: "env trust name", env: env("SSL_CERT_FILE", "/tmp/a.pem"), rule: RuleAgentEnvName, refused: "SSL_CERT_FILE"},
		{name: "env twice", env: env("ANTHROPIC_API_KEY", "a", "ANTHROPIC_API_KEY", "b"), rule: RuleAgentEnvName, refused: "ANTHROPIC_API_KEY"},
		{name: "env empty", env: env("ANTHROPIC_API_KEY", ""), rule: RuleAgentEnvValue, refused: "ANTHROPIC_API_KEY"},
		{name: "env newline", env: env("ANTHROPIC_API_KEY", "a\nb"), rule: RuleAgentEnvValue, refused: "ANTHROPIC_API_KEY"},
		{name: "env length", env: env("ANTHROPIC_API_KEY", strings.Repeat("a", 257)), rule: RuleAgentEnvValue, refused: "ANTHROPIC_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newAgentHarness(t, agentRoot(t))
			name := tt.agent
			if name == "" {
				name = claude.Name
			}
			err := h.srv.Agent(startStream(t, testShellID, h.users.u.Name, &terminalv1.Setup{}),
				AgentStart{Name: name, Args: tt.args, Env: tt.env})
			wantRefused(t, h, err, tt.rule, true)
			if !strings.Contains(h.log.String(), `"refused":"\"`+tt.refused+`\""`) {
				t.Errorf("log doesn't name %s", tt.refused)
			}
		})
	}
}

// TestAgentProgramRefusals: an agent's program that fails the check is
// refused with agent-binary-unsafe, which the log has too, and starts
// nothing.
func TestAgentProgramRefusals(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, root string)
		rule   string
	}{
		{name: "program group-writable", change: func(t *testing.T, root string) {
			chmod(t, filepath.Join(root, "usr/local/bin/claude"), 0o775)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program other-writable", change: func(t *testing.T, root string) {
			chmod(t, filepath.Join(root, "usr/local/bin/claude"), 0o757)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "directory group-writable", change: func(t *testing.T, root string) {
			chmod(t, filepath.Join(root, "usr/local"), 0o775)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "root group-writable", change: func(t *testing.T, root string) {
			chmod(t, root, 0o775)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program symbolic link", change: func(t *testing.T, root string) {
			moveAndLink(t, filepath.Join(root, "usr/local/bin/claude"), filepath.Join(root, "claude-real"))
		}, rule: RuleAgentBinaryUnsafe},
		{name: "directory symbolic link", change: func(t *testing.T, root string) {
			moveAndLink(t, filepath.Join(root, "usr/local/bin"), filepath.Join(root, "bin-real"))
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program a directory", change: func(t *testing.T, root string) {
			name := filepath.Join(root, "usr/local/bin/claude")
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(name, 0o755); err != nil {
				t.Fatal(err)
			}
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program setuid", change: func(t *testing.T, root string) {
			chmod(t, filepath.Join(root, "usr/local/bin/claude"), os.ModeSetuid|0o755)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program not executable", change: func(t *testing.T, root string) {
			chmod(t, filepath.Join(root, "usr/local/bin/claude"), 0o644)
		}, rule: RuleAgentBinaryUnsafe},
		{name: "program missing", change: func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "usr/local/bin/claude")); err != nil {
				t.Fatal(err)
			}
		}, rule: RuleAgentBinaryUnsafe},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := agentRoot(t)
			h := newAgentHarness(t, root)
			tt.change(t, root)
			err := h.srv.Agent(startStream(t, testShellID, h.users.u.Name, &terminalv1.Setup{}),
				AgentStart{Name: claude.Name})
			wantRefused(t, h, err, tt.rule, false)
		})
	}
}

// noProgram is Claude Code with no program path.
type noProgram struct{ agent.Agent }

func (noProgram) Command() agent.Command { return agent.Command{Name: claude.Name} }

// TestAgentEmptyProgram: an agent whose program path is empty is
// refused, not started as if it were the shell.
func TestAgentEmptyProgram(t *testing.T) {
	h := newAgentHarness(t, agentRoot(t))
	h.srv.cfg.Agents = []agent.Agent{noProgram{claude.New()}}
	err := h.srv.Agent(startStream(t, testShellID, h.users.u.Name, &terminalv1.Setup{}), AgentStart{Name: claude.Name})
	wantRefused(t, h, err, RuleAgentBinaryUnsafe, false)
}

// moveAndLink moves name to to, and puts a symbolic link to it at name.
func moveAndLink(t *testing.T, name, to string) {
	t.Helper()
	if err := os.Rename(name, to); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, name); err != nil {
		t.Fatal(err)
	}
}

// TestProgramCheckOwner: a program or a directory of another owner
// fails the check. The test can't make a file of another owner, so it
// asks for another one.
func TestProgramCheckOwner(t *testing.T) {
	root := agentRoot(t)
	if _, err := (ProgramCheck{Root: root, Owner: uint32(os.Getuid())}).Check(claude.GuestPath); err != nil {
		t.Fatalf("Check: %v", err)
	}
	_, err := (ProgramCheck{Root: root, Owner: uint32(os.Getuid()) + 1}).Check(claude.GuestPath)
	if err == nil || !strings.Contains(err.Error(), "owned by user ID") {
		t.Fatalf("Check of another owner: %v", err)
	}
	for _, p := range []string{"", "usr/local/bin/claude", "/usr/local/../local/bin/claude", "/usr/local/bin/", "/"} {
		if _, err := (ProgramCheck{Root: root, Owner: uint32(os.Getuid())}).Check(p); err == nil {
			t.Errorf("Check(%q): no error", p)
		}
	}
}

// TestHelperFor: the helper's agent form runs the program by the path
// under the check's root with its guest path as argv[0], the shell form
// runs a login zsh, and the helper checks the program again itself, so
// one swapped after wb-guestd's check runs nothing.
func TestHelperFor(t *testing.T) {
	root := agentRoot(t)
	check := ProgramCheck{Root: root, Owner: uint32(os.Getuid())}
	agents := []agent.Agent{claude.New()}
	cfg, err := helperFor([]string{"agent", "claude", "--", "-p", "x"}, agents, check)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "usr/local/bin/claude"); cfg.path != want ||
		!slices.Equal(cfg.args, []string{"/usr/local/bin/claude", "-p", "x"}) {
		t.Errorf("agent form: path %q args %q", cfg.path, cfg.args)
	}
	cfg, err = helperFor([]string{"shell"}, agents, check)
	if err != nil || cfg.path != "/bin/zsh" || !slices.Equal(cfg.args, []string{"zsh", "-l"}) {
		t.Errorf("shell form: %+v, %v", cfg, err)
	}
	if _, err := helperFor([]string{"agent", "codex", "--"}, agents, check); err == nil {
		t.Error("an unknown agent: no error")
	}
	if _, err := helperFor(nil, agents, check); err == nil {
		t.Error("no form: no error")
	}
	chmod(t, filepath.Join(root, "usr/local/bin"), 0o775)
	if _, err := helperFor([]string{"agent", "claude", "--"}, agents, check); err == nil ||
		!strings.Contains(err.Error(), RuleAgentBinaryUnsafe) {
		t.Errorf("a group-writable directory: %v, want %s", err, RuleAgentBinaryUnsafe)
	}
}
