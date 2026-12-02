# S06-18 - Secret Scanner

**Purpose:** The secret scanner that the image seal and both carry-ins
use: what it reads, which of gitleaks' rules and features it keeps,
what it reports, and its bounds.

**Requirements:** SEC04-no-guest-secrets, SEC10-audit,
SEC13-bounded-resources, FR04-carry-in, FR13-claude-state

**Tests:** C08-git

## Design

### The seal's scan

`wb-guestd` runs the secret scanner ("Scanner" below) as root
over each regular file in:

- `/Users`;
- the home directories of root, `wbadmin` and the toolchain user
  (S06-16-base-layer), wherever their records put them;
- `/private/etc`;
- the temporary folders, `/private/tmp` and `/private/var/folders`.

It reads one file at a time, and doesn't follow symbolic links. Each
of these fails the build, with its rule and the file's path:

- a match (`secret-scan-match`, with the rule ID);
- undecodable content (`secret-scan-undecodable`);
- a file over the scanner's cap (`secret-scan-too-large`), which isn't
  read;
- a scan past its deadline (`secret-scan-timeout`), and rules that
  didn't load (`secret-scan-rules-invalid`).

The secret scan skips the rest of the data volume, which holds what
macOS ships and what the build installed: the toolchain prefix, the
guest tools, and terminfo. The other checks of S06-02-image-build,
"Sealing", cover those paths, and for a named image the manifest
comparison of S06-17-named-images does too.

The seal reports a fixed number of findings at most. Each finding is a
rule with a path. The path comes from the guest, so `wb-hostd` cuts it
to 1024 bytes and escapes it wherever it shows it, as for the texts of
S06-02-image-build, "Terminfo" (S04-08-records-and-bounds, "Host work
the guest can cause").

### Scanner

One secret scanner serves the seal ("The seal's scan" above), the
working tree carry-in (S08-01-into-the-guest, "Carry-in scan") and the
configuration carry-in (S14-03-configuration-filter, "Secret scan").
The scanner is Wraith Box's own Go matcher, `internal/secretscan`, over
gitleaks' default rule file, vendored at a pinned commit
(S10-01-libraries, "Secret scanner rules").

- `wb` and `wb-guestd` link the same package. The seal and the
  carry-ins then use the same rules.
- The package is pure Go and matches bytes. It has neither cgo nor
  platform code, and it doesn't open files: its callers walk the files and
  decide what a result means.

### What it reads

The matcher takes one file at a time: its content and its path.

- It scans the raw bytes of text and binary files alike. Go's `regexp`
  matches on bytes, and invalid UTF-8 doesn't stop it.
- When the content starts with the byte order mark of UTF-16, the
  matcher decodes it to UTF-8 first. UTF-16 that doesn't decode is
  undecodable, and so is content that starts with the mark of UTF-32.
- As gitleaks does by default, it scans the decoded form of each
  base64, hex or percent-encoded run as well, up to a fixed depth. A
  decoded run is shorter than its encoding, and each pass reads less
  than the one before it.
- It scans an archive or a compressed file as raw bytes, without
  unpacking it.
- The path is only for the rules that match a file by its path, such
  as `pkcs12-file`.

### Rules and features

Every pattern, of the rules and of their allowlists, is compiled with
Go's `regexp`, which is RE2 and runs in time linear in its input. At
the pin, all 222 rules load, and every pattern compiles: 221 content
patterns, 5 rule paths and 80 allowlist patterns (I306).

Loading fails closed. The rules load once, at the first scan. Every
scan then fails with `secret-scan-rules-invalid` on any of these:

- a parse error;
- a pattern that doesn't compile;
- an empty rule set.

A test loads the embedded rules, and CI fails before a build ships
them. When a refresh brings a pattern that RE2 rejects, the same
change rewrites the pattern in `overrides.toml`. A rule is never
dropped.

It keeps these features of gitleaks' rule format:

- the keywords of a rule, as a first check that ignores case. A rule
  without keywords runs on every file;
- the secret group and the entropy threshold of a rule. A candidate
  whose Shannon entropy isn't above the threshold doesn't match;
- the allowlist patterns, global and per rule, against the secret, the
  match or the line as the allowlist says, and the allowlist stop
  words. Each one sets aside one candidate, never a file.

It leaves these out, because each one lets a secret through:

- every path allowlist, global or rule-level. One skips whole files:
  each `go.sum`, image and lock file, and the whole `node_modules`
  tree, for example. An allowlist that holds paths with `condition =
  "AND"` is left out whole;
- the `path` scope of a rule. The 221 content rules run on every file;
- the `gitleaks:allow` comment, which lets any line opt out of every
  rule.

A file has a finding when any rule matches. The matcher stops at the
first one.

### What it reports

A result is a match with its rule ID, an error with its rule, or
neither. It holds none of the matched bytes, nor their place in the
file. The caller adds the path, and the matcher itself doesn't log. The
session summary, the logs, and the audit records name the rule ID and
the path, never the matched bytes (SEC10-audit).

| Rule | When |
|---|---|
| `secret-scan-match` | a rule matched. The result names the rule ID, such as `github-pat` |
| `secret-scan-undecodable` | the content is undecodable ("What it reads") |
| `secret-scan-too-large` | the content is over the matcher's own cap. It isn't read. The carry-ins' caps are lower and apply first |
| `secret-scan-timeout` | the scan's deadline passed |
| `secret-scan-rules-invalid` | the rules didn't load |

The carry-ins skip a file on `secret-scan-match` and
`secret-scan-undecodable`. Every other error is a scanner failure, and
`wb` doesn't send any of the files of that copy. The seal fails on each of them.

### Bounds

- **Size:** the matcher's own cap per file. The carry-ins set lower
  caps of their own.
- **Time:** a deadline per file, and one per run: a carry-in, a
  configuration copy, or a seal. Past either, the scan fails with
  `secret-scan-timeout`.
- **Memory:** one file's content with its decode passes, and the
  compiled rules. The number of candidates a pattern finds doesn't
  change it.

The values are in code. The matcher is a parser of guest bytes in the
seal, and has a fuzz target (C08-git, "Fuzzing").

Linear time is still slow per byte. A throwaway matcher of I306 took
8 to 12 seconds for a 1 MB file of base64 text on an Apple Silicon
Mac. The package's benchmark at its cap sets the deadlines (I946).

### Open risks

- Precision on a guest image isn't measured. A seal that fails on a
  file macOS or Homebrew writes needs a spec change. The seal's scan
  measures it on the base and `homebrew` images once it's built
  (I671). That includes whether Homebrew's cache in the toolchain
  user's home stays under the cap.
- The matcher misses a secret inside an archive or a compressed file,
  and one in UTF-16 text without a byte order mark.

## Decisions

### Our own matcher over gitleaks' rules

The secret scanner is Wraith Box's own Go matcher, with gitleaks'
default rule file vendored.

- **Why:** the rule file is maintained upstream, and the matcher is a
  small package with no new dependency that `wb` and `wb-guestd` both
  link.
- **Rejected:** gitleaks as a library, which would put its dependency
  tree into `wb` and `wb-guestd`. TruffleHog, which is AGPL-3.0
  (S10-tech-stack).
- **Decided:** the maintainer, on 2026-10-16 (I306).

**Status:** Draft
