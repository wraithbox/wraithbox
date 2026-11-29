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
- the toolchain user, and its empty tool prefix ("The toolchain user").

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

1. `wb-hostd` streams each package file in the product's order, as
   "The checked bytes" in S14-01-install streams Claude Code. It sends
   the product's version first.
2. `wb-guestd` writes each one to a temporary file that only root can
   read or write. It keeps a file only when both SHA-256 checks of
   S14-01-install pass.
3. It checks every file's signature with `pkgutil --check-signature`
   ("Apple's signature" below), before it installs any of them.
4. It installs each file with `installer -pkg <file> -target /`, in
   the product's order.
5. It checks that `xcode-select -p` prints
   `/Library/Developer/CommandLineTools`, and that the installed
   receipt of `com.apple.pkg.CLTools_Executables` has a version that
   starts with the product's version and a dot.
6. It deletes the temporary files, on every path.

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

This chain was read from a package of Command Line Tools 27.2 on
2026-11-29 (B150-named-images, "Evidence"). The parser of `pkgutil`'s
output has a fuzz target. Anything else it reads is refused.

An older product that Apple signed passes this check. The floor and
the rollback check of S17-06-command-line-tools, "The floor", read
the version from the receipt that step 5 checks, which comes from the
signed package.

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
and doesn't list a login for it. `_wbtool`, the name and UID that
X20-shared-homebrew measured, was free on a macOS 27.2 host. The
nearest system account was `_oahd`, at 441.

#### At sealing

The sealing scan (S06-02-image-build, "Sealing") accepts `_wbtool`
only with every property above. It refuses an image where:

- `_wbtool` has a shell, a password, a secure token, or a group other
  than its own;
- a file outside the prefix and `_wbtool`'s home belongs to `_wbtool`
  or its group;
- a file in the prefix belongs to another user, can be written by
  others, or has the set-user-ID or set-group-ID bit.

So the base, and every image built on it, has one user that may write
the prefix. That is what SEC08-proj-isolation rests on for the
toolchain: project users only read it (S06-01-image-layers, "Toolchain
prefix").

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
- **Decided:** I150, this change. The maintainer left the pick to it
  (I150, 2026-11-10).

**Status:** Draft
