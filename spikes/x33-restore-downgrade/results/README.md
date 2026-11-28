# X33-restore-downgrade results

Host: the dedicated Mac, macOS 27.2.1 (26B131), 2026-11-28 (UTC).
The newest restore image in Apple's catalog that day was 27.2.1 (26B131).
`x33` is `Sources/x33/main.swift`, built and signed ad hoc by `build.sh`.
Each install made a new bundle in `~/Library/Caches/wraithbox-spikes/i618/<case>`,
4 CPUs and 4 GiB, with no network for the guest. One install at a time.

```sh
spikes/x33-restore-downgrade/run-case.sh .scratch/x33 <case> <ipsw> ~/Library/Caches/wraithbox-spikes/i618/<cNN> spikes/x33-restore-downgrade/results .scratch/logs
```

## Installs

| Case | Image | Released | `VZMacOSRestoreImage` reports | Signing server answers | Result |
|---|---|---|---|---|---|
| c01-27.2-original | Apple's 27.2 (26B123), superseded by 27.2.1 on 2026-11-09 | 2026-10-26 | 26B123, 27.2.0 | 5 responses | installed, 218 s |
| c02-27.0 | Apple's 27.0 (26A428), below the 27.0.1 floor | 2026-09-14 | 26A428, 27.0.0 | 5 responses | installed, 190 s |
| c03-26.0 | Apple's 26.0 (25A354), the previous major release | 2025-09-15 | 25A354, 26.0.0 | 5 responses | installed, 150 s |
| c04-27.0-as-27.2.1 | c02's image with the version strings rewritten to 27.2.1 (26B131) by `fakever.py` | | 26B131, 27.2.1 | 5 responses | installed, 144 s; the guest says 27.0 (26A428) |
| c05-13.0 | Apple's 13.0 (22A380) | 2022-10-24 | 22A380, 13.0.0 | 5 responses | installed, 126 s |

Release dates are from the api.ipsw.me listing for `VirtualMac2,1`
(`.scratch/cat/ipswme.json`, not committed). The images came from
Apple's CDN (`updates.cdn-apple.com`), and their SHA-1s (`sha1.txt`)
equal that listing's.

- `<case>.jsonl`: x33's result lines.
- `<case>.err`: x33's progress lines.
- `<case>.tss.txt`: the lines of the Virtualization processes' log
  about the signing server's responses, errors and the end of the
  restore (`tss.sh`). The full logs stay out of the branch.
- `c04-27.0-as-27.2.1.changes.jsonl`: what `fakever.py` changed.
- `c04-27.0-as-27.2.1.info.jsonl`: what `x33 info` read from the
  changed image.
- `version-source.jsonl`: the `x33 info` lines of the table below.
- `c04-guest-sw_vers.txt`: `sw_vers` and `uname -v` over SSH, after
  `mise run vm:provision i618/c04 20`.

## Where the version comes from

`x33 info` on copies of the 27.2 image that hold only the small entries
(`fakever.py --small`), rewritten to 27.3 (26C999):

| Entries rewritten | `buildVersion` | `operatingSystemVersion` |
|---|---|---|
| none (the original image) | 26B123 | 27.2.0 |
| all five | 26C999 | 27.3.0 |
| only `BuildManifest.plist` | 26C999 | 27.3.0 |
| only `Restore.plist` | 26B123 | 27.2.0 |
| only `SystemVersion.plist` | 26B123 | 27.2.0 |

So `VZMacOSRestoreImage` reads both from `BuildManifest.plist`. The file
has no signature, and c04 shows that the install doesn't check its
version strings.
