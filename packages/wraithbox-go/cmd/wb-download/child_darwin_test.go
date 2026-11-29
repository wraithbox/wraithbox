package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/download/record"
	downloadv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/download/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
)

// testVersion is the version both ends of a test use.
const testVersion = "0.0.1-test"

// inheritedLimit bounds the descriptors init marks close-on-exec.
const inheritedLimit = 4096

// init marks every descriptor the test process inherited, above 2,
// close-on-exec, so that the children get only their ExtraFiles. A CI
// runner leaves descriptors such as 131 open in the processes it
// starts, and wb-download refuses its start on any descriptor beyond
// its outputs. The children themselves keep theirs.
func init() {
	platformProbes = fileLimitProbe
	if os.Getenv(childEnv) != "" {
		return
	}
	for fd := 3; fd < inheritedLimit; fd++ {
		syscall.CloseOnExec(fd)
	}
}

// fileLimitProbe checks, in the running child, that wb-download set its
// entry's file size limit, soft and hard, and can't raise it again
// (S17-03-downloads, "Entries", SEC13-bounded-resources). TestConfined
// runs the claude entry.
func fileLimitProbe(add func(name string, ok bool, err error)) {
	var lim syscall.Rlimit
	err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &lim)
	want := uint64(record.ClaudeFileLimit)
	if err == nil && (lim.Cur != want || lim.Max != want) {
		err = fmt.Errorf("limit %d soft, %d hard, want %d", lim.Cur, lim.Max, want)
	}
	add("file-limit-set", err == nil, err)
	raised := syscall.Rlimit{Cur: want + 1, Max: want + 1}
	err = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &raised)
	add("file-limit-fixed", err != nil, errors.New("the limit was raised"))
}

// childEnviron is the test's environment without GOCOVERDIR: a confined
// child can't write coverage data, and would log that it couldn't.
func childEnviron() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOCOVERDIR=") {
			env = append(env, kv)
		}
	}
	return env
}

// lockedBuffer is the child's log, written by exec's copy and read by
// the test.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// child is a test binary running as wb-download, and wb-hostd's end of
// its pipes.
type child struct {
	t        *testing.T
	cmd      *exec.Cmd
	log      *lockedBuffer
	requests *os.File // wb-hostd's end of the request pipe, nil when not given
	results  *os.File // wb-hostd's end of the result pipe, nil when not given
	done     chan struct{}
}

// pipes are the two pipes of a run, and wb-hostd's ends of them.
type pipes struct {
	requests, results           *os.File // wb-hostd's ends
	childRequests, childResults *os.File // wb-download's ends
}

func newPipes(t *testing.T) *pipes {
	t.Helper()
	reqR, reqW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	resR, resW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, f := range []*os.File{reqR, reqW, resR, resW} {
			_ = f.Close()
		}
	})
	return &pipes{requests: reqW, results: resR, childRequests: reqR, childResults: resW}
}

// bundledCopy copies the test binary to
// <temp>/Wraith Box.app/Contents/MacOS/wb-download, where the shipped
// program runs. Outside a bundle the confined TLS check fails: measured
// on macOS 27.2, the Security framework then reads the metadata of the
// directory that holds the executable, which the profile doesn't allow.
func bundledCopy(t *testing.T) string {
	t.Helper()
	exe := fakeProgram(t, programRel)
	b, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	// fakeProgram made the file 0600, which WriteFile keeps.
	if err := os.WriteFile(exe, b, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(exe, 0o700); err != nil {
		t.Fatal(err)
	}
	return exe
}

// startChild starts a copy of the test binary as wb-download from a fake
// bundle, with the given environment on top of the test's, and files as
// its descriptors from 3 on. p, when not nil, is the run's pipes, whose
// child ends are in files.
func startChild(t *testing.T, p *pipes, files []*os.File, vars ...string) *child {
	t.Helper()
	return startChildLog(t, p, nil, files, vars...)
}

// startChildLog is startChild with log, when not nil, as descriptor 2
// instead of a pipe the test reads.
func startChildLog(t *testing.T, p *pipes, log *os.File, files []*os.File, vars ...string) *child {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	exe := bundledCopy(t)
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	// A childExe in vars replaces this one: exec keeps the last value.
	cmd.Env = append(append(childEnviron(), childEnv+"=1", childVersion+"="+testVersion,
		childExe+"="+exe), vars...)
	cmd.ExtraFiles = files
	c := &child{t: t, cmd: cmd, log: &lockedBuffer{}, done: make(chan struct{})}
	cmd.Stderr = c.log
	if log != nil {
		cmd.Stderr = log
	}
	if p != nil {
		c.requests, c.results = p.requests, p.results
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if p != nil {
		_ = p.childRequests.Close()
		_ = p.childResults.Close()
	}
	go func() {
		_ = cmd.Wait()
		close(c.done)
	}()
	return c
}

// wait waits for the child to exit, and returns its exit status and log.
func (c *child) wait() (int, string) {
	c.t.Helper()
	select {
	case <-c.done:
	case <-time.After(time.Minute):
		_ = c.cmd.Process.Kill()
		<-c.done
	}
	return c.cmd.ProcessState.ExitCode(), c.log.String()
}

// hello reads the child's version record, and sends version as
// wb-hostd's.
func (c *child) hello(version string) {
	c.t.Helper()
	rec := c.read()
	if _, err := hostversion.CheckRecord(nil, testVersion, rec); err != nil {
		c.t.Fatalf("the version record: %v", err)
	}
	c.send(hostversion.Record(version))
}

func (c *child) send(rec []byte) {
	c.t.Helper()
	if err := record.WriteFrame(c.requests, rec); err != nil {
		c.t.Fatalf("send: %v\n%s", err, c.log)
	}
}

func (c *child) sendRequest(m *downloadv1.Request) {
	c.t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	c.send(b)
}

func (c *child) read() []byte {
	c.t.Helper()
	if err := c.results.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
		c.t.Fatal(err)
	}
	rec, err := record.ReadFrame(c.results)
	if err != nil {
		_, logs := c.wait()
		c.t.Fatalf("read: %v\n%s", err, logs)
	}
	return rec
}

// end reads results, each checked as wb-hostd checks them, up to the
// End, and returns its rule.
func (c *child) end(entry string) record.Rule {
	c.t.Helper()
	chk := record.NewChecker(entry)
	for {
		m, err := record.DecodeResult(c.read())
		if err == nil {
			err = chk.Check(m)
		}
		if err != nil {
			c.t.Fatalf("result outside its form: %v", err)
		}
		if e := m.GetEnd(); e != nil {
			return record.Rule(e.GetRule())
		}
	}
}

// wantRefused checks that the child exited 1 with rule logged.
func wantRefused(t *testing.T, code int, logs, rule string) {
	t.Helper()
	if code != 1 || !strings.Contains(logs, `"rule":"`+rule+`"`) {
		t.Fatalf("exit %d, want 1 with %s logged:\n%s", code, rule, logs)
	}
}

func outFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// TestChildStartRefusals: each start rule is logged, and the child exits
// 1 before it confines itself (C12-install-and-downloads).
func TestChildStartRefusals(t *testing.T) {
	cases := []struct {
		name string
		vars []string
		rule record.Rule
	}{
		{"argument", []string{record.EntryEnv + "=restore", childArgs + "=--url"}, record.RuleArguments},
		{"no entry", nil, record.RuleEntryUnknown},
		{"unknown entry", []string{record.EntryEnv + "=build"}, record.RuleEntryUnknown},
		{"no bundle", []string{record.EntryEnv + "=claude", childExe + "=" + filepath.Join(os.TempDir(), "wb-download")}, record.RuleBundleUnknown},
		{"limit already lower", []string{record.EntryEnv + "=claude", childHardLimit + "=4096"}, record.RuleFileLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, logs := startChild(t, nil, nil, tc.vars...).wait()
			wantRefused(t, code, logs, string(tc.rule))
			if strings.Contains(logs, "self-sandbox") {
				t.Errorf("the child reached sandbox_init:\n%s", logs)
			}
		})
	}
}

// TestChildDescriptors: the child confines itself with the real profile,
// then refuses each descriptor set outside the start interface with
// download-descriptor-invalid, before it writes a record.
func TestChildDescriptors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name  string
		entry string
		files func(p *pipes) []*os.File
	}{
		{"none", record.EntryRestore, func(*pipes) []*os.File { return nil }},
		{"no output", record.EntryRestore, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults}
		}},
		{"pipes swapped", record.EntryRestore, func(p *pipes) []*os.File {
			return []*os.File{p.requests, p.results, outFile(t)}
		}},
		{"output a pipe", record.EntryRestore, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults, p.childResults}
		}},
		{"two outputs for restore", record.EntryRestore, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults, outFile(t), outFile(t)}
		}},
		{"two outputs for claude", record.EntryClaude, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults, outFile(t), outFile(t)}
		}},
		{"four outputs", record.EntryClaude, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults, outFile(t), outFile(t), outFile(t), outFile(t)}
		}},
		{"a descriptor past a gap", record.EntryRestore, func(p *pipes) []*os.File {
			return []*os.File{p.childRequests, p.childResults, outFile(t), nil, outFile(t)}
		}},
		{"output read only", record.EntryRestore, func(p *pipes) []*os.File {
			f, err := os.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
			return []*os.File{p.childRequests, p.childResults, f}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := newPipes(t)
			c := startChild(t, nil, tc.files(p), record.EntryEnv+"="+tc.entry)
			code, logs := c.wait()
			wantRefused(t, code, logs, string(record.RuleDescriptorInvalid))
			if !strings.Contains(logs, `"rule":"sandbox-applied"`) {
				t.Errorf("the child didn't confine itself:\n%s", logs)
			}
		})
	}
}

// TestChildLogRefused: a log that is a regular file, or not open for
// writing, is refused with download-descriptor-invalid. The read-only
// one can't carry the refusal, so only the exit status shows it. The
// profile denies the fstat of a regular file there, which refuses it
// as well.
func TestChildLogRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	for _, flag := range []int{os.O_WRONLY, os.O_RDONLY} {
		log, err := os.OpenFile(path, flag|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		p := newPipes(t)
		code, _ := startChildLog(t, p, log, []*os.File{p.childRequests, p.childResults, outFile(t)},
			record.EntryEnv+"="+record.EntryRestore).wait()
		_ = log.Close()
		if code != 1 {
			t.Fatalf("open flag %d: exit %d, want 1", flag, code)
		}
	}
	logs, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logs), `"rule":"download-descriptor-invalid"`) ||
		!strings.Contains(string(logs), "descriptor 2, the log pipe") {
		t.Fatalf("the regular file log wasn't refused:\n%s", logs)
	}
}

// startRun starts a child with a good set of descriptors for entry.
func startRun(t *testing.T, entry string, outputs int, vars ...string) *child {
	t.Helper()
	p := newPipes(t)
	files := []*os.File{p.childRequests, p.childResults}
	for range outputs {
		files = append(files, outFile(t))
	}
	return startChild(t, p, files, append(vars, record.EntryEnv+"="+entry)...)
}

// TestChildVersionRefused: a wb-hostd of another build gets no End
// record, and the child exits 1 with the version rule logged.
func TestChildVersionRefused(t *testing.T) {
	c := startRun(t, record.EntryClaude, 1)
	c.hello("0.0.2-other")
	code, logs := c.wait()
	wantRefused(t, code, logs, string(hostversion.RuleMismatch))
	if err := c.results.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if rec, err := record.ReadFrame(c.results); err == nil {
		t.Fatalf("a record after the refused version: %x", rec)
	}
}

// TestChildCancelled: the confined child ends the run with
// download-cancelled when wb-hostd closes the request pipe, and with
// download-record-form on a request outside its form.
func TestChildCancelled(t *testing.T) {
	c := startRun(t, record.EntryRestore, 1)
	c.hello(testVersion)
	_ = c.requests.Close()
	if rule := c.end(record.EntryRestore); rule != record.RuleCancelled {
		t.Fatalf("End %s, want %s", rule, record.RuleCancelled)
	}
	code, logs := c.wait()
	wantRefused(t, code, logs, string(record.RuleCancelled))

	c = startRun(t, record.EntryRestore, 1)
	c.hello(testVersion)
	c.sendRequest(&downloadv1.Request{Kind: &downloadv1.Request_Restore{Restore: &downloadv1.RestoreStart{MacosVersion: "x"}}})
	if rule := c.end(record.EntryRestore); rule != record.RuleRecordForm {
		t.Fatalf("End %s, want %s", rule, record.RuleRecordForm)
	}
}

// TestConfined runs the probes in a child confined by the real profile
// (S17-03-downloads, "Confinement"): a file in the home directory, TCP
// to port 80, UDP to port 123 and running /bin/echo are denied; TCP to
// port 443 and the interface addresses are allowed. It doesn't probe the
// secret store: the deny-default profile allows no mach-lookup but
// trustd's, so the Keychain's services are out of reach, and checking
// that would need a Security framework call this test binary doesn't
// make.
func TestConfined(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home-file")
	if err := os.WriteFile(home, []byte("a home file"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := startChild(t, nil, nil, record.EntryEnv+"=claude", childProbe+"=1", childHome+"="+home)
	code, logs := c.wait()
	wantRefused(t, code, logs, string(record.RuleDescriptorInvalid))
	if !strings.Contains(logs, `"rule":"sandbox-applied"`) {
		t.Fatalf("the child didn't confine itself:\n%s", logs)
	}
	for _, name := range []string{"home-denied", "tcp-80-denied", "udp-123-denied", "exec-denied", "tcp-443-allowed", "interfaces-read", "file-limit-set", "file-limit-fixed"} {
		if !strings.Contains(logs, probeOK+name+"\n") {
			t.Errorf("probe %s didn't pass:\n%s", name, logs)
		}
	}
}

// liveEnv turns on TestLiveChannel.
const liveEnv = "WB_DOWNLOAD_LIVE_TEST"

// TestLiveChannel fetches the stable channel file from
// downloads.claude.ai in a confined child: DNS, TLS against the system
// roots through trustd, the upstream address rule's interface read, and
// HTTPS on port 443, with the real profile. It needs the internet, so it
// runs only with WB_DOWNLOAD_LIVE_TEST=1:
//
//	WB_DOWNLOAD_LIVE_TEST=1 go test -run TestLiveChannel -v ./cmd/wb-download
func TestLiveChannel(t *testing.T) {
	if os.Getenv(liveEnv) != "1" {
		t.Skip("fetches from downloads.claude.ai: set " + liveEnv + "=1 to run it")
	}
	p := newPipes(t)
	out := outFile(t)
	c := startChild(t, p, []*os.File{p.childRequests, p.childResults, out}, record.EntryEnv+"=claude")
	c.hello(testVersion)
	c.sendRequest(&downloadv1.Request{Kind: &downloadv1.Request_Claude{Claude: &downloadv1.ClaudeStart{Run: downloadv1.ClaudeRun_CLAUDE_RUN_CHANNEL}}})
	rule := c.end(record.EntryClaude)
	code, logs := c.wait()
	t.Logf("wb-download's log:\n%s", logs)
	if rule != record.RuleDone || code != 0 {
		t.Fatalf("End %s, exit %d", rule, code)
	}
	got, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+\s*$`).Match(got) {
		t.Fatalf("the channel file holds %s", strconv.Quote(string(got)))
	}
}
