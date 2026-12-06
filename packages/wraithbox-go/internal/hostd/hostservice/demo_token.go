package hostservice

// DEMO SHORTCUT, branch demo/2026-12-07 only, never to be merged.
//
// It reads a real long-lived Claude Code token from a file on the host
// and sends it into the guest as CLAUDE_CODE_OAUTH_TOKEN. This breaks
// SEC04-no-guest-secrets on purpose: on main, the guest gets a
// placeholder and wb-proxyd swaps in the credential (M4.10, #889-#893).

import (
	"os"
	"path/filepath"
	"strings"

	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
)

func demoAgentEnv() []*guestv1.AgentEnv {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(home, ".config", "wraithbox", "demo-oauth-token"))
	if err != nil {
		return nil
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return nil
	}
	return []*guestv1.AgentEnv{{Name: "CLAUDE_CODE_OAUTH_TOKEN", Value: tok}}
}
