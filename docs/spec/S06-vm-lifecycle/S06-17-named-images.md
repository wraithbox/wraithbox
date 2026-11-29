# S06-17 - Named Images and Recipes

**Purpose:** The build of a named image from a recipe on a clone of
the sealed base. The recipe, the built-in Homebrew recipe, the VM and
network of a recipe build, what makes the result trusted, its
provenance, and which image a VM runs.

**Requirements:** FR06-native-tools, FR07-toolchain-manifest,
NFR05-two-macos-vms, SEC04-no-guest-secrets, SEC05-default-deny,
SEC09-host-policy, SEC10-audit, SEC12-least-privilege,
SEC13-bounded-resources

**Tests:** C09-guest-and-sessions, C11-host-daemons

Brief: B150-named-images

## Design

![A recipe build. wb-hostd clones the sealed base into the build bundle and starts wb-vmd-recipe, which boots it with one network device. wb-hostd sends the recipe's steps to wb-guestd over the host-guest socket, and wb-guestd runs them as the toolchain user. Their fetches go through the recipe VM's own wb-netd and wb-proxyd, under the compiled-in build policy, to Homebrew's hosts, and wb-hostd audits each one. Before sealing, wb-guestd removes the build CA and compares the image with its parent. After wb-vmd-recipe exits, wb-hostd takes the sealed image.](S06-17-named-images.svg)

### A named image

A *named image* is a clone of the sealed base, with a recipe run on it,
sealed again before any agent or project code runs (I150). Many
sessions start from the same named image. Its Claude Code layer goes
on top, as on the base (S06-01-image-layers, "Derivation").

- **Recipes only.** No image configured by hand is ever sealed. `wb
  image shell` ("Working out a recipe") never seals.
- **One level.** A named image derives from the base. A recipe may
  include other recipes, but images don't chain.
- **Rebuilds cascade.** A new base rebuilds every named image from its
  recipe, then their Claude Code layers (S06-01-image-layers, "Only
  the layer").

### The recipe

A recipe is a TOML file in the user's settings,
`<config>/images/<name>.toml`. The file name is the image's name:

```toml
# <config>/images/python-dev.toml
include = ["homebrew"]
formulae = ["python@3.13", "uv", "mise"]
xcode = false
```

- `include` names other recipes, the built-in ones included. Their
  steps run first, in the order listed, and each recipe runs once.
- `formulae` are `homebrew/core` formula names, with the name rule of
  S06-01-image-layers, "The manifest is data". They install from
  bottles only, as "The install" there says.
- `xcode` asks for the Xcode step (S06-14-xcode-image).

The keys are closed. `wb-hostd` refuses a recipe with any other key, a
name outside the rule, an include it can't find, or an include cycle,
and logs the file, the rule and the line. It bounds the file's size,
the include depth, and the number of names in code. A recipe with
`formulae` and no path to the `homebrew` recipe through its includes
is refused with `recipe-needs-homebrew`. The parser has a fuzz target.

An image's name matches `^[a-z][a-z0-9-]{0,31}$`. `base` and the names
of the built-in recipes are reserved for those, and a user recipe with
one is refused with `recipe-name-reserved`.

#### Only from user settings

An image is trusted by every session that uses it. So recipes come
only from `<config>/images/`. A repository's `.wraithbox/` never
defines one, whatever its `config_trust` (SEC09-host-policy,
S09-03-project-settings, "Closed keys"). Wraith Box has no
organization layer. Recipes an organization supplies wait for an organization
design.

### The built-in Homebrew recipe

The base has no Homebrew (S06-16-base-layer). The built-in recipe
`homebrew` adds it, compiled into `wb-hostd`, and never read from a
file. It runs these named operations of `wb-guestd`, as the toolchain
user:

1. `install-homebrew` fetches Homebrew from
   `https://github.com/Homebrew/brew` at the pinned tag into the prefix.
   It refuses a checkout whose commit isn't the pinned commit.
2. `write-formula-snapshot` writes the snapshot of Homebrew's formula
   API that keeps project layers from upgrading kegs
   (S06-01-image-layers, "A reconcile only adds").

The tag and the commit are in one place in the code, which Renovate
bumps. A bump changes the recipe's hash. The next build then rebuilds
every image that includes `homebrew`.

A plain `wb image build` builds the base, the `homebrew` image, and
the image of each recipe in `<config>/images/`. So every machine has a
package manager for FR07-toolchain-manifest (a project's declared
toolchain) without a recipe of its own. `wb image build <name>` builds
one named image, and the base first when the base is out of date.

### The recipe VM

A recipe's steps run in `wb-vmd-recipe`, the `wb-launcher` entry of
the `recipe` slot (S04-04-vm-processes). It is a maintenance VM, so it
borrows the isolated VM's slot, and one maintenance VM runs at a time
(S06-07-slot-admission, NFR05-two-macos-vms).

1. `wb-hostd` clones the sealed parent into a new, empty build bundle,
   with the identity check of S06-02-image-build, "Taking the sealed
   image". The parent is the base, or the sealed result of the
   recipe's Xcode step.
2. It starts `wb-vmd-recipe`, which boots the clone with one network
   device, and no Xcode disk.
3. At first contact, `wbadmin`'s password is rotated, as in the Claude
   Code layer build (S06-01-image-layers, "The Claude Code layer").
4. `wb-guestd` installs the recipe VM's CA ("TLS during a recipe
   build").
5. `wb-hostd` sends the resolved recipe's steps, one named operation at
   a time. A failed step fails the build.
6. `wb-guestd` removes the CA, and the image is sealed
   ("What makes a named image trusted").
7. After `wb-vmd-recipe` exits, `wb-hostd` takes the sealed image as in
   S06-02-image-build, "Taking the sealed image".

The named image is then the parent of its Claude Code layer.

### The network of a recipe build

The recipe VM has its own `wb-netd` and `wb-proxyd` path, as a session
VM has, with the VM name `recipe`. Its policy is the *build policy*,
compiled into `wb-hostd`:

- the Homebrew rules of the package registries profile
  (S07-11-http-policy, "package registries");
- reads of the git repository `github.com/Homebrew/brew`.

No user, project or repository policy applies to it, and it gets
neither approvals nor learn mode. Every other destination is refused and
logged (SEC05-default-deny). Each decision is an audit record of the build, not
of a session (SEC10-audit). Its only credential binding is the
anonymous `ghcr.io` value of S07-10-anonymous-credentials.

`wb-proxyd` accepts the recipe VM's hand-off in session mode only,
with the build policy only (S07-05-stream-hand-off). The dependency
gate doesn't check what a recipe fetches. A recipe installs
`homebrew/core` bottles, and bottles aren't gated
(S07-12-dependency-gate, "Homebrew", T08-homebrew-ungated).

### TLS during a recipe build

The sealed image contains no Wraith Box CA (S06-01-image-layers,
"Layers"). The recipe VM gets a CA of its own, as every VM does
(S09-07-ca-certificates, "Scope").

- At first contact, `wb-guestd` writes it to the trust files of
  S09-08-guest-trust, as for a session VM.
- Before sealing, the named operation `remove-trust` deletes
  `/etc/wraithbox/`, without following symbolic links. It first checks
  that the directory belongs to root, isn't a symbolic link, and holds
  only `trust/`. Otherwise it fails with `trust-remove-refused`, and
  the build fails.
- The sealing scan refuses an image that holds `/etc/wraithbox/`, or
  the build CA's certificate, in DER or PEM, in a file it reads.

The scan reads every regular file in the prefix, the toolchain user's
home and `/Users`, which the comparison doesn't cover. It also reads
every file the comparison finds added or changed elsewhere ("The
comparison" below).

The CA's key goes on the removal list when the build ends
(S09-06-ca-keys).

### What makes a named image trusted

The recipe runs as the toolchain user. `wb-guestd` runs a recipe step
only through its named operations, and none of them takes a command, a
path or a URL. The privileged operations of a recipe build are only
the rotation, the CA's install and removal, and the seal.

#### The comparison

Each seal ends with `wb-guestd` writing the *seal manifest*, a
root-owned file of mode 600. It lists every entry outside `/Users`:
its path, type, owner, group, mode, flags, change time, and a link's
target. Every seal writes one, the base's included (S06-02-image-build,
"Sealing"). `wb-hostd` keeps the manifest's SHA-256 in `state.db`: with
the image record, and for the sealed result of an Xcode step, which
isn't an image, with the build record of its named image.

Before the recipe VM is sealed, `wb-guestd` compares the image with
the parent's manifest. `wb-hostd` first checks that the manifest's
hash equals the one it kept. The seal fails with
`seal-changed-outside-toolchain`, and names the first path, on an
entry added, removed or changed outside:

- the prefix and the toolchain user's home (S06-16-base-layer);
- `/Users`;
- the temporary folders of the toolchain user, in `/private/var/folders`
  and `/private/tmp` (S06-16-base-layer, "At sealing");
- the paths macOS writes on every boot, and the paths the build's named
  privileged operations write. Both are lists in code that a build
  measures (I861). The rotation rewrites `wbadmin`'s record in
  `/private/var/db/dslocal/nodes/Default/users/`, and the CA's install
  and removal change the change time of `/private/etc`.

Then the full sealing scan runs (S06-02-image-build, "Sealing").

A local privilege escalation from the toolchain user to root in the
recipe VM defeats these checks in the guest, as it would any seal.
The recipe narrows that to `homebrew/core` bottles and Homebrew's own
code (T15-shared-toolchain).

### Provenance

`state.db` records for each named image:

- its parent image;
- the SHA-256 of the resolved recipe, in a canonical encoding with
  the includes expanded;
- the path of its build log;
- the range of its build's audit records.

`wb image list` shows the parent and the recipe hash next to each
image (S05-03-management-commands, "`wb image`").

### Working out a recipe

`wb image shell [<name>]` boots a clone of the base, or of the named
image's parent, in `wb-vmd-recipe` with the build policy. It runs
`/bin/zsh -l` as the toolchain user, with the environment of
S06-01-image-layers, "The environment". When the shell ends,
`wb-hostd` deletes the build bundle. It never seals or stores the image.
It takes the maintenance slot, as a build does.

### The image a VM runs

The work VM runs one image, which the user picks with `wb image use
work <name>`. The isolated VM does too, with `wb image use isolated
<name>`. A new VM runs the `homebrew` image.

A project may name the image it needs, in its `image` setting
(S09-03-project-settings, "Settings contents"):

- In the work VM, a session start for a project whose image isn't the
  VM's is refused with `image-mismatch`. The refusal names `--isolated`
  (NFR06-explained-refusals).
- In the isolated VM, the project's image is the VM's. When the VM
  runs another one and has no session, `wb-hostd` updates its system
  disk first (S06-03-image-updates). When it has a session, the start
  is refused with `image-mismatch`, naming that session.

The project layer still installs at session start, on top of the
image (S06-01-image-layers, "Toolchain prefix").

## Decisions

### A recipe VM of its own

- **Why:** a recipe needs a network, and the Claude Code layer's
  `wb-vmd-layer` has no network device. A slot of its own keeps that
  rule unconditional.
- **Rejected:** a network flag on `wb-vmd-layer`. It saves a
  `wb-launcher` entry and a profile, but makes the layer slot's "no
  network device" depend on a flag.
- **Decided:** pending, B150-named-images.

### The build CA installed at runtime, and removed before sealing

- **Why:** `wb-proxyd` enforces the build policy's request rules only
  on traffic it inspects: the `ghcr.io` path rule (`/v2/homebrew/core/`
  only), the `registry-token` refusal and the method limits
  (S07-11-http-policy, "package registries"). The audit then records
  each request, not only the host. The removal and the scan keep the CA
  out of the sealed image.
- **Rejected:** pass mode for the build hosts. The guest then doesn't
  hold a CA. But `wb-proxyd` would see host names only, and could
  enforce none of those rules.
- **Decided:** pending, B150-named-images.

### Formulae only

- **Why:** a recipe step that runs a command would let any code run as
  the toolchain user, and the toolchain is shared by every project in
  the VM (T15-shared-toolchain).
- **Rejected:** a command step run as the toolchain user. In return, a
  tool outside `homebrew/core` bottles can't go in an image.
- **Decided:** pending, B150-named-images.

**Status:** Draft
