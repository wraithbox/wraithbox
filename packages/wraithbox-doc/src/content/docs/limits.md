---
title: V1 limits
description: What the first version of Wraith Box was designed to leave out. It never shipped.
---

The first version of Wraith Box (V1-initial) was designed to leave some
things out. Development stopped on 2026-12-08, before V1 shipped (see
[About](/about/)), so this page records the limits as designed: the
limits a user would have met, and what would have worked instead.

The first limit shows up as an `xcodebuild` error that doesn't name
it, so this page is where you learn about it.

## No macOS tests through `xcodebuild`, and no macOS apps

In a macOS guest these fail:

- `xcodebuild test` of any macOS target, including a Swift package's;
- launching a macOS app.

Both need a GUI login session, and no project user has one in the guest
(S06-04-vms-and-placement). The test fails with
a `testmanagerd` error that doesn't name this limit.

What works: Xcode builds, `swift build` and `swift test`, and signing to
run locally.

## No iOS simulators

iOS simulators and their tests don't run in the guest under V1's guest
confinement (S06-04-vms-and-placement, I196).

## At most two macOS guests

macOS runs at most two macOS guests at a time, and that count includes
guests other software started. When no slot is free, `wb` tells you so
instead of starting the VM (NFR05-two-macos-vms, S06-07-slot-admission).

## Platforms

- macOS guests on macOS hosts only. Linux and Windows guests and hosts
  come later (V1-01-macos-first, V1-03-win-linux-later).
- Claude Code is the only agent (V1-02-claude-only).

## Left out of V1

- No containers inside the guest (V1-04-no-containers).
- No GUI app: you use the `wb` command line, and approvals arrive as
  system notifications (V1-05-cli-only).
- No Git LFS or submodules: the git round trip handles plain
  repositories only (V1-06-no-lfs-submodules).
- Each Mac builds its own guest images, with no image registry
  (V1-07-local-images).
- No port forwarding and no clipboard sharing between your Mac and the
  guest (V1-08-no-forward-clipboard).
