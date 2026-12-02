# S17-06 - Command Line Tools

**Purpose:** The steps by which `wb-download` and `wb-hostd` fetch and
check Apple's Command Line Tools for the base layer
(S06-16-base-layer).

**Requirements:** SEC10-audit (every egress decision recorded),
SEC13-bounded-resources (what the host spends is capped),
NFR06-explained-refusals (each refusal names its rule and the fix)

**Tests:** C12-install-and-downloads

Brief: B150-named-images

## Design

Each step runs under the rules of S17-03-downloads, from the entry
`wb-download-clt`. The guest gets the packages over the host-guest
socket and has no network for them (S06-16-base-layer, "No guest
network in the base build").

A build runs the entry twice: a catalog run that picks the product,
then a package run that fetches its packages.

### The catalog run

1. `wb-hostd` sends the macOS version of the restore image the build
   installed.
2. `wb-download` fetches Apple's software update catalog for that
   major version from `swscan.apple.com`. The catalog path of each
   major version is compiled in. A version with no path fails with `download-clt-catalog-unknown`.
3. The catalog is a gzip-compressed XML property list. `wb-download`
   reads at most 2 MiB compressed and 16 MiB decompressed.
4. The candidates are the products that list a package named
   `CLTools_Executables.pkg`, newest `PostDate` first, at most 8.
5. For each candidate in turn, it fetches the English distribution
   file from `swdist.apple.com`, at most 1 MiB, and takes the first
   that fits the guest:
   - its `os-version` range holds the guest's macOS version;
   - its `hostArchitectures` holds `arm64`;
   - it has one choice, whose package references each name a package
     the catalog lists for the product.
6. It reports the product ID, the version from the distribution file's
   `SU_VERS`, and for each package in the choice's order its name, URL,
   size and digest.

A catalog or distribution file that can't be parsed, or lacks those
keys, fails with `download-catalog-invalid`. A catalog without a
candidate that fits fails with `download-no-clt`. The catalog and the distribution file
parsers each have a fuzz target.

### The floor

Before the package run, `wb-hostd` checks the version the catalog run
reported, from the distribution file's `SU_VERS`:

- It refuses a version below the minimum compiled into Wraith Box with
  `clt-below-minimum`.
- It refuses a version older than the one `state.db` records for the
  last base a build sealed with `clt-rollback`, unless the user passed
  `wb image build --allow-older-macos`, as for the restore image
  (S17-04-restore-and-release, "The floor").

The flag accepts older tools as well as an older restore image. The
text of each refusal it overrides says both.

The distribution file isn't signed. After the install, step 5 of
S06-16-base-layer, "The Command Line Tools", checks that the signed
package's receipt starts with that version. The package then matches
what the floor checked. `state.db` records the receipt's version, as
`wb-guestd` reports it, cut to 64 bytes.

### The package run

`wb-hostd` creates one output for each package in
`<data>/downloads/clt/`, with `O_CREAT | O_EXCL | O_NOFOLLOW` and mode
600, and sends the reported list back as the request. `wb-download`
refuses a list that isn't the one it reported, or a count of outputs
that doesn't fit it, with `download-request-invalid`.

For each package, it sends a `GET` to its URL on `swcdn.apple.com`.
It requires a `200` with a `Content-Length` equal to the size, writes
the body, and stops reading at the size. A shorter body fails with
`download-short`. A package run doesn't resume: a failed run deletes the outputs,
and the next build fetches them again.

### The check

After `wb-launcher` reports the exit, `wb-hostd` checks each package
from its own descriptor:

1. the size, with `fstat`;
2. the XAR header: the magic `xar!`, a header size of at least 28, and
   the compressed table of contents' length, within the file;
3. the SHA-1 of those table of contents bytes, which must equal the
   catalog's digest;
4. the SHA-256 of the whole file, which `wb-hostd` keeps for the
   stream to the guest (S06-16-base-layer, "The Command Line Tools").

A mismatch deletes every package and fails the build with
`clt-package-hash-mismatch`. The header parser has a fuzz target.

The catalog's `Digest` is the SHA-1 of the table of contents, not of
the whole file (B150-named-images, "Evidence").

### The trust base

The catalog isn't signed, and comes over TLS checked against the
system trust store. `wb-guestd` checks Apple's signature over the
table of contents against a compiled-in Apple root before it installs
anything (S06-16-base-layer, "Apple's signature").

The table of contents holds the checksum of every file in the
package, and `pkgutil --check-signature` refuses a package in which a
file no longer matches its checksum. A compromised `wb-download` or
catalog can still pick an older Apple package. The floor bounds how old
only for `CLTools_Executables.pkg`, because step 5 of S06-16-base-layer,
"The Command Line Tools", checks that one receipt. I868 verified the
refusal on macOS 27.2 (26B123), with packages of product `142-50405`
whose header, table of contents and signature were kept:

- `pkgutil --check-signature` reports `package is invalid (checksum
  did not verify)` and exits 1 when one file of the package changed,
  whether `PackageInfo`, `Bom` or `Payload`. `wb-guestd` refuses that
  status with `clt-signature-invalid`.
- `installer` alone refuses a changed `PackageInfo` or `Payload`, and
  installs a package whose `Bom` was changed. The signature check
  catches the `Bom` change too, so it runs before any install
  (S06-16-base-layer, "The Command Line Tools", step 3), and
  `wb-guestd` doesn't check the files itself.
- The review of PR994 saw `pkgutil --check-signature` refuse a changed
  `Scripts` in `CLTools_Executables.pkg`, and a changed
  bzip2-compressed `Bom` in an older SDK package, on macOS 27.2.1
  (26B131), without running `installer`. Whether `installer` alone
  refuses a changed `Scripts` isn't known.

`CLTools_macOS_SDK.pkg` and `CLTools_SwiftBackDeploy.pkg`, the
packages probed, store their files without compression in the archive.
Each `Payload` is a stream of xz chunks without an integrity check of
their own, so the archive's checksum is the only check on the bytes
`installer` unpacks.

### Bounds

A catalog run makes at most 9 requests, and a package run one for each
package. Each stays within the 16 requests of S17-03-downloads, "The
result record". A product with more than 15 packages fails with
`download-no-clt`.

## Decisions

### The newest product, with a floor

`wb-hostd` takes the newest product Apple's catalog offers for the
guest's macOS, and doesn't pin one.

- **Why:** Apple ties each release of the tools to a range of macOS
  versions, and the restore image follows the host's macOS. A pin would
  lag each new restore image. The floor and the rollback check bound a
  catalog that offers an old product.
- **Rejected:** an exact product pinned in code and bumped by Renovate.
  Renovate has no data source for Apple's catalog, and product IDs
  change with each release.
- **Decided:** I150 (B150-named-images).

**Status:** Draft
