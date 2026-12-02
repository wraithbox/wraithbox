# S08-09 - Flagging Risky Changes

**Purpose:** The changed paths that `wb diff` and the session summary flag,
because the host or CI may run them (SEC03-no-host-exec).

## Design

### What is flagged

`wb diff` and the end-of-session summary flag changed paths that the
host or CI may execute or that change how git behaves. Each flag names
its rule (NFR06-explained-refusals). A flag informs the user, and no
land waits on one. The flagger is `internal/riskpath`, and I697 adds it to `wb diff`.

A name with a slash matches the last components of a path at any
depth, a directory matches itself and every path below it at any
depth, and `*` matches within one name.

| Rule | Named files and directories |
|---|---|
| `hooks` | `.husky/`, `.githooks/`, `.git-hooks/`, `.hooks/`, `.lefthook/`, `lefthook.yml`, `lefthook.yaml`, `.lefthook.yml`, `.lefthook.yaml`, `lefthook-local.yml`, `.pre-commit-config.yaml`, `.pre-commit-hooks.yaml`, `.overcommit.yml` |
| `shell-env` | `.envrc`, `.env`, `.env.*`, `.profile`, `.bashrc`, `.bash_profile`, `.zshrc`, `.zshenv`, `.zprofile`, `flake.nix`, `shell.nix` |
| `build-entry` | `Makefile`, `GNUmakefile`, `*.mk`, `Justfile`, `.justfile`, `Taskfile.yml`, `Taskfile.yaml`, `Rakefile`, `Gemfile`, `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts`, `CMakeLists.txt`, `meson.build`, `setup.py`, `setup.cfg`, `pyproject.toml`, `noxfile.py`, `tox.ini`, `conftest.py`, `build.rs`, `Package.swift`, `Cargo.toml`, `BUILD`, `BUILD.bazel`, `WORKSPACE`, `MODULE.bazel`, `.bazelrc`, `Dockerfile`, `docker-compose.yml`, `docker-compose.yaml`, `compose.yml`, `compose.yaml`, `Vagrantfile`, `Brewfile`, `go.work`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, `.pnpmfile.cjs`, `bunfig.toml`, `.cargo/config`, `.cargo/config.toml` |
| `toolchain` | `.tool-versions`, `mise.toml`, `.mise.toml`, `mise.local.toml`, `.mise.local.toml`, `mise.*.toml`, `.mise.*.toml`, `.mise/`, `.config/mise/`, `.config/mise.toml`, `.nvmrc`, `.node-version`, `.python-version`, `.ruby-version`, `.go-version`, `rust-toolchain`, `rust-toolchain.toml`, `.sdkmanrc`, `.bun-version`, `mise/config.toml`, and the `go` and `toolchain` lines of `go.mod` |
| `package-scripts` | the `scripts` and `bin` of `package.json` |
| `agent-config` | `.vscode/`, `.idea/`, `.claude/`, `.cursor/`, `.devcontainer/`, `.zed/`, `.gemini/`, `.codex/`, `AGENTS.md`, `CLAUDE.md`, `CLAUDE.local.md`, `GEMINI.md`, `.mcp.json`, `.cursorrules`, `copilot-instructions.md`, `.devcontainer.json`, `.dir-locals.el`, `.nvim.lua`, `.exrc` |
| `wraithbox-config` | `.wraithbox/`, Wraith Box's own repository configuration (S09-policy-credentials-audit) |
| `ci` | `.github/workflows/`, `.github/actions/`, `.circleci/`, `.buildkite/`, `.gitlab/`, `.azure-pipelines/`, `.woodpecker/`, `.forgejo/`, `.gitea/`, `.gitlab-ci.yml`, `Jenkinsfile`, `azure-pipelines.yml`, `.travis.yml`, `codefresh.yml`, `bitbucket-pipelines.yml`, `cloudbuild.yaml`, `action.yml`, `action.yaml`, `.github/dependabot.yml`, `CODEOWNERS` |
| `git-behavior` | `.gitattributes`, `.gitmodules` (so submodule URL changes), `.lfsconfig`, and `.git/` and `git~1/` should one arrive |
| `lockfile` | `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`, `pnpm-lock.yaml`, `bun.lock`, `bun.lockb`, `go.sum`, `go.work.sum`, `Cargo.lock`, `Gemfile.lock`, `poetry.lock`, `uv.lock`, `Pipfile.lock`, `Package.resolved`, `composer.lock`, `mise.lock`, `flake.lock`, `pubspec.lock`, `mix.lock` |

These rules come from the git file modes, the link targets, and the
tree:

| Rule | What it flags |
|---|---|
| `executable` | a new executable, and an executable bit set or cleared |
| `submodule` | a new or changed gitlink. Its object ID is shown whole and escaped. Only the cap on a detail cuts one (below), and that cap is longer than any git object ID |
| `link-target` | a symbolic link whose target leaves the repository or can't be resolved, changed or not (below) |
| `collision` | a path that is the same file as another path of the tree on the host (below) |
| `mode` | a file mode git doesn't write |
| `unparseable-path` | a path that git can't store in a tree: empty, not UTF-8, with a NUL byte, or with an empty, `.` or `..` component. Also a name that Windows reads as another name: one with a backslash, a colon, or a tilde before a digit, as in `GITMOD~1` |
| `unchecked` | a part of the check that a limit or a budget dropped, a path over a limit, and a check without the tip's tree (below) |

### How paths are matched

Paths are guest bytes. No rule trusts their form. The flagger
compares a path in a form at least as broad as the name comparison of
APFS, HFS+ and NTFS, so a name that the host opens as a flagged file
gets that file's rule. `MAKEFILE` and `.Github/workflows/x.yml` are
flagged as `Makefile` and `.github/workflows/x.yml`. The form:

- is fully case folded, as APFS compares names, so `Makeﬁle` with the
  ligature `ﬁ` is `Makefile` and `ß` is `ss`;
- is NFC after case folding, so the NFC and NFD forms of a name match;
- drops the code points HFS+ ignores in names, as git does;
- drops trailing dots and spaces of each name, as Windows does;
- replaces invalid UTF-8 with U+FFFD, so the rest of the path still
  matches.

The form doesn't map the names NTFS reads as other names, such as the
8.3 short name `GITMOD~1` or the stream `Makefile::$DATA`. Those are
flagged `unparseable-path` instead.

A path the flagger can't parse is flagged `unparseable-path` and still
matched against the other rules. The flagger fails closed. It
flags a link target or file it can't read, and never takes one as
harmless.

### Symbolic links

The flagger takes the tree's links into account. With `.claude` a link
to `cfg/`:

- the link itself is flagged, by the rule of the directory at its name;
- a change below its target, `cfg/settings.json`, is flagged by the
  same rule, whether the link changed or not, and through a chain of
  links;
- a changed link whose target matches a rule is flagged by that rule,
  and so is a changed link to `package.json` or `go.mod`;
- a changed link at `package.json` or `go.mod` gets the manifest's
  rule, and a file that a link makes visible at one of those names has
  its content read as that manifest;
- a changed link at the first part of a name of two parts, such as
  `.github`, `.cargo`, `.config` or `mise`, gets that name's rule,
  because its target supplies the rest of the name.

A link's target is resolved by its text. A target that is absolute,
names a Windows drive or separator, climbs out of the repository with
`..`, or uses `..` after a name (that name may itself be a link that
leads elsewhere) gets `link-target`. So does a link reached on the way
to such a target, and a loop of links. A link of the tree whose
target can't be resolved, or can't be read, gets `link-target` even
when it didn't change, because a change below its target would be
visible at its name unseen.

### Collisions

Paths of one tree that compare equal in the form above are one file
on APFS and NTFS. A changed path, or one of its directories,
that collides with another path of the tree is flagged `collision`,
once, at the first part that collides. The detail names at most
eight of the other spellings of that part and counts the rest. It
doesn't repeat the directory they are in.

### What can't arrive

Git itself never transfers `.git/hooks` or repository configuration, so
those cannot arrive this way. The object checks on push refuse a tree
that tries (`.git`, `.GIT`, `git~1`). They also refuse a symlinked
`.gitmodules` or `.gitattributes`.

### How the flagger reads a change

The flagger takes executables, links, and submodules from the git file
mode. Its input is the list of changes, each with its path, its old and
new mode, and its old and new object ID, the paths of the tip's tree, and a reader
of blob content with a size cap. It reads the content where the path
alone doesn't say enough:

- link targets;
- `package.json` `scripts` and `bin`, by their exact keys, naming the
  changed keys only;
- the `go` and `toolchain` lines of `go.mod`.

A blob over its cap, unreadable, or not in the expected form is flagged
as changed. The flagger returns paths and details as the guest wrote
them, and the caller escapes them with its terminal filter.

### Limits

Every input is guest bytes. The flagger bounds its time, its memory,
and its output by construction (SEC13-bounded-resources). It counts its
work in steps. A step is one byte hashed, compared, copied or read, and
work that isn't a byte has a fixed cost in steps. One check has three
parts, and each part has its own bound. The values are constants of
`internal/riskpath`.

**Each change on its own.** The flagger checks every change by its
path and its modes alone, without the tree, the links, or a blob. It
does so whatever limit the rest of the input is over. It costs at most
8 steps for each byte of the changed paths and 66 for each change, plus
the folding of the path parts outside ASCII. Folding costs 64 steps a
byte and has a budget of 2^28 steps. A check over that budget folds
nothing: each change whose path has a byte outside ASCII is flagged
`unchecked` in place of its name rules, and the paths in ASCII are
matched as in any check.

**The tree and its links.** Links, the names they make a change visible
at, and collisions have a budget of 2^29 steps and these count limits:
100,000 changes, 1,000,000 tree entries, and 10,000 links. A link that
is both a change and a tree entry counts once. Over a count limit, the
fold budget, or the step budget, this part is dropped as a whole. The
check then returns one `unchecked` flag with no path that names the
limit, and flags each changed link `link-target`, since nothing looked
at its target. The flags of the first part stay, so a changed
`Makefile` is flagged in an input of any size.

Within this part:

- a changed path longer than 4,096 bytes or with more than 128 parts is
  flagged `unchecked`, keeps the flags of the first part, and is left
  out of this one;
- a link of the tree over one of those two limits is flagged
  `unchecked` and not followed;
- any other path of the tree doesn't need a limit and isn't flagged.
  The flagger reads it up to its first part that the changed paths
  don't share;
- a path that following links would build obeys the same two limits.
  The flagger doesn't build a longer one, and flags the change or the
  link `link-target`;
- a change is matched at 64 paths through links at most, and one with
  more is flagged `link-target`;
- links with the same name in the matching form, the same target and
  the same problem are followed as one, so they cost one link;
- each link target blob is read once, even when many links share it.

**Manifests.** Each distinct pair of old and new `package.json` or
`go.mod` blobs is read and compared once, even when many changes share
it. The reads have a budget of 64 MiB, which they overrun by less than
two blobs of the 1 MiB cap. Over it, no comparison is kept: every
manifest is flagged by its rule as not compared, and one `unchecked`
flag says why.

**Output.** A change gets at most three flags for each rule and 16
more, a link of the tree gets at most one, and at most four flags have
no path. A flag's detail is at most 256 bytes. The flagger cuts a longer
one at a code point and ends it with the number of bytes left out, and
it ends a list with the number of names left out. Caps shorten details
and never remove a flag.

The steps of a part are the same for any order of the input, so
running out of a budget doesn't depend on the order either. The sort of
the flags is outside the steps, and the number of flags bounds its
cost.

A check without the tip's tree is flagged `unchecked` too, because it
can't see the links and collisions of the unchanged paths.

The package's tests hold a check to these bounds by counting steps,
flags, and detail bytes, never time. One test covers each kind of input
that a review of PR966 used against the flagger. A fuzz property checks
the bounds with the limits of a check and with small ones.

The summary groups flags by rule. A project that often changes its CI
or agent configuration gets many (X07-git-round-trip).

**Status:** Draft
