# S02 - Toolchain

**Purpose:** Standardize how this repository manages runtime versions,
repo tasks, and CI.

## Design

### Pages

| Page | What it covers |
|---|---|
| S02-01-mise-and-pins | `mise` as the source of tool versions and repo tasks, exact pins, and the native pin files |
| S02-02-ci | The CI workflow, the jobs a pull request skips, and the Swift job's cache |
| S02-03-dependency-updates | Renovate: what it updates, when, and what it leaves to the maintainer |
| S02-04-go | Go checked on macOS, Linux and Windows, the fuzz and vulnerability tasks, and Go tasks under Windows `cmd.exe` |
| S02-05-swift-contracts-dotnet | Swift from Xcode, the Swift tasks, the contract tools, and .NET |
| S02-06-prose-secrets-vm-tests | Vale and cspell, secrets, and the tests that run guest VMs |

**Status:** Active
