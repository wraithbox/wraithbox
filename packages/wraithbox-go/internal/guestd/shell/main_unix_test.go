//go:build darwin || linux

package shell

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/sessionproc"
)

// The test binary runs as the session helper, and as the program in
// place of zsh. This entry point is the seam of decision 4 of #303: the
// production build runs /bin/zsh -l only.
const (
	testHelperArg  = "session-helper-test"
	testProgramArg = "shell-test-program"
	// testRawHelperArg runs a helper that writes the reports of its mode,
	// and then waits to be killed.
	testRawHelperArg = "session-helper-raw"
)

// rawHelper writes the reports of mode on descriptor 3.
func rawHelper(mode string) int {
	start := Report{Kind: ReportStarted, Value: uint32(os.Getpid())}
	rs := map[string][]Report{
		"unknown-kind": {start, {Kind: 9}},
		"after-exit":   {start, {Kind: ReportExited}, {Kind: ReportStopped}},
		"code-256":     {start, {Kind: ReportExited, Value: 256}},
		"exit-lingers": {start, {Kind: ReportExited, Value: 7}},
	}[mode]
	f := os.NewFile(reportFD, "reports")
	for _, r := range rs {
		rec := r.Encode()
		if _, err := f.Write(rec[:]); err != nil {
			return 1
		}
	}
	time.Sleep(time.Hour)
	return 0
}

// TestMain runs the test executable as a helper or a test program when
// a test starts it so. Those exit with syscall.Exit, which skips the
// exit hooks: under go test -cover, os.Exit would write a coverage
// warning to the standard error the tests compare.
func TestMain(m *testing.M) {
	if len(os.Args) >= 3 {
		switch os.Args[1] {
		case testHelperArg:
			syscall.Exit(testHelper(os.Args[2], os.Args[3:]))
		case testProgramArg:
			syscall.Exit(testProgram(os.Args[2]))
		case testRawHelperArg:
			syscall.Exit(rawHelper(os.Args[2]))
		}
	}
	os.Exit(m.Run())
}

// testHelper runs the session helper with form, the arguments after
// mode. It parses form as HelperMain does. The shell form runs the test
// program in mode, in place of zsh. The agent form runs Claude Code's
// program under the temporary root mode, which the test owns: a copy of
// this executable that agentRoot installed.
func testHelper(mode string, form []string) int {
	f, err := ParseHelperArgs(form)
	if err != nil {
		fmt.Fprintf(os.Stderr, "wb session helper: %v\n", err)
		return 1
	}
	if f.Agent != "" {
		cfg, err := helperFor(form, []agent.Agent{claude.New()}, ProgramCheck{Root: mode, Owner: uint32(os.Getuid())})
		if err != nil {
			fmt.Fprintf(os.Stderr, "wb session helper: %v\n", err)
			return 1
		}
		return runHelper(cfg)
	}
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	return runHelper(helperConfig{
		path: exe, args: []string{exe, testProgramArg, mode}, tempDir: sessionproc.UserTempDir,
	})
}

// programs are the test programs that have a function of their own, by
// mode.
var programs = map[string]func() int{
	"info":         programInfo,
	"signals":      programSignals,
	"stop":         programStop,
	"kill-self":    programKillSelf,
	"setsid-child": programSetsidChild,
	"epipe":        programEPIPE,
	"env":          programEnv,
	"args":         programArgs,
}

// testProgram is the program of a test shell. mode names what it does.
func testProgram(mode string) int {
	if code, ok := strings.CutPrefix(mode, "exit:"); ok {
		fmt.Println("out before exit")
		n, _ := strconv.Atoi(code)
		return n
	}
	if p, ok := programs[mode]; ok {
		return p()
	}
	switch mode {
	case "ignore-hup":
		signal.Ignore(syscall.SIGHUP)
		fmt.Println("ready")
		time.Sleep(time.Hour)
	case "sleep":
		fmt.Println("ready")
		time.Sleep(time.Hour)
	case "cat":
		_, _ = io.Copy(os.Stdout, os.Stdin)
		fmt.Fprintln(os.Stderr, "stdin eof")
		return 0
	case "stderr":
		fmt.Fprint(os.Stdout, "to-out")
		fmt.Fprint(os.Stderr, "to-err")
		return 0
	case "tty-stat":
		var st syscall.Stat_t
		if err := syscall.Fstat(0, &st); err != nil {
			return 3
		}
		fmt.Printf("owner=%d mode=%o\n", st.Uid, st.Mode&0o777)
		return 0
	}
	return 2
}

// killSelfWait bounds how long programKillSelf waits for its SIGKILL to
// end it. It is shorter than the harness's wait for the shell's end, so
// a signal that never came shows as exit code 4, not as a timeout.
const killSelfWait = 10 * time.Second

// programKillSelf sends itself SIGKILL. kill(2) on the program's own
// PID can return before the process ends: the signal goes to the
// process, and the kernel may act on it in another of the Go runtime's
// threads. So the program waits for it, and ends only by the signal.
// Without the wait it went on to exit 2 on a loaded runner (#951).
func programKillSelf() int {
	fmt.Println("bye")
	if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
		return 3
	}
	time.Sleep(killSelfWait)
	return 4
}

// programStop stops itself with SIGSTOP, and prints "continued" once
// SIGCONT comes. As in programKillSelf, kill(2) can return before the
// stop takes effect, so the program waits for the SIGCONT that only a
// resume after the stop sends.
func programStop() int {
	cont := make(chan os.Signal, 1)
	signal.Notify(cont, syscall.SIGCONT)
	fmt.Println("stopping")
	if err := syscall.Kill(os.Getpid(), syscall.SIGSTOP); err != nil {
		return 3
	}
	<-cont
	fmt.Println("continued")
	return 0
}

func programInfo() int {
	fg, _ := sessionproc.ForegroundGroup(os.Stdin)
	sid, _ := sessionproc.Getsid(0)
	pgid, _ := sessionproc.Getpgid(0)
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err == nil {
		_ = tty.Close()
	}
	fmt.Printf("pid=%d ppid=%d sid=%d pgid=%d fg=%d ctty=%v end\n", os.Getpid(), os.Getppid(), sid, pgid, fg, err == nil)
	return 0
}

func programSignals() int {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGWINCH)
	fmt.Println("ready")
	for s := range sigs {
		if s == syscall.SIGINT {
			fmt.Println("got SIGINT")
			return 0
		}
		rows, cols, _ := sessionproc.Size(os.Stdin)
		fmt.Printf("got SIGWINCH %dx%d\n", rows, cols)
	}
	return 2
}

func programEPIPE() int {
	signal.Ignore(syscall.SIGPIPE)
	for {
		if _, err := os.Stdout.Write([]byte("line\n")); err != nil {
			if errors.Is(err, syscall.EPIPE) {
				fmt.Fprint(os.Stderr, "EPIPE")
				return 0
			}
			return 3
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func programEnv() int {
	env := os.Environ()
	slices.Sort(env)
	w := bufio.NewWriter(os.Stdout)
	for _, e := range env {
		fmt.Fprintln(w, e)
	}
	wd, _ := os.Getwd()
	fmt.Fprintln(w, "cwd="+wd)
	_ = w.Flush()
	return 0
}

// programArgs is an agent's program: it prints its whole argument
// list, one quoted argument a line.
func programArgs() int {
	for _, a := range os.Args {
		fmt.Printf("%q\n", a)
	}
	return 0
}

// programSetsidChild starts a child that leaves the POSIX session with
// setsid, prints its PID and exits 0.
func programSetsidChild() int {
	exe, err := os.Executable()
	if err != nil {
		return 3
	}
	p, err := os.StartProcess(exe, []string{exe, testProgramArg, "sleep"}, &os.ProcAttr{
		Files: []*os.File{nil, nil, nil},
		Sys:   &syscall.SysProcAttr{Setsid: true},
	})
	if err != nil {
		return 3
	}
	fmt.Printf("child=%d end\n", p.Pid)
	return 0
}
