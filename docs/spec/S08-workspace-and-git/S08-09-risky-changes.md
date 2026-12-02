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
| `submodule` | a new or changed gitlink. Its object ID is shown whole and escaped, never cut short |
| `link-target` | a symbolic link whose target leaves the repository or can't be resolved, changed or not (below) |
| `collision` | a path that is the same file as another path of the tree on the host (below) |
| `mode` | a file mode git doesn't write |
| `unparseable-path` | a path that git can't store in a tree: empty, not UTF-8, with a NUL byte, or with an empty, `.` or `..` component. Also a name that Windows reads as another name: one with a backslash, a colon, or a tilde before a digit, as in `GITMOD~1` |
| `unchecked` | an input over a limit, a path over a limit, and a check without the tip's tree (below) |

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
eight of the other paths and counts the rest.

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

Every input is guest bytes. The flagger bounds its time and memory
with fixed limits and fails closed at each one. The values are in
the code. A check with too many changes, tree entries, or links isn't
done at all and returns one `unchecked` flag that names the limit. A
path longer than the limit, or with more parts than the limit, is
flagged `unchecked` and left out of the rest of the check. A check
without the tip's tree is flagged `unchecked` too, because it can't
see the links and collisions of the unchanged paths. The flagger reads
each link target blob once, even when many links share it.

The summary groups flags by rule. A project that often changes its CI
or agent configuration gets many (X07-git-round-trip).

**Status:** Draft
