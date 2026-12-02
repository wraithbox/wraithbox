# S06-16 - The Base Layer

**Purpose:** What the base layer holds, how the image build installs
Apple's Command Line Tools from a package the host fetched, and the
toolchain user that named images and project layers install as.

**Requirements:** FR06-native-tools (the guest's own tools),
SEC04-no-guest-secrets, SEC05-default-deny, SEC08-proj-isolation,
SEC15-no-guest-disk-mount

**Tests:** C09-guest-and-sessions, C12-install-and-downloads

Brief: B150-named-images

## Design

### What the base holds

The base layer is minimal (I150):

- macOS, installed from an Apple restore image (S06-02-image-build);
- `wb-guestd` and `wb-guestroot`;
- the Xcode Command Line Tools: `clang`, `make`, `git` and the SDK
  headers;
- the toolchain user, and its empty tool prefix ("The toolchain user");
- npm's global configuration file ("The npm configuration").

It doesn't hold third-party code. Homebrew comes from the built-in
`homebrew` recipe (S06-17-named-images), and full Xcode from a named
image's Xcode step (S06-14-xcode-image).

The base build has no guest egress at all. Its `wb-netd` is the build
VM's, which serves only DHCP, ARP and the one connection to the
guest's port 22 (S07-18-build-network). Everything the base needs from
the internet, the host fetches with `wb-download`.

### The Command Line Tools

The host fetches the package files of one Command Line Tools product
from Apple's software update catalog (S17-06-command-line-tools). They
reach the guest over the host-guest socket, never over a network.

Step 4 of the second stage (S06-02-image-build, "Provisioning stages")
installs them through the named operation `install-command-line-tools`:

1. `wb-hostd` sends the product's version, then streams each package
   file in the product's order from the descriptor it checked
   (S17-06-command-line-tools, "The check"). It reads with `pread`,
   hashes what it sends, and after the last byte sends the SHA-256 it
   computed in that check.
2. `wb-guestd` writes each one to a temporary file that only root can
   read or write. It keeps a file only when the SHA-256 of what it
   received equals the one `wb-hostd` sent, and `wb-hostd` reports that
   its own hash of the sent bytes matched too.
3. It checks every file's signature with `pkgutil --check-signature`
   ("Apple's signature" below), before it installs any of them.
4. It installs each file with `installer -pkg <file> -target /`, in
   the product's order.
5. It checks that `xcode-select -p` prints
   `/Library/Developer/CommandLineTools`, and that the installed
   receipt of `com.apple.pkg.CLTools_Executables` has a version that
   starts with the product's version and a dot.
6. It deletes the temporary files, on every path.

A file changed between the check and the send fails the build with
`clt-bytes-changed`, as S14-01-install, "The checked bytes", does for
Claude Code.

Each tool runs by its absolute path, with a fixed environment and a
deadline in code. A failure fails the build with its rule:
`clt-hash-mismatch`, `clt-signature-invalid`, `clt-install-failed` or
`clt-not-selected`. The host cuts the failure text to 1024 bytes and
escapes it, as for terminfo (S06-02-image-build, "Terminfo").

#### Apple's signature

The catalog isn't signed, so a compromised `wb-download` can report
any package. Apple's signature is what the build trusts. `wb-guestd`
accepts a package only when `pkgutil --check-signature` reports:

- the status `signed Apple Software`;
- a chain of exactly three certificates: `Software Update`, then
  `Apple Software Update Certification Authority`, then `Apple Root
  CA`;
- a root whose SHA-256 fingerprint equals the one compiled into
  `wb-guestd`.

B150-named-images, "Evidence", has the package this chain was read
from. The parser of `pkgutil`'s
output has a fuzz target. Anything else it reads is refused.

`pkgutil --check-signature` also refuses a package in which a file
differs from the checksum its signed table of contents holds, which `installer` alone
doesn't for every file (S17-06-command-line-tools, "The trust base").

An older product that Apple signed passes this check. The floor and
the rollback check of S17-06-command-line-tools, "The floor", run on
the version the catalog reported, before the download. Step 5 ties
that version to the signed package's receipt, and `state.db` records
the receipt's version.

### The toolchain user

The named operation `create-toolchain-user` creates the toolchain user
that writes the tool prefix (I144, S06-01-image-layers, "Toolchain
prefix"). It runs once in each base build, and takes no input.

- The user is `_wbtool`, with UID 440, and its own group `_wbtool`,
  with GID 440 and no other members.
- It isn't in `admin`, `wheel` or any other group.
- Its shell is `/usr/bin/false`, its password `*`, and it is hidden
  (`IsHidden`).
- Its home belongs to it, with mode 700.
- The prefix, `/opt/homebrew`, belongs to it and its group, with mode
  755, and is empty.

The operation refuses with `toolchain-user-exists`, and doesn't
create anything, when the user, the group, either ID or the prefix already
exists.

UID 440 is below 500, so macOS treats the user as a system account
and doesn't list a login for it. `_wbtool` is the name and UID that
X20-shared-homebrew measured. The operation's refusal covers a later
macOS that takes either.

#### At sealing

The sealing scan (S06-02-image-build, "Sealing") accepts `_wbtool`
only with every property above. It refuses an image where:

- `_wbtool` has a shell, a password, a secure token, or a group other
  than its own;
- a file outside the prefix, `_wbtool`'s home and its temporary
  folders belongs to `_wbtool` or its group. The temporary folders are
  its own folder in `/private/var/folders`, and files it owns in
  `/private/tmp`, as for `wbadmin` (S06-02-image-build, "Sealing");
- a file in the prefix belongs to another user, can be written by
  others, or has the set-user-ID or set-group-ID bit.

So the base, and every image built on it, has one user that may write
the prefix. That is what SEC08-proj-isolation rests on for the
toolchain: project users only read it (S06-01-image-layers, "Toolchain
prefix").

### The npm configuration

The base holds `/usr/local/etc/npmrc`, which belongs to root, has mode
644, and holds the one line `audit=false`. The session's environment
sets `NPM_CONFIG_GLOBALCONFIG` to that path.

npm reads its global configuration from `<prefix>/etc/npmrc` by
default, and `wb-guestd` points `NPM_CONFIG_PREFIX` into each project
user's home (S06-01-image-layers, "The session's `PATH`"). npm would
never read a file in the tool prefix. The session names the file
instead. The fallback, for an npm that ignores
`NPM_CONFIG_GLOBALCONFIG`, is `NPM_CONFIG_AUDIT=false` in the
session's environment in place of the file.

With audit off, `npm install` doesn't send the bulk advisory `POST`
that the `registry-publish` deny refuses (S07-11-http-policy, "package
registries"). The setting isn't a control. When a project user turns
audit back on, as `npm install --audit` does, the deny still refuses
the request (I565).

## Decisions

### No guest network in the base build

- **Why:** the base then doesn't run third-party code or reach a host.
  The host fetches what it needs through `wb-download`, which is
  confined and audited (S17-03-downloads).
- **Rejected:** network to Apple's software update servers from the
  guest, as I150 first said. It would need a policy and a proxy for
  the build VM.
- **Decided:** I150, maintainer's addition of 2026-10-07.

### `_wbtool`, UID 440

- **Why:** X20-shared-homebrew measured Homebrew under that name and
  UID. A UID below 500 keeps it out of the accounts macOS lists.
- **Rejected:** `_wbtools`, the name in I144's decision and I150's
  triage, which no measurement used.
- **Decided:** I150 (B150-named-images).

### npm's audit off, not a registry exception

- **Why:** the `registry-publish` deny refuses npm's bulk advisory
  `POST`, which `npm install` sends unless audit is off. A `POST` body
  sends guest data to the registry, and an exception would need a list
  of read-only `POST` paths for each registry.
- **Rejected:** a named read-like `POST` path for each registry, held
  in every mode (S07-11-http-policy, "package registries").
- **Cost:** `npm audit` can't run in a session.
- **Decided:** I565, maintainer's decision of 2026-11-10.

**Status:** Draft
