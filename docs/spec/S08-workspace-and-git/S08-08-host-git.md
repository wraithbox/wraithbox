# S08-08 - Host Git

**Purpose:** Which git binary runs on the host, the oldest version
Wraith Box accepts, and where that is checked. Also the settings that
every git run on the host uses: the object checks, the hooks directory,
`wb`'s git environment, and what git tells the guest.

## Design

Git on the host parses data the guest built (SEC03-no-host-exec):

- `receive-pack` and `index-pack` parse each push into `landing.git`;
- `wb land` fetches the same objects into the user's repository.

Wraith Box doesn't ship git. It requires a minimum version of the
host's git instead.

### Which git

`wb` and `wb-hostd` resolve the git binary the same way, and never from
`PATH`:

1. the `git` setting in `<config>/config.toml`, when it is set;
2. otherwise the platform's fixed default: `/usr/bin/git` on macOS and
   Linux, and `C:\Program Files\Git\cmd\git.exe` on Windows.

A `git` setting that isn't an absolute path is refused.

On macOS without the Command Line Tools, `/usr/bin/git` is a stub that
doesn't run git. The version check then fails there, and its message
says to install the Command Line Tools or set `git`.

`wb` never runs a binary that `wb-hostd` names. It resolves its own,
compares it with the path `wb-hostd` reports, and refuses on a
mismatch. So a compromised `wb-hostd` can't make `wb` run a program it
wrote (SEC12-least-privilege).

### Minimum version

The minimum is git 2.54.0, as a constant in `wb` and `wb-hostd`. That
is the oldest version the git spikes ran: Apple git 2.54.0 in
X07-git-round-trip and X28-git-alloc-limit.

A git security release that fixes code the round trip runs raises the
minimum, by a change to this spec. That code is `upload-pack`, `fetch`,
`receive-pack` and `index-pack`.

### Where it is checked

- `wb-hostd` checks its git before it confines itself
  (S04-architecture). It refuses every push and every session start
  when the check fails.
- `wb` checks its own resolved git in `wb setup`, at each session
  start, and before each `wb land`. Every other command that resolves
  a project from a directory, the `wb project` commands among them,
  checks it too, since it runs git in that directory.
- `wb` refuses a command that resolves a project from a directory when
  `wb-hostd` reports a failed check of its own git, or another git
  binary than `wb`'s. `wb-hostd` refuses only the session start
  itself. The stricter side in `wb` keeps one git for both processes.

Each check runs the absolute path as `git version`. It reads `git
version <major>.<minor>.<patch>` from the start of the output. After
the patch number it accepts only:

- the end of the line;
- a space and a comment, such as `(Apple Git-157)`;
- `.windows.<n>`.

Anything else counts as output it can't read, a release candidate such
as `2.54.0.rc1` included.

The check refuses on output it can't read, a failed run, or a version
below the minimum. The message names the binary, its version, and the
minimum (NFR06-explained-refusals). The decision goes to the audit log
with the rule.

Raising the oldest accepted version also reviews the list of object
checks below against the new version's `fsck.h`.

### Kept on top

These stay, whatever the version:

- the settings of `receive-pack`: every object check an error, the
  size limit, and `GIT_ALLOC_LIMIT` (S08-03-pushes);
- the pack scanner (S08-04-push-checks).

### Object checks

`receive-pack` (S08-03-pushes) and the fetch of `wb land` and `wb diff`
(S08-06-landing-on-the-host) set each object check to an error by
name: `receive.fsck.<msg-id>=error`, or `fetch.fsck.<msg-id>=error`.

- The list holds every message ID that `fsck.h` of the oldest accepted
  git version reports for an object: a commit, tree, tag or blob, with
  the `.gitmodules` and `.gitattributes` checks. It leaves out the IDs
  that only `git refs verify` reports, such as `badRefContent` and
  `packedRefUnsorted`.
- `receive.fsckObjects` alone makes a warning an error, but leaves the
  checks that git only reports as info off, such as `badFilemode` and
  `gitmodulesParse` (X07-git-round-trip). Naming each check doesn't
  depend on that rule, or on the level a later git gives a check.
- The list is one constant in the Go code that `wb-hostd` and `wb`
  share. Git only warns about a `receive.fsck.<msg-id>` it doesn't
  know, on standard error, and runs without that check. So a
  misspelled ID would drop a check. A unit test pins the
  list against `fsck.h` of git 2.54.0 (C08-git).

`extraHeaderEntry` stays off, at git's default `IGNORE`. It reports a
header after `tagger` in a tag object. Git's object format allows
headers git doesn't know. `fsck.h` lists the check as ignored unless a
caller raises it, and `fsck.c` notes that such a line can be a custom
header. Only `git mktag` raises it. No git
command that the round trip runs reads such a header. An error would
refuse a tag that another tool wrote, for no check gained.

### Hooks

No git run of this spec runs a hook from a repository. Each one sets
`core.hooksPath` to the absolute path of a directory in the read-only
installed bundle:

- `receive-pack` uses the hooks directory that holds only the
  pre-receive check (S08-03-pushes, S08-04-push-checks);
- every other git run uses the empty hooks directory, which doesn't
  hold a file. That covers `upload-pack`, the landing maintenance, and
  every git run of `wb` in this spec (S08-02-export-repository,
  S08-06-landing-on-the-host).

`/dev/null` isn't used. On Windows that path doesn't exist
(S12-platforms).

`wb-hostd` checks at start, with `lstat`, that the empty hooks
directory is a directory and not a symbolic link, and that it doesn't
hold an entry, as it checks the other one (S08-04-push-checks). `wb`
makes the same checks before each git run. A failed check refuses
the push or the command, with the rule.

### Environment of `wb`'s git runs

`wb` runs git as the user, outside any profile. Its runs for the export
update (S08-02-export-repository), `wb land` and `wb diff`
(S08-06-landing-on-the-host) use the environment of S05-04-naming,
"Resolving the key". That is `HOME` from the user database,
`XDG_CONFIG_HOME` from the login environment, `TMPDIR` and `LC_ALL=C`.
Each page adds the variables its run needs, such as
`GIT_NO_LAZY_FETCH=1`. No `GIT_*` variable from the user's shell or a
`.envrc` reaches git (SEC03-no-host-exec). So a `HOME` or `GIT_CONFIG_*` set there can't
point git at a configuration in a hostile checkout, whose
`uploadpack.packObjectsHook` would run during a fetch.

These runs also set `core.fsmonitor=false`, `maintenance.auto=false`
and `gc.auto=0`.

### What git tells the guest

`upload-pack` and `receive-pack` advertise an `agent=` capability. By
default git sends `git/<version>-<OS name>`, such as `git/2.54.0-Darwin`.
That tells the guest the host's git version, and so which of git's
known bugs the host has.

`wb-git` sets `GIT_USER_AGENT` to a fixed string in their environment.
The advertisement then doesn't hold the version, and git leaves the OS
name off when that variable is set. `transfer.advertiseSID=false` is on
their command line, so they don't advertise a session ID of git's own.

## Decisions

### Require a minimum git, don't ship one

- **Why:** git is GPL-2.0, and S10-tech-stack allows only permissive
  licenses.
- **Decided:** B41-git-data-scope, item 4.

### Override the `agent=` advertisement

`wb-git` advertises a fixed agent string, not git's version.

- **Why:** the version tells a guest which git bugs to aim at on the
  host. Git's client only prints the server's agent string in verbose
  output (`fetch-pack.c`), so nothing depends on it. This is the
  strict option of I72, which left the choice open.

### `git receive-pack` in V1

A receive side written in Go, in place of `git receive-pack`, is an
option for a later version, not V1.

**Status:** Draft
