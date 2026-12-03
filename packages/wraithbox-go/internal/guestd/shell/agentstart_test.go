package shell

import (
	"strings"
	"testing"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent/claude"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/users"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/termsetup"
)

// sessionNames are the names of a session's own environment: the
// terminal variables, the user's record, the trust variables and the
// helper's TMPDIR.
func sessionNames() map[string]bool {
	names := map[string]bool{"TMPDIR": true}
	for _, n := range termsetup.EnvNames {
		names[n] = true
	}
	for _, v := range environment(users.User{}, nil) {
		name, _, _ := strings.Cut(v, "=")
		names[name] = true
	}
	return names
}

// TestAgentEnvNames: no agent's Launch variable or host variable
// replaces a variable of the session's own, or one the dynamic loader
// reads, and the two lists share no name, so the environment holds each
// name once (S14-00-claude-in-guest, "Starting the agent").
func TestAgentEnvNames(t *testing.T) {
	own := sessionNames()
	for _, a := range []agent.Agent{claude.New()} {
		t.Run(a.Command().Name, func(t *testing.T) {
			launch := a.Launch()
			seen := map[string]bool{}
			names := append([]string(nil), launch.HostVariables...)
			for _, v := range launch.Env {
				name, _, ok := strings.Cut(v, "=")
				if !ok {
					t.Errorf("Launch variable %q has no =", v)
				}
				names = append(names, name)
			}
			for _, name := range names {
				switch {
				case name == "":
					t.Error("an empty name")
				case own[name]:
					t.Errorf("%s is a session variable", name)
				case strings.HasPrefix(name, "DYLD_"), strings.HasPrefix(name, "LD_"):
					t.Errorf("%s is a dynamic loader variable", name)
				case seen[name]:
					t.Errorf("%s comes twice", name)
				}
				seen[name] = true
			}
		})
	}
}
