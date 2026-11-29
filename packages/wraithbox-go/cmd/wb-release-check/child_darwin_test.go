package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/hostversion"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/pgpsig/pgpsigtest"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/releasecheck/record"
)

// testVersion is the version both ends of a test use.
const testVersion = "0.0.1-test"

// inheritedLimit bounds the descriptors init marks close-on-exec.
const inheritedLimit = 4096

// init marks every descriptor the test process inherited, above 2,
// close-on-exec, so that the children get only their ExtraFiles. A CI
// runner leaves descriptors open in the processes it starts, and
// wb-release-check refuses its start on any descriptor past 6.
func init() {
	if os.Getenv(childEnv) != "" {
		return
	}
	for fd := 3; fd < inheritedLimit; fd++ {
		syscall.CloseOnExec(fd)
	}
}

var (
	keyOnce sync.Once
	key     *pgpsigtest.Key
	keyErr  error
)

// testKey is the release key of the test releases, made once.
func testKey(t *testing.T) *pgpsigtest.Key {
	t.Helper()
	keyOnce.Do(func() { key, keyErr = pgpsigtest.NewKey(2048) })
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	return key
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

// release is the three files of a test release.
type release struct {
	manifest, signature, binary []byte
}

var testBinary = []byte("\xcf\xfa\xed\xfe a Mach-O binary")

// goodRelease is release 2.1.311 of testBinary, signed with the test
// key.
func goodRelease(t *testing.T) release {
	t.Helper()
	return releaseOf(t, testBinary)
}

// releaseOf is release 2.1.311 of binary, signed with the test key.
func releaseOf(t *testing.T, binary []byte) release {
	t.Helper()
	sum := sha256.Sum256(binary)
	m := []byte(fmt.Sprintf(`{"version": "2.1.311", "platforms": {"darwin-arm64": {"binary": "claude", "checksum": %q, "size": %d}}}`,
		hex.EncodeToString(sum[:]), len(binary)))
	sig := pgpsigtest.Armor(pgpsig.TypeSignature, testKey(t).Sign(m, pgpsigtest.Options{}))
	return release{manifest: m, signature: sig, binary: binary}
}

// readOnly writes b to a new file and opens it for reading only.
func readOnly(t *testing.T, name string, b []byte) *os.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// socketPair is a connected pair of Unix-domain sockets of type typ:
// wb-hostd's end as a net.Conn, and the child's as a file. A datagram
// pair's host end is nil. Both ends are close-on-exec, so a child gets
// the child end only as one of its ExtraFiles.
func socketPair(t *testing.T, typ int) (net.Conn, *os.File) {
	t.Helper()
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, typ, 0)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	host := os.NewFile(uintptr(fds[0]), "host end")
	child := os.NewFile(uintptr(fds[1]), "child end")
	t.Cleanup(func() { _ = host.Close(); _ = child.Close() })
	if typ != syscall.SOCK_STREAM {
		return nil, child
	}
	conn, err := net.FileConn(host)
	if err != nil {
		t.Fatal(err)
	}
	_ = host.Close()
	t.Cleanup(func() { _ = conn.Close() })
	return conn, child
}

// child is a test binary running as wb-release-check.
type child struct {
	t    *testing.T
	cmd  *exec.Cmd
	log  *lockedBuffer
	done chan struct{}
}

// startChild starts the test binary as wb-release-check, with the given
// environment on top of the test's, and files as its descriptors from 3
// on. The parent's copies of files are closed once it has started.
func startChild(t *testing.T, files []*os.File, vars ...string) *child {
	t.Helper()
	return startChildLog(t, nil, files, vars...)
}

// startChildLog is startChild with log, when not nil, as descriptor 2
// instead of a pipe the test reads.
func startChildLog(t *testing.T, log *os.File, files []*os.File, vars ...string) *child {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(append(childEnviron(), childEnv+"=1", childVersion+"="+testVersion,
		childKey+"="+string(testKey(t).Armored())), vars...)
	cmd.ExtraFiles = files
	c := &child{t: t, cmd: cmd, log: &lockedBuffer{}, done: make(chan struct{})}
	cmd.Stderr = c.log
	if log != nil {
		cmd.Stderr = log
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f != nil {
			_ = f.Close()
		}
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
		c.t.Fatalf("the child didn't exit: %s", c.log.String())
	}
	return c.cmd.ProcessState.ExitCode(), c.log.String()
}

// startRun starts a child on rel with a stream result channel, and
// returns the host end of the channel.
func startRun(t *testing.T, rel release, vars ...string) (*child, net.Conn) {
	t.Helper()
	conn, end := socketPair(t, syscall.SOCK_STREAM)
	files := []*os.File{
		end,
		readOnly(t, "manifest.json", rel.manifest),
		readOnly(t, "manifest.json.sig", rel.signature),
		readOnly(t, "claude", rel.binary),
	}
	// The binary's offset is at its end, as it would be after a write:
	// the check reads from offset 0 all the same.
	if _, err := files[3].Seek(0, io.SeekEnd); err != nil {
		t.Fatal(err)
	}
	return startChild(t, files, vars...), conn
}

// request is wb-hostd's side of a run: the version exchange, the
// request, and the record.
func request(t *testing.T, conn net.Conn, line string) (record.Record, error) {
	t.Helper()
	if _, err := hostversion.Exchange(t.Context(), slog.New(slog.DiscardHandler), conn, testVersion); err != nil {
		return record.Record{}, err
	}
	if _, err := io.WriteString(conn, line); err != nil {
		return record.Record{}, err
	}
	return record.ReadRecord(conn)
}

// wantRule fails the test unless log holds rule.
func wantRule(t *testing.T, log string, rule string) {
	t.Helper()
	if !strings.Contains(log, `"rule":"`+rule+`"`) {
		t.Errorf("no rule %s in the log: %s", rule, log)
	}
}

// TestConfined runs a check in the confined child: it reads its four
// descriptors and writes a pass record, and then fails to open a file,
// to connect, and to start /bin/echo (S04-05-helper-programs,
// "`wb-release-check`", SEC12-least-privilege).
func TestConfined(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home-file")
	if err := os.WriteFile(home, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, conn := startRun(t, goodRelease(t), childProbe+"=1", childHome+"="+home)
	rec, err := request(t, conn, "2.1.311\n")
	code, log := c.wait()
	if err != nil || !rec.Pass || rec.Checksum != sha256.Sum256(testBinary) {
		t.Fatalf("record %+v, %v; log %s", rec, err, log)
	}
	t.Logf("the child's log: %s", log)
	if code != 0 {
		t.Errorf("exit %d after a pass", code)
	}
	wantRule(t, log, "sandbox-applied")
	wantRule(t, log, string(record.RuleChecked))
	for _, p := range []string{"home-denied", "tcp-denied", "exec-denied"} {
		if !strings.Contains(log, probeOK+p) {
			t.Errorf("probe %s didn't pass: %s", p, log)
		}
	}
	if strings.Contains(log, probeFail) {
		t.Errorf("a probe failed: %s", log)
	}
}

// TestFailRecords: a failed check and a request outside the form each
// write the fail record of their rule, log it, and exit 1.
func TestFailRecords(t *testing.T) {
	tampered := goodRelease(t)
	tampered.manifest = bytes.Replace(tampered.manifest, []byte("2.1.311"), []byte("2.1.312"), 1)
	cases := []struct {
		name string
		rel  release
		line string
		want record.Rule
	}{
		{"a changed manifest", tampered, "2.1.312\n", record.RuleSignatureInvalid},
		{"another version", goodRelease(t), "2.1.310\n", record.RuleVersionMismatch},
		{"a request outside the form", goodRelease(t), "latest\n", record.RuleRequestInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, conn := startRun(t, tc.rel)
			rec, err := request(t, conn, tc.line)
			code, log := c.wait()
			if err != nil || rec.Pass || rec.Rule != tc.want {
				t.Fatalf("record %+v, %v, want fail %s; log %s", rec, err, tc.want, log)
			}
			if code != 1 {
				t.Errorf("exit %d after a fail record", code)
			}
			wantRule(t, log, string(tc.want))
		})
	}
}

// TestVersionRefused: a peer of another version gets no request read
// and no record.
func TestVersionRefused(t *testing.T) {
	c, conn := startRun(t, goodRelease(t))
	_, err := hostversion.Exchange(t.Context(), slog.New(slog.DiscardHandler), conn, "0.0.2-test")
	code, log := c.wait()
	if err == nil || code != 1 {
		t.Fatalf("exchange %v, exit %d; log %s", err, code, log)
	}
	wantRule(t, log, hostversion.RuleMismatch)
}

// TestKeyRefused: a release key that doesn't parse refuses the start
// with its rule, exit 1 and no record.
func TestKeyRefused(t *testing.T) {
	c, conn := startRun(t, goodRelease(t), childKey+"=not a key")
	code, log := c.wait()
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	wantRule(t, log, string(record.RuleKeyInvalid))
	if b, err := io.ReadAll(conn); err != nil || len(b) != 0 {
		t.Errorf("the channel held %q, %v, want nothing", b, err)
	}
}

// TestRecordFailed: a host end closed after the request leaves the
// record unwritten, which the child logs with its rule and exit 1. The
// binary is 32 MiB, so the child is still hashing it when the host end
// closes.
func TestRecordFailed(t *testing.T) {
	rel := releaseOf(t, bytes.Repeat([]byte{0xcf}, 32<<20))
	c, conn := startRun(t, rel)
	if _, err := hostversion.Exchange(t.Context(), slog.New(slog.DiscardHandler), conn, testVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "2.1.311\n"); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	code, log := c.wait()
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	wantRule(t, log, string(record.RuleChecked))
	wantRule(t, log, string(record.RuleRecordFailed))
}

// unconnectedSocket is a Unix-domain stream socket with no peer.
func unconnectedSocket(t *testing.T) *os.File {
	t.Helper()
	syscall.ForkLock.RLock()
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "unconnected")
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// peerClosedSocket is one end of a stream socket pair whose other end is
// closed.
func peerClosedSocket(t *testing.T) *os.File {
	t.Helper()
	conn, f := socketPair(t, syscall.SOCK_STREAM)
	_ = conn.Close()
	return f
}

// pipeReadEnd is the read end of a pipe.
func pipeReadEnd(t *testing.T) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	return r
}

// readWriteFile is a regular file open for reading and writing.
func readWriteFile(t *testing.T) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "rw"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// openDir is a directory open for reading.
func openDir(t *testing.T) *os.File {
	t.Helper()
	f, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// TestDescriptorRefused feeds the child each wrong descriptor and sees
// it refuse the start after the deny probe, with no record.
func TestDescriptorRefused(t *testing.T) {
	rel := goodRelease(t)
	stream := func() *os.File { _, f := socketPair(t, syscall.SOCK_STREAM); return f }
	gram := func() *os.File { _, f := socketPair(t, syscall.SOCK_DGRAM); return f }
	file := func(name string) *os.File { return readOnly(t, name, rel.manifest) }
	unconnected := func() *os.File { return unconnectedSocket(t) }
	peerClosed := func() *os.File { return peerClosedSocket(t) }
	pipeRead := func() *os.File { return pipeReadEnd(t) }
	readWrite := func() *os.File { return readWriteFile(t) }
	dir := func() *os.File { return openDir(t) }
	cases := map[string]func() []*os.File{
		"none":                     func() []*os.File { return nil },
		"no binary":                func() []*os.File { return []*os.File{stream(), file("m"), file("s")} },
		"a pipe for the channel":   func() []*os.File { return []*os.File{pipeRead(), file("m"), file("s"), file("b")} },
		"a datagram channel":       func() []*os.File { return []*os.File{gram(), file("m"), file("s"), file("b")} },
		"a file for the channel":   func() []*os.File { return []*os.File{file("c"), file("m"), file("s"), file("b")} },
		"an unconnected channel":   func() []*os.File { return []*os.File{unconnected(), file("m"), file("s"), file("b")} },
		"a channel without a peer": func() []*os.File { return []*os.File{peerClosed(), file("m"), file("s"), file("b")} },
		"a writable manifest":      func() []*os.File { return []*os.File{stream(), readWrite(), file("s"), file("b")} },
		"a directory signature":    func() []*os.File { return []*os.File{stream(), file("m"), dir(), file("b")} },
		"a pipe for the binary":    func() []*os.File { return []*os.File{stream(), file("m"), file("s"), pipeRead()} },
		"a socket for the binary":  func() []*os.File { return []*os.File{stream(), file("m"), file("s"), stream()} },
		"descriptor 7 open":        func() []*os.File { return []*os.File{stream(), file("m"), file("s"), file("b"), file("x")} },
		"descriptor 9 open":        func() []*os.File { return []*os.File{stream(), file("m"), file("s"), file("b"), nil, nil, file("x")} },
	}
	// reasons are the refusals whose reason the test checks too.
	reasons := map[string]string{
		"an unconnected channel":   "has no peer",
		"a channel without a peer": "has no peer",
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			code, log := startChild(t, files()).wait()
			if r := reasons[name]; !strings.Contains(log, r) {
				t.Errorf("no %q in the log: %s", r, log)
			}
			if code != 1 {
				t.Errorf("exit %d", code)
			}
			wantRule(t, log, string(record.RuleDescriptorInvalid))
			if i, j := strings.Index(log, "sandbox-applied"), strings.Index(log, string(record.RuleDescriptorInvalid)); i < 0 || j < i {
				t.Errorf("the descriptors were checked before the deny probe: %s", log)
			}
		})
	}
}

// TestLogRefused: a log descriptor that isn't a pipe refuses the start.
// The refusal is written to that descriptor all the same.
func TestLogRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	logFile, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = logFile.Close() }()
	rel := goodRelease(t)
	_, end := socketPair(t, syscall.SOCK_STREAM)
	files := []*os.File{end, readOnly(t, "m", rel.manifest), readOnly(t, "s", rel.signature), readOnly(t, "b", rel.binary)}
	code, _ := startChildLog(t, logFile, files).wait()
	log, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	wantRule(t, string(log), string(record.RuleDescriptorInvalid))
}
