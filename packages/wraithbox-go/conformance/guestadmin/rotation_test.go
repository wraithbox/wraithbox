//go:build conformance && darwin

package guestadmin

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// userEnv names the user the check may rotate and leave disabled. In
// a product image that is wbadmin. On a vm:provision guest it is the
// SSH user, which holds the volume's only secure token.
const userEnv = "WB_CONFORMANCE_ADMIN_USER"

// The programs the check runs, each at its fixed path, never from
// PATH, with fixed arguments and no shell, as wb-guestd runs them
// (S15-04-guest-admin, "One password per VM", step 5).
const (
	pwpolicy    = "/usr/bin/pwpolicy"
	sysadminctl = "/usr/sbin/sysadminctl"
	dscl        = "/usr/bin/dscl"
	diskutil    = "/usr/sbin/diskutil"
	ps          = "/bin/ps"
)

// childEnv is the whole environment of every program the check runs.
var childEnv = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=C"}

const (
	// stepDeadline bounds each program the check runs, the deadline of
	// each step of the rotation (#663, decision 3).
	stepDeadline = 30 * time.Second
	// sampleEvery is how often the process list is read while
	// sysadminctl runs (#663, decision 6). A sample that takes longer
	// delays the next one.
	sampleEvery = 10 * time.Millisecond
)

// The parts of the programs' output the check reads.
const (
	tokenEnabled    = "Secure token is ENABLED"
	authFailed      = "eDSAuthFailed"
	accountDisabled = "eDSAuthAccountDisabled"
	resetDone       = "- Done"
	tokenRefused    = "not permitted without secure token unlock"
)

// userName is the form a short user name passed to the programs must
// have, so none starts with a hyphen.
var userName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,31}$`)

type result struct {
	out  string
	code int
	took time.Duration
}

// run runs name with args and stdin, and fails the test when it can't
// start or passes its deadline. A nonzero exit is the caller's to read.
func run(t *testing.T, stdin, name string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), stepDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = childEnv
	// No child gets a controlling terminal, so none can prompt on one
	// and each reads its passwords from standard input only.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = strings.NewReader(stdin)
	began := time.Now()
	out, err := cmd.CombinedOutput()
	r := result{out: string(out), took: time.Since(began)}
	if ctx.Err() != nil {
		t.Fatalf("%s %v: past its %v deadline", name, args, stepDeadline)
	}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		t.Fatalf("%s %v: %v", name, args, err)
	}
	return r
}

// newPassword returns a random password that nothing keeps.
func newPassword() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// target skips the test unless it runs as root in a guest with the
// user to rotate named, and returns that user and its password, read
// from the first line of standard input.
func target(t *testing.T) (name, password string) {
	t.Helper()
	if vmm, err := unix.SysctlUint32("kern.hv_vmm_present"); err != nil || vmm != 1 {
		t.Skipf("not in a guest: kern.hv_vmm_present %d, %v", vmm, err)
	}
	if os.Geteuid() != 0 {
		t.Skip("needs root, as wb-guestd runs")
	}
	name = os.Getenv(userEnv)
	if name == "" {
		t.Skipf("set %s to the user this check may rotate and leave disabled, and its password on standard input", userEnv)
	}
	if !userName.MatchString(name) {
		t.Fatalf("%s=%q isn't a short user name", userEnv, name)
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	password = strings.TrimSuffix(line, "\n")
	if err != nil || password == "" {
		t.Fatalf("read %s's password from the first line of standard input: %v", name, err)
	}
	return name, password
}

type admin struct {
	t    *testing.T
	name string
	guid string
	// secrets are the passwords the check knows, which no output it
	// logs may hold.
	secrets []string
}

// shown returns out to log, or a placeholder and a failure when out
// holds one of the passwords (SEC04-no-guest-secrets).
func (a *admin) shown(what, out string) string {
	a.t.Helper()
	for _, secret := range a.secrets {
		if strings.Contains(out, secret) {
			a.t.Errorf("%s: the output holds a password, withheld", what)
			return "(withheld: holds a password)"
		}
	}
	return strings.TrimSpace(out)
}

func newAdmin(t *testing.T, name string) *admin {
	t.Helper()
	r := run(t, "", dscl, ".", "-read", "/Users/"+name, "GeneratedUID")
	guid, ok := strings.CutPrefix(strings.TrimSpace(r.out), "GeneratedUID: ")
	if r.code != 0 || !ok || guid == "" {
		t.Fatalf("read %s's GeneratedUID: exit %d, %q", name, r.code, r.out)
	}
	return &admin{t: t, name: name, guid: guid}
}

// tokenUsable checks after step that the user's secure token is
// enabled and that the volume lists the user as a crypto user, and
// logs both outputs.
func (a *admin) tokenUsable(step string) {
	t := a.t
	t.Helper()
	status := run(t, "", sysadminctl, "-secureTokenStatus", a.name)
	t.Logf("measure: after %s, sysadminctl -secureTokenStatus: exit %d, %s", step, status.code, a.shown("secureTokenStatus", status.out))
	if !strings.Contains(status.out, tokenEnabled) {
		t.Errorf("after %s: the secure token isn't enabled", step)
	}
	users := run(t, "", diskutil, "apfs", "listCryptoUsers", "/")
	t.Logf("measure: after %s, diskutil apfs listCryptoUsers /: exit %d\n%s", step, users.code, a.shown("listCryptoUsers", users.out))
	if users.code != 0 || !strings.Contains(users.out, a.guid) {
		t.Errorf("after %s: listCryptoUsers doesn't list %s (%s)", step, a.name, a.guid)
	}
}

// authonly runs `dscl . -authonly <user>` with the password on its
// standard input, never in its arguments (SEC04-no-guest-secrets).
func (a *admin) authonly(password string) result {
	return run(a.t, password+"\n", dscl, ".", "-authonly", a.name)
}

// wantAuth checks that password authenticates when ok is set, and is
// refused with refusal otherwise.
func (a *admin) wantAuth(step, which, password string, ok bool, refusal string) {
	t := a.t
	t.Helper()
	r := a.authonly(password)
	t.Logf("measure: after %s, dscl . -authonly with the %s password: exit %d", step, which, r.code)
	switch {
	case ok && r.code != 0:
		t.Errorf("after %s: the %s password is refused: exit %d, %s", step, which, r.code, a.shown("dscl", r.out))
	case !ok && (r.code == 0 || !strings.Contains(r.out, refusal)):
		t.Errorf("after %s: the %s password: exit %d, %q, want a refusal with %s", step, which, r.code, a.shown("dscl", r.out), refusal)
	}
}

func (a *admin) policy(flag string) {
	t := a.t
	t.Helper()
	r := run(t, "", pwpolicy, "-u", a.name, flag)
	t.Logf("measure: pwpolicy -u %s %s: exit %d, %s", a.name, flag, r.code, a.shown("pwpolicy", r.out))
	if r.code != 0 {
		t.Fatalf("pwpolicy %s: exit %d", flag, r.code)
	}
}

// samples is what the process list showed while sysadminctl ran.
type samples struct {
	taken  int
	failed int
	// sawReset counts the samples that show the sysadminctl call, so a
	// clean result covers the call and not only the time around it.
	sawReset int
	leaked   int
}

// sampleProcesses reads `ps -axww` every sampleEvery until stop is
// closed, and counts the samples that hold one of secrets. It never
// keeps or logs a sample.
func sampleProcesses(ctx context.Context, secrets []string, stop <-chan struct{}, done chan<- samples) {
	var s samples
	tick := time.NewTicker(sampleEvery)
	defer tick.Stop()
	for {
		out, err := exec.CommandContext(ctx, ps, "-axww", "-o", "pid=,command=").Output()
		s.taken++
		if err != nil {
			s.failed++
		}
		if bytes.Contains(out, []byte("sysadminctl -resetPasswordFor")) {
			s.sawReset++
		}
		for _, secret := range secrets {
			if bytes.Contains(out, []byte(secret)) {
				s.leaked++
			}
		}
		select {
		case <-stop:
			done <- s
			return
		case <-tick.C:
		}
	}
}

// reset runs the reset of step 5 with both passwords on standard
// input, the new one first and then the admin password: the order
// sysadminctl reads them in on macOS 27 (#922). It reads the process
// list while the call runs, and returns the call's result.
func (a *admin) reset(step, oldPassword, newPassword string) result {
	t := a.t
	t.Helper()
	stop, done := make(chan struct{}), make(chan samples, 1)
	go sampleProcesses(t.Context(), []string{oldPassword, newPassword}, stop, done)
	r := run(t, newPassword+"\n"+oldPassword+"\n", sysadminctl,
		"-resetPasswordFor", a.name, "-newPassword", "-", "-adminUser", a.name, "-adminPassword", "-")
	close(stop)
	s := <-done
	t.Logf("measure: %s, sysadminctl -resetPasswordFor: exit %d in %v, %s", step, r.code, r.took, a.shown("sysadminctl", r.out))
	// A sample of ps takes longer than sampleEvery, so the cadence
	// measured is what the result rests on.
	t.Logf("measure: %s, ps -axww every %v asked, every %v measured: %d samples, %d failed, %d showed the call, %d showed a password",
		step, sampleEvery, r.took/time.Duration(max(s.taken, 1)), s.taken, s.failed, s.sawReset, s.leaked)
	if s.leaked > 0 {
		t.Errorf("%s: %d samples of the process list showed a password", step, s.leaked)
	}
	if s.sawReset == 0 || s.failed > 0 {
		t.Errorf("%s: the process list didn't cover the call: %d samples showed it, %d failed", step, s.sawReset, s.failed)
	}
	return r
}

// rotate runs the sequence of S15-04-guest-admin, "One password per
// VM", step 5, from oldPassword to newPassword, and checks each
// property of #663's decision 6 after each step.
func (a *admin) rotate(round, oldPassword, newPassword string) {
	t := a.t
	t.Helper()
	a.policy("-enableuser")
	a.tokenUsable(round + " enable")

	r := a.reset(round+" reset", oldPassword, newPassword)
	if !strings.Contains(r.out, resetDone) || strings.Contains(r.out, tokenRefused) {
		t.Errorf("%s reset: sysadminctl didn't report the reset done", round)
	}
	a.tokenUsable(round + " reset")
	a.wantAuth(round+" reset", "old", oldPassword, false, authFailed)
	a.wantAuth(round+" reset", "new", newPassword, true, "")

	a.policy("-disableuser")
	a.tokenUsable(round + " disable")
	a.wantAuth(round+" disable", "old", oldPassword, false, accountDisabled)
	a.wantAuth(round+" disable", "new", newPassword, false, accountDisabled)
}

// refusedReset runs the reset with a wrong admin password while the
// user is enabled, and checks that nothing changed. sysadminctl
// refuses it without the secure token unlock, and the check logs the
// exit status it refuses with.
func (a *admin) refusedReset(current string) {
	t := a.t
	t.Helper()
	decoy, wrong := newPassword(), newPassword()
	a.secrets = append(a.secrets, decoy, wrong)
	a.policy("-enableuser")
	r := a.reset("refused reset", wrong, decoy)
	if !strings.Contains(r.out, tokenRefused) {
		t.Errorf("refused reset: sysadminctl didn't report the refusal: %q", a.shown("sysadminctl", r.out))
	}
	a.wantAuth("refused reset", "decoy", decoy, false, authFailed)
	a.wantAuth("refused reset", "current", current, true, "")
	a.policy("-disableuser")
	a.tokenUsable("refused reset")
}

// TestAdminRotation runs the guest admin password's rotation twice on
// the user userEnv names: from its password to a new one, and from that
// to another. The second round shows that the token unlocks with the
// password the first round set, as the next rotation of a VM's
// password needs (S15-04-guest-admin, "One password per VM"). Between
// them a reset with a wrong admin password is refused and changes
// nothing. Each round checks, after enable, reset and disable, that
// the token is enabled and the volume lists the user, that `dscl .
// -authonly` refuses the old password and takes the new one, and that
// `ps -axww`, read as often as it runs, every 10 ms at most, during
// the reset never shows either password (#922; #663, decision 6; SEC04-no-guest-secrets;
// SEC11-root-gains-nothing).
func TestAdminRotation(t *testing.T) {
	name, first := target(t)
	a := newAdmin(t, name)
	second, third := newPassword(), newPassword()
	a.secrets = []string{first, second, third}
	a.tokenUsable("start")
	a.wantAuth("start", "current", first, true, "")
	if t.Failed() {
		t.FailNow()
	}
	t.Cleanup(func() { disableUser(t, name) })

	a.rotate("first round", first, second)
	if t.Failed() {
		t.FailNow()
	}
	a.refusedReset(second)
	a.rotate("second round", second, third)
}

// disableUser leaves the user disabled however the test ended. It has
// a context of its own, since the test's is canceled before cleanups
// run.
func disableUser(t *testing.T, name string) {
	ctx, cancel := context.WithTimeout(context.Background(), stepDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, pwpolicy, "-u", name, "-disableuser")
	cmd.Env = childEnv
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	t.Logf("measure: cleanup, pwpolicy -u %s -disableuser: %v, %s", name, err, strings.TrimSpace(string(out)))
	if err != nil {
		t.Errorf("cleanup: %s isn't disabled: %v", name, err)
	}
}
