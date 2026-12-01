package sockunread

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/platform/selfsandbox"
)

// childCase names the case a child runs: the test binary again, since a
// Seatbelt profile can't be undone (internal/platform/selfsandbox).
const (
	childCase = "WB_SOCKUNREAD_TEST_CASE"
	resultOK  = "RESULT ok"
	// confinedWant is the unread bytes in the socket the child inherits.
	confinedWant = 5
)

func TestMain(m *testing.M) {
	if os.Getenv(childCase) == "confined" {
		os.Exit(runConfined())
	}
	os.Exit(m.Run())
}

// runConfined confines the child with a profile that denies everything,
// stricter than any daemon's, and asks for the unread bytes of the socket
// it inherited as descriptor 3.
func runConfined() int {
	sock := os.NewFile(3, "socket")
	err := selfsandbox.Confine(selfsandbox.Profile{Name: "deny-all", Text: "(version 1)\n(deny default)\n"}, nil)
	if err != nil {
		fmt.Println("FAIL Confine:", err)
		return 1
	}
	if n, err := Unread(sock); err != nil || n != confinedWant {
		fmt.Printf("FAIL Unread = %d, %v, want %d\n", n, err, confinedWant)
		return 1
	}
	fmt.Println(resultOK)
	return 0
}

// TestUnreadConfined: getsockopt SO_NREAD works on the process's own
// socket under (deny default), so it works under wb-proxyd's Seatbelt
// profile, which allows more (S04-03-self-sandboxing; I950).
func TestUnreadConfined(t *testing.T) {
	ours, theirs := tcpPair(t)
	if _, err := theirs.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	waitUnread(t, ours, confinedWant)
	f, err := ours.File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), childCase+"=confined")
	cmd.ExtraFiles = []*os.File{f}
	out, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte(resultOK)) {
		t.Fatalf("the confined child: %v\n%s", err, out)
	}
}
