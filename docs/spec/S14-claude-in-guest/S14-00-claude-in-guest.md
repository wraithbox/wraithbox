# S14 - Claude Code in the Guest

**Purpose:** How Claude Code gets into the guest image, which of the
user's Claude Code configuration goes with it, how it starts, and the
agent interface that keeps Claude Code's specifics in one place
(V1-02-claude-only).

**Requirements:** FR01-drop-in, FR13-claude-state, SEC02-no-host-fs-share, SEC03-no-host-exec, SEC04-no-guest-secrets, SEC05-default-deny, SEC07-dep-gate, SEC10-audit, SEC12-least-privilege.

**Tests:** C06-model-api, C08-git

Brief: B45-claude-in-guest

![Claude Code in the guest. wb reads an allowlist of the user's ~/.claude/, filters and scans it, and wb-hostd hands the copy to wb-guestd, which writes it as the project user. ~/.claude.json never reaches the guest. wb-download fetches a Claude Code build on the host, wb-release-check checks it for wb-hostd, and wb-guestd installs it root-owned during the image build. Claude Code reaches Anthropic only through wb-proxyd, which injects the model credential.](S14-00-claude-in-guest.svg)

## Design

### Pages

| Page | What it covers |
|---|---|
| S14-01-install | How the image build downloads, checks and installs Claude Code, and its version |
| S14-02-user-configuration | Which of the user's `~/.claude/` entries `wb` reads, and how it treats symbolic links |
| S14-03-configuration-filter | The filter, scan and caps the copy passes, and how `wb-guestd` writes it |
| S14-04-commands-and-endpoints | The permission mode, the commands that don't work in a guest, the guest instructions, and the endpoints Claude Code may reach |

### Agent interface

Claude Code is the only agent in V1. The interface is what Claude Code
needs, with no general design before a second agent exists.

Agent-specific code is in one Go package per agent,
`internal/agent/claude`. `wb`, `wb-hostd` and `wb-guestd` call it only
through the interface in `internal/agent`. An agent supplies:

- **Command.** The agent command name for `wb` (`claude`, S05-01-agent-commands), and the program `wb-guestd` starts: the install's guest path,
  `/usr/local/bin/claude`, one constant for both, so the installed path
  and the started path can't differ.
- **Install.** How the image build gets and checks the agent's build
  (S14-01-install).
- **Configuration carry-in.** Which of the user's files reach the
  guest, and the filter they pass (S14-02-user-configuration).
- **Launch.** The environment variables `wb-guestd` adds to the
  session's allowlist, and the state the agent keeps per project
  (S06-08-projects-and-sessions, "Claude Code in the guest"). For
  Claude Code the variables are `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1`
  and `DISABLE_UPDATES=1`. Launch also lists the names the host may send
  in a session start's `agent_env`: the guest variables of the
  credential bindings.
- **Guest instructions.** The managed instructions file the image
  installs, and its text (S14-04-commands-and-endpoints, "Guest
  instructions").
- **Credential bindings.** The kinds of model credential, the binding
  name of each, and the guest variable that holds each placeholder
  (S09-05-credentials, "Credential kinds"). For Claude Code the long-lived
  token is the binding `claude-oauth-token` in `CLAUDE_CODE_OAUTH_TOKEN`,
  and the API key is the binding `anthropic-api-key` in
  `ANTHROPIC_API_KEY`. The header each binding injects is with the
  binding in the built-in policy (`internal/policy/builtin`), because
  `wb-proxyd` doesn't call the agent interface.
- **Endpoint profile.** The built-in HTTP profile the agent needs. For
  Claude Code that is the model API profile (S07-11-http-policy).

### Starting the agent

`wb-guestd` starts the agent through the agent form of the session
helper, `session-helper agent <name> -- <args…>` (S06-09-session-lifecycle,
"The helper's form"). The helper looks the name up in the agent
interface, and runs the program by its absolute path, never through
`PATH`. The program gets that path as `argv[0]` and the arguments
after `--` unchanged.

Before the helper starts, `wb-guestd` refuses the start:

- with `agent-binary-unsafe`, unless `lstat` finds the program an
  executable regular file without the setuid or setgid bit. The agent
  runs as the project user and doesn't gain the owner's rights. The program and
  each directory from `/` down must be owned by root and writable by
  root alone, and none may be a symbolic link. A project or the toolchain user could otherwise swap
  it (S14-01-install, "Into the image"). The helper checks it again
  before it starts it;
- with `agent-env-name` for an `agent_env` name that Launch doesn't
  list or that comes twice, and with `agent-env-value` for a value that
  isn't 1 to 256 bytes of printable ASCII;
- with `agent-unknown` when the name isn't an agent's command name.

The agent's environment is the session's allowlist as for a shell and
the terminal variables (S16-03-around-the-stream, "Environment"), then
the Launch variables, then the checked `agent_env`
(S06-08-projects-and-sessions, "The environment").

## Decisions

### An interface shaped by Claude Code alone

The agent interface holds what Claude Code needs. It has no general
design for agents that don't exist yet.

- **Decided:** I45, row 6.

## Out of scope

- Carrying in a hook or an MCP server the user names. V1 carries none.
- Plugins, and `keybindings.json`, output styles, and status line
  scripts in `~/.claude/`.
- A project's own `.mcp.json` and `.claude/` in the repository. They
  reach the guest as part of the work, and Claude Code treats them as
  project configuration.
- Agents other than Claude Code (V1-02-claude-only).

**Status:** Draft
