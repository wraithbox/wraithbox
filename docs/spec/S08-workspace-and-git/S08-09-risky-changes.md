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
| `build-entry` | `Makefile`, `GNUmakefile`, `*.mk`, `Justfile`, `.justfile`, `Taskfile.yml`, `Taskfile.yaml`, `Rakefile`, `Gemfile`, `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts`, `CMakeLists.txt`, `meson.build`, `setup.py`, `setup.cfg`, `pyproject.toml`, `noxfile.py`, `tox.ini`, `conftest.py`, `build.rs`, `Package.swift`, `Cargo.toml`, `BUILD`, `BUILD.bazel`, `WORKSPACE`, `MODULE.bazel`, `.bazelrc`, `Dockerfile`, `docker-compose.yml`, `docker-compose.yaml`, `compose.yml`, `compose.yaml`, `Vagrantfile`, `Brewfile`, `go.work`, `.npmrc`, `.yarnrc`, `.yarnrc.yml`, `.pnpmfile.cjs`, `bunfig.toml`, `.cargo/config`, `.cargo/config.toml`, `binding.gyp` |
| `toolchain` | `.tool-versions`, `mise.toml`, `.mise.toml`, `mise.local.toml`, `.mise.local.toml`, `mise.*.toml`, `.mise.*.toml`, `.mise/`, `.config/mise/`, `.config/mise.toml`, `.nvmrc`, `.node-version`, `.python-version`, `.ruby-version`, `.go-version`, `rust-toolchain`, `rust-toolchain.toml`, `.sdkmanrc`, `.bun-version`, `mise/config.toml`, and the `go` and `toolchain` lines of `go.mod` |
| `package-scripts` | the `scripts`, `bin` and `packageManager` of `package.json` |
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
| `link` | a symbolic link added, deleted or given another target, and a path that a link replaces or that replaces a link, whatever the target (below) |
| `link-target` | a symbolic link whose target leaves the repository or can't be resolved, changed or not (below) |
| `collision` | a path that is the same file as another path of the tree on the host (below) |
| `mode` | a file mode git doesn't write |
| `unparseable-path` | a path that git can't store in a tree: empty, not UTF-8, with a NUL byte, or with an empty, `.` or `..` component. Also a name that Windows reads as another name: one with a backslash, a colon, or a tilde before a digit, as in `GITMOD~1`. Also a name longer than any host opens (below) |
| `unchecked` | the links or the collisions when a limit or a budget dropped them, a path over a limit, and a check without the tip's tree (below) |

### How the list changes

A flag the user sees in most sessions stops being read, and then it
protects nobody. So each name or field on the list weighs how likely a
guest is to use it against how often it flags ordinary work:

- A name or field joins the list when the host or CI runs it, or a
  tool fetches and runs what it names, and a guest could plausibly use
  it to run code on the host. A finding from a review is a candidate,
  and someone states the attack before the name is added.
- Noise is the share of ordinary sessions a rule flags, measured over
  real repositories as X07-git-round-trip did. A name for a tool a
  project doesn't use never matches there, so the length of the list
  isn't the measure.
- Some rules would match common edits, such as a dependency bump or
  an edit to an existing script. Adding or widening one of those
  needs an estimate of its flag rate on real history first.
- A rule that flags often for a lower risk, such as `lockfile`, stays
  on the list. Its flags are grouped under the rule in the summary,
  not dropped.

Candidates waiting on that estimate are listed in I1051.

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
  because its target supplies the rest of the name;
- a link that the target of another link passes through is flagged by
  the rules of that other link's name when the guest adds it, deletes
  it, or gives it another target. With `.claude` a link to `x/cfg`, a new target for the
  link `x` is flagged `agent-config`.

Every added, deleted or retargeted link gets a `link` flag, whatever
its target, and so does a path that a link replaces or that replaces a
link. The files below its old and its new target show at its name,
and a change of the link changes what each of them shows. When the link `tools`
is retargeted from `v1` to `v2`, `tools/Makefile` shows `v2/Makefile`,
and `tools` is flagged `link`.

The flag names the link, not the files
below it: the flagger doesn't look below the target of a changed link
for the names of rules. Links are rare in most repositories. The flag
adds little noise there ("How the list changes", I989). The flags
above stay as well, so `.claude` retargeted is flagged `link` and
`agent-config`.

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
- `package.json` `scripts`, `bin` and `packageManager`, by their exact
  keys, naming the changed keys only. corepack fetches and runs the
  package manager that `packageManager` names, as the go command does
  a `toolchain` line;
- the `go` and `toolchain` lines of `go.mod`.

A blob over its cap, unreadable, or not in the expected form is flagged
as changed. The flagger returns paths and details as the guest wrote
them, and the caller escapes them with its terminal filter.

### Limits

Every input is guest bytes. The flagger bounds its work, its memory,
and its output by construction (SEC13-bounded-resources). It counts
work in steps. A step is one byte folded, hashed, compared, copied or
read, and work that isn't a byte has a fixed cost in steps. Each limit
is a constant of `internal/riskpath`, and the code has the values.

A limit may cost the guest's own files their checks. It never costs
another file its flag. So a limit takes work away in a fixed order, and
each line below has a test with the inputs that the reviews of PR966
used against it.

#### What no limit takes away

The flagger checks every change by its
path and its modes alone: the problems of its path, the mode rules
(`link` among them), the name rules, and the manifest rule at its own
name. This has no budget
and needs none. It reads each byte of the changed paths a fixed number
of times, so its cost is linear in the size of the changes. The caller
caps the size of the changes it reads into a check, as part of I697.

Matching a name against the rules doesn't fold it. Every name of a
rule is ASCII, so one pass over a name decides whether it folds to
ASCII, and gives that form when it does. A fuzz property holds this
match to the result that the fully folded path gives.

A name longer than `MaxName` UTF-16 units can't be opened on any host.
The flagger never folds one. A changed path with such a name is
flagged `unparseable-path`. The unchanged paths with one that the
collision check comes across are counted in one `unchecked` flag.

#### Links

Following links has the budget `MaxLinkSteps` and the count limit
`MaxLinks`. A link that is both a change and a tree entry counts once.
Only the links spend this budget, and a changed path where a link leads
to it. A tree entry that isn't a link spends none of it. Neither does a
change that the links don't lead to.

Over the budget or the count limit, the flagger follows none of the
links. The check then returns one `unchecked` flag with no path that
names the limit, and:

- each changed link is flagged `link-target`, since nothing looked at
  its target;
- each link of the tree at a name of a rule, at the first part of such
  a name, or at the name of a manifest is flagged by that rule as not
  followed. A change below its target wasn't matched there.

Within the limits:

- a changed path longer than `MaxPath` bytes or with more than
  `MaxDepth` parts is flagged `unchecked`, keeps the flags of its own
  path and modes, and is left out of the links and the collisions;
- a link of the tree over one of those limits, or with a name over
  `MaxName`, is flagged `unchecked` and by the rules of its own name,
  and isn't followed;
- a path that following links would build obeys the same limits. The
  flagger doesn't build a longer one, and flags the change or the link
  `link-target`;
- a change is matched at a capped number of paths through links. One
  that is visible at more is flagged `link-target`, and also by each
  rule that a link of the tree is at a name of, so links that sort
  first can't take a rule away;
- links with the same name in the matching form, the same target and
  the same problem are followed as one, so they cost one link;
- each link target blob is read once, even when many links share it.

#### Collisions

Collisions are checked after the links. They have the budget
`MaxCollisionSteps` and the count limits `MaxChanges` and `MaxTree`.
Over one of them, the collisions aren't checked, and one `unchecked`
flag with no path names the limit. Every other flag stays.
The flagger folds a name once in a check, and an unchanged path only up
to its first part that the changed paths don't share. A large tree of
unchanged files is checked in full.

#### Manifests and output

Each distinct pair of old and new `package.json` or
`go.mod` blobs is read and compared once, even when many changes share
it. One read of a `package.json` gives its `scripts`, `bin` and
`packageManager`. A deleted manifest is compared with no content. The reads have the
budget `MaxManifestSteps`, which they overrun by less than two blobs of
the size cap `MaxManifest` and two reads. Over it, no comparison is
kept: every manifest is flagged by its rule as not compared, and one
`unchecked` flag says why.

The number of flags is at most a fixed number for each change and each
link of the tree, plus a fixed number for the check. A flag's detail
is at most `MaxDetail` bytes. The flagger cuts a longer one at a code
point and ends it with the number of bytes left out, and it ends a list
with the number of names left out.

In the links and the collisions, each step is paid for before the work
it counts, and both stop within their budget. The tests count the bytes
that were folded, and the nodes and links that the walk below a changed
link looked at, against the steps paid for them. Every spelling of a
name costs the same steps, the first one too. The result is the same
for any order of the input, also when a budget runs out.

A check without the tip's tree is flagged `unchecked` too, because it
can't see the links and collisions of the unchanged paths.

The package's tests hold a check to these bounds by counting steps,
flags, and detail bytes, never time. A fuzz property checks the bounds
with the limits of a check and with small ones.

Another fuzz property compares the result with a slow model. The model
resolves the links of the tree before and after the changes as a
case-insensitive host does. A path that a rule names and that shows
another file after the changes must have a flag of that rule. Where
the rule names what the path resolves to below the first link that
the path passes through, the `link` flag of a changed link that it
passes through counts for that rule.

The summary groups flags by rule. A project that often changes its CI
or agent configuration gets many (X07-git-round-trip).

**Status:** Draft
