# S02-05 - Swift, Contracts and .NET

**Purpose:** Where the Swift toolchain comes from, the Swift tasks, the
contract tools, and the .NET toolchain to come.

## Design

### Swift comes from Xcode, not mise

The compiler, `swift-format`, and `xcodebuild` ship inside Xcode. So
the Xcode version is the pin.

- `Package.swift` declares `swift-tools-version: 6.4`, the floor, which
  ships with Xcode 27. Contributors may use a newer Xcode.
- The package's deployment target is macOS 26, one major version below
  the oldest v1 host (NFR04-host-platforms). A contributor whose Mac
  can't run macOS 27 yet can still build the package and run its tests.
  The compiler then makes each call to an API new in macOS 27 check
  `#available`. The programs refuse an older host at run time: `wb-vmd`
  with `vmd-host-unsupported` (S04-04-vm-processes, "Slot checks"), and
  `wb-dev-bundle provision` with `host-unsupported`. The app bundle is
  built for macOS 27, so macOS doesn't open it on an older Mac.
- CI uses the default Xcode of its pinned macOS runner image. Both
  macOS jobs, Swift and Go's macOS leg, run on the `xcode-27` image,
  which is macOS 27 with Xcode 27, the oldest v1 host
  (NFR04-host-platforms). The Go module has no cgo and builds against
  no macOS SDK, but its darwin-only tests (`localipc` peer credentials,
  `vmdspawn`, the `wb-diskfmt` child) depend on how macOS behaves, so
  they run on a macOS that v1 supports.
- SwiftLint, which Xcode does not ship, is pinned in `.mise.toml`.

### Swift tasks

Swift tasks iterate `packages/*-swift` in-shell. So the tasks pick up a
new package without changes.

### Contracts

`buf` is pinned in `.mise.toml` like every other tool. The plugins it
runs are pinned where their language pins dependencies: `tool` lines in
`go.mod`, and the Swift package's `Package.resolved`
(S10-tech-stack, "Generated contract code").

- `proto:check` runs in the Go job on Linux. Its `buf breaking` step
  compares with `origin/main`, so that job checks out the full history.
- `proto:check-swift` runs in the Swift job.

### .NET

A .NET toolchain is added with the first .NET component
(S12-platforms). It is pinned in `.mise.toml` like every other tool,
and has its own CI job on a Windows runner.

**Status:** Active
