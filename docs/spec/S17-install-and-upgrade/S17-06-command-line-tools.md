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
   major version is compiled in. For macOS 27 it's
   `/content/catalogs/others/index-27-26-15-14-13-12-10.16-10.15-10.14-10.13-10.12-10.11-10.10-10.9-mountainlion-lion-snowleopard-leopard.merged-1.sucatalog.gz`.
   A version with no path fails with `download-clt-catalog-unknown`.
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

On 2026-11-29 the newest product was `142-50405`, "Command Line Tools
for Xcode 27.2", for macOS 26.6 up to 28.0, with nine packages. Its
`CLTools_Executables.pkg` is 351 MB.

### The floor

`wb-hostd` refuses a version below the minimum compiled into Wraith
Box with `clt-below-minimum`. The minimum is 27.2, the version read on
2026-11-29.

`state.db` records the version of the tools in the last base a build
sealed. `wb-hostd` refuses an older one with `clt-rollback`, unless
the user passed `wb image build --allow-older-macos`, as for the
restore image (S17-04-restore-and-release, "The floor").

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
   catalog's digest.

A mismatch deletes every package and fails the build with
`clt-package-hash-mismatch`. The header parser has a fuzz target.

The catalog's `Digest` is the SHA-1 of the table of contents, not of
the whole file. A probe on 2026-11-29 checked that for `CLTools_macOS_SDK.pkg` of
`142-50405`.

### The trust base

The catalog isn't signed, and comes over TLS checked against the
system trust store. The table of contents holds the checksum of every
file in the package, and Apple's signature covers the table of
contents. `wb-guestd` checks that signature against a compiled-in
Apple root before it installs anything (S06-16-base-layer, "Apple's
signature"). So a compromised `wb-download` or catalog can pick an
older Apple package, which the floor bounds, but can't change one.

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
- **Decided:** I150, this change (B150-named-images).

**Status:** Draft
