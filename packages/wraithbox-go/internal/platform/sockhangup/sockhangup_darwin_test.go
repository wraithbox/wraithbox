package sockhangup

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
)

// childCase names the case a child runs: the test binary again, since a
// Seatbelt profile can't be undone (internal/platform/selfsandbox).
const (
	childCase = "WB_SOCKHANGUP_TEST_CASE"
	resultOK  = "RESULT ok"
)

func TestMain(m *testing.M) {
	if os.Getenv(childCase) == "confined" {
		os.Exit(runConfined())
	}
	os.Exit(m.Run())
}

// runConfined confines the child with a profile that denies everything,
// stricter than any daemon's, and asks about the sockets it inherited:
// descriptor 3's peer is open, 4's shut down its writes, and 5's closed.
func runConfined() int {
	err := selfsandbox.Confine(selfsandbox.Profile{Name: "deny-all", Text: "(version 1)\n(deny default)\n"}, nil)
	if err != nil {
		fmt.Println("FAIL Confine:", err)
		return 1
	}
	for fd, want := range map[uintptr]bool{3: false, 4: false, 5: true} {
		if got, err := HungUp(os.NewFile(fd, "socket")); err != nil || got != want {
			fmt.Printf("FAIL HungUp(%d) = %v, %v, want %v\n", fd, got, err, want)
			return 1
		}
	}
	// Wait duplicates the descriptor, which works under (deny default)
	// too. The peer closed, so it answers before it waits.
	if got, err := Wait(os.NewFile(5, "socket"), make(chan struct{})); err != nil || !got {
		fmt.Printf("FAIL Wait(5) = %v, %v, want true\n", got, err)
		return 1
	}
	fmt.Println(resultOK)
	return 0
}

// TestHungUpConfined: poll and Wait's duplicate work on the process's own
// sockets under (deny default), so they work under wb-proxyd's Seatbelt
// profile, which allows more (S04-03-self-sandboxing).
func TestHungUpConfined(t *testing.T) {
	var files []*os.File
	for _, end := range []func(theirs *net.UnixConn) error{
		func(*net.UnixConn) error { return nil },
		(*net.UnixConn).CloseWrite,
		(*net.UnixConn).Close,
	} {
		ours, theirs := unixPair(t)
		mustDo(t, end(theirs))
		f, err := ours.File()
		mustDo(t, err)
		t.Cleanup(func() { _ = f.Close() })
		files = append(files, f)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childCase+"=confined")
	cmd.ExtraFiles = files
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(resultOK)) {
		t.Fatalf("the confined child: %v\n%s", err, out)
	}
}
