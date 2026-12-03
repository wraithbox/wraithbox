package shell

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// HelperArg is the first argument that makes wb-guestd's executable run
// as a session helper (S06-09-session-lifecycle, "The helper's form").
// cmd/wb-guestd checks it before any other start-up code, and passes the
// arguments after it to HelperMain.
const HelperArg = "session-helper"

// The words of the helper's forms, after HelperArg:
//
//	shell
//	agent <name> -- <args…>
const (
	formShell = "shell"
	formAgent = "agent"
	formEnd   = "--"
)

// maxAgentName bounds the agent name of the agent form.
const maxAgentName = 32

// HelperForm is what a session helper runs: a login shell, which is the
// zero value and the form of `wb shell`, or the agent named Agent with
// AgentArgs (S06-09-session-lifecycle, "The helper's form").
type HelperForm struct {
	// Agent is the agent's command name, "" for the shell.
	Agent string
	// AgentArgs are the agent's arguments, which go to its program
	// unchanged.
	AgentArgs []string
}

// Argv returns the helper's arguments after HelperArg for f.
func (f HelperForm) Argv() []string {
	if f.Agent == "" {
		return []string{formShell}
	}
	return append([]string{formAgent, f.Agent, formEnd}, f.AgentArgs...)
}

// errHelperForm is the error of every argument list ParseHelperArgs
// refuses.
var errHelperForm = errors.New("session helper: arguments out of form")

// ParseHelperArgs parses the helper's arguments after HelperArg. It
// takes exactly the two forms Argv returns: shell, or agent, a name of
// 1 to 32 lowercase letters, digits and hyphens, --, and the agent's
// arguments, none with a NUL byte. Anything else is an error, so a
// helper that wb-guestd started wrong runs nothing.
func ParseHelperArgs(args []string) (HelperForm, error) {
	if len(args) == 0 {
		return HelperForm{}, errHelperForm
	}
	switch args[0] {
	case formShell:
		if len(args) != 1 {
			return HelperForm{}, fmt.Errorf("%w: shell takes no arguments", errHelperForm)
		}
		return HelperForm{}, nil
	case formAgent:
		return parseAgentForm(args[1:])
	}
	return HelperForm{}, fmt.Errorf("%w: unknown form", errHelperForm)
}

// parseAgentForm parses the agent form's arguments after agent.
func parseAgentForm(args []string) (HelperForm, error) {
	if len(args) < 2 || args[1] != formEnd {
		return HelperForm{}, fmt.Errorf("%w: agent needs a name and --", errHelperForm)
	}
	if !validAgentName(args[0]) {
		return HelperForm{}, fmt.Errorf("%w: agent name", errHelperForm)
	}
	rest := args[2:]
	if slices.ContainsFunc(rest, func(a string) bool { return strings.ContainsRune(a, 0) }) {
		return HelperForm{}, fmt.Errorf("%w: a NUL byte in an argument", errHelperForm)
	}
	return HelperForm{Agent: args[0], AgentArgs: slices.Clone(rest)}, nil
}

// validAgentName reports whether name is 1 to maxAgentName lowercase
// ASCII letters, digits and hyphens, starting with a letter.
func validAgentName(name string) bool {
	if name == "" || len(name) > maxAgentName || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for _, c := range []byte(name) {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
