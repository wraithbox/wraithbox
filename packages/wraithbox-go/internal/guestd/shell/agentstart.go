package shell

import (
	"bytes"
	"context"
	"log/slog"
	"slices"

	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/agent"
	guestv1 "github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/gen/wraithbox/guest/v1"
	"github.com/wraithbox/wraithbox/packages/wraithbox-go/internal/guestd/procs"
)

// The rules of an agent start's refusals (S14-00-claude-in-guest,
// "Starting the agent"). Each is in the Refusal and in wb-guestd's log.
const (
	// RuleAgentUnknown: no agent has the start's command name.
	RuleAgentUnknown = "agent-unknown"
	// RuleAgentEnvName: an agent_env name the agent's Launch doesn't
	// list, or a name twice.
	RuleAgentEnvName = "agent-env-name"
	// RuleAgentEnvValue: an agent_env value that isn't 1 to 256 bytes of
	// printable ASCII.
	RuleAgentEnvValue = "agent-env-value"
	// RuleAgentBinaryUnsafe: the agent's program fails ProgramCheck.
	RuleAgentBinaryUnsafe = "agent-binary-unsafe"
)

// maxAgentEnvValue bounds an agent_env value, as guest.proto's
// SessionStart says.
const maxAgentEnvValue = 256

// AgentStart is the agent part of a session start: the agent's command
// name, its arguments as wb gave them, and the variables the host adds
// (guest.proto, SessionStart).
type AgentStart struct {
	Name string
	Args [][]byte
	Env  []*guestv1.AgentEnv
}

// program is what a session's helper runs: its form, the variables the
// agent adds to the session's environment, the names of those the host
// sent, and the agent's program to check before the start.
type program struct {
	form      HelperForm
	env       []string
	hostNames []string
	checkAt   string
}

// checkAgent checks an agent start against agents, and returns its
// program, or the rule of the first problem and what it refused: the
// agent's or the variable's name. The environment it adds is the
// agent's Launch variables, then the host's agent_env, each name of
// which the Launch lists (S06-08-projects-and-sessions, "The
// environment"; SEC04-no-guest-secrets: the host sends placeholders
// only, under the credential bindings' names).
func checkAgent(agents []agent.Agent, a AgentStart) (prog program, rule, refused string) {
	ag, ok := agent.Lookup(agents, a.Name)
	if !ok || !validAgentName(a.Name) {
		return program{}, RuleAgentUnknown, a.Name
	}
	args := make([]string, 0, len(a.Args))
	for _, arg := range a.Args {
		// exec(2) can't pass a NUL byte, and wb-hostd checked for none.
		if bytes.IndexByte(arg, 0) >= 0 {
			return program{}, RuleStartInvalid, a.Name
		}
		args = append(args, string(arg))
	}
	launch := ag.Launch()
	env := slices.Clone(launch.Env)
	var names []string
	for _, v := range a.Env {
		name := v.GetName()
		if !slices.Contains(launch.HostVariables, name) || slices.Contains(names, name) {
			return program{}, RuleAgentEnvName, name
		}
		if !validAgentEnvValue(v.GetValue()) {
			return program{}, RuleAgentEnvValue, name
		}
		names = append(names, name)
		env = append(env, name+"="+v.GetValue())
	}
	return program{
		form:      HelperForm{Agent: a.Name, AgentArgs: args},
		env:       env,
		hostNames: names,
		checkAt:   ag.Command().Program,
	}, "", ""
}

// agentProgram checks an agent start, and logs a refusal with the rule
// and the agent or variable it refused, never a value.
func (s *Server) agentProgram(ctx context.Context, id string, a AgentStart) (program, string) {
	prog, rule, refused := checkAgent(s.cfg.Agents, a)
	if rule != "" {
		s.cfg.Log.LogAttrs(ctx, slog.LevelWarn, "agent start refused",
			slog.String("shell_id", procs.Label(id)), slog.String("agent", procs.Label(a.Name)),
			slog.String("refused", procs.Label(refused)), slog.String("rule", rule), slog.String("decision", "refuse"))
	}
	return prog, rule
}

// validAgentEnvValue reports whether v is 1 to maxAgentEnvValue bytes of
// printable ASCII.
func validAgentEnvValue(v string) bool {
	if v == "" || len(v) > maxAgentEnvValue {
		return false
	}
	for _, c := range []byte(v) {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// checkProgram checks the agent's program before the helper starts
// (S14-00-claude-in-guest, "Starting the agent"), and logs a refusal
// with the reason and the rule. The shell's form has nothing to check,
// and an agent's program is always checked, an empty path too.
func (s *Server) checkProgram(ctx context.Context, id string, p program) string {
	if p.form.Agent == "" {
		return ""
	}
	if _, err := s.cfg.ProgramCheck.Check(p.checkAt); err != nil {
		s.cfg.Log.LogAttrs(ctx, slog.LevelWarn, "agent program unsafe",
			slog.String("shell_id", procs.Label(id)), slog.String("agent", p.form.Agent), slog.String("program", p.checkAt),
			slog.String("rule", RuleAgentBinaryUnsafe), slog.String("decision", "refuse"), slog.String("error", err.Error()))
		return RuleAgentBinaryUnsafe
	}
	return ""
}
