# S06-18 - Secret Scanner

**Purpose:** The secret scanner that the image seal and both carry-ins
use: what it reads, which of gitleaks' rules and features it keeps,
what it reports, and its bounds.

**Requirements:** SEC04-no-guest-secrets, SEC10-audit,
SEC13-bounded-resources, FR04-carry-in, FR13-claude-state

**Tests:** C08-git

## Design

### The seal's scan

`wb-guestd` runs the secret scanner ("Scanner" below) as root over
each regular file in:

- `/Users`;
- the home directories of root, `wbadmin` and the toolchain user
  (S06-16-base-layer), wherever their records put them;
- the toolchain prefix, `/opt/homebrew`;
- `/private/etc`;
- the temporary folders, `/private/tmp`, `/private/var/tmp` and
  `/private/var/folders`;
- in a named image, each file that the manifest comparison finds added
  or changed outside these paths (S06-17-named-images, "The
  comparison").

This covers the paths that S06-17-named-images, "TLS during a recipe
build", says the seal reads. The rest of the system disk's writable
volume isn't read ("Seal the homes, the prefix, and the
temporary folders" below). The scan
reads one file at a time, and doesn't follow symbolic links. Before it
opens a file, `lstat` must call it regular. The open follows no link
and doesn't block, and `fstat` must then call the opened file regular
too. A FIFO, a socket or a device is never
opened.

Each of these fails the build, with its rule and the path:

- a match (`secret-scan-match`, with the rule ID);
- undecodable content (`secret-scan-undecodable`);
- a file over the scanner's cap (`secret-scan-too-large`), which isn't
  read;
- a scan past its deadline (`secret-scan-timeout`), and rules that
  didn't load (`secret-scan-rules-invalid`);
- a file or directory `wb-guestd` can't open or read
  (`seal-unreadable`);
- a walk that reaches its bound on entries or time (`seal-walk-bound`),
  so a scan that didn't finish never passes.

`wb-guestd` has no Full Disk Access, and TCC refuses it some paths
(X31-admin-channel). A compiled-in list of the TCC-protected paths
that a fresh macOS install has is skipped, each skip logged with its
path. Any other unreadable path is `seal-unreadable`. I929 measures
the list, and S06-02-image-build names it once measured.

### The seal's answer

`wb-guestd` answers with at most a fixed number of findings, each a
rule, a rule ID for a match, and a path. Findings past that bound are sent as a count.
The answer comes from the guest. `wb-hostd` refuses the whole answer
with `seal-reply-invalid`, which fails the build, when:

- a rule isn't one that "The seal's scan" names, or one of the
  seal's other rules (S06-02-image-build, "Sealing");
- a rule ID isn't in `wb-hostd`'s own loaded rule set;
- a path is over 1024 bytes, or the answer holds more findings than
  the bound.

`wb-hostd` escapes each path wherever it shows it, as for the texts
of S06-02-image-build, "Terminfo". It waits for the answer up to a
deadline of its own, past which the build fails with `seal-timeout`
(S04-08-records-and-bounds, "Host work the guest can cause").

### Scanner

One secret scanner serves the seal ("The seal's scan" above), the
working tree carry-in (S08-01-into-the-guest, "Carry-in scan") and the
configuration carry-in (S14-03-configuration-filter, "Secret scan").
The scanner is Wraith Box's own Go matcher, `internal/secretscan`,
over gitleaks' default rule file, vendored at a pinned commit
(S10-01-libraries, "Secret scanner rules").

- `wb` and `wb-guestd` link the same package. The seal and the
  carry-ins then use the same rules. `wb-hostd` links it to check the
  rule IDs of the seal's answer.
- The package is pure Go and matches bytes. It has neither cgo nor
  platform code, and it doesn't open files: its callers walk the files
  and decide what a result means.

### What it reads

The matcher takes one file at a time: its content and its path.

- It always scans the raw bytes, for binary files as for text. Go's
  `regexp` matches on bytes, and invalid UTF-8 doesn't stop it.
- When the content starts with the byte order mark of UTF-16, it also
  scans the content decoded to UTF-8. UTF-16 that doesn't decode is
  undecodable, and so is content that starts with the mark of UTF-32.
- As gitleaks does by default, it decodes each encoded run in place
  and scans it with the text around it. It does this again on the
  result, up to a fixed depth. A run is base64, hex, or text with
  percent escapes.
- The path is only for the rules that match a file by its path, such
  as `pkcs12-file`.

By default the matcher refuses archives. The content of a zip file
(which includes Office documents and JAR files), a tar file, or a
gzip, bzip2, xz, zstd, 7z or RAR file isn't scanned, and the result
is `secret-scan-archive`. The format is known by its content, not by
the file name. A zip file is also known by the end of its central
directory, so a self-extracting zip with a stub before it is refused
too. A carry-in caller that doesn't set an option still can't send
an archive. The seal alone opts out, and scans an archive as raw
bytes, without unpacking it.

### Rules and features

Every pattern, of the rules and of their allowlists, is compiled with
Go's `regexp`, which is RE2. Each call runs in time linear in its
input. At the pin, all 222 rules load, and every pattern compiles: 221
content patterns, 5 rule paths and 80 allowlist patterns (I306).

Loading fails closed. The rules load once, at the first scan. Every
scan then fails with `secret-scan-rules-invalid` on any of these:

- a parse error, or a pattern that doesn't compile;
- a key the matcher doesn't know, at any level, or a value of
  `regexTarget` or `condition` it doesn't know;
- an empty rule set;
- an override of a pattern whose upstream form compiles, checked for
  each pattern of a rule, or an override without a reason.

A test loads the embedded rules, and CI fails before a build ships
them. When a refresh brings a pattern that RE2 rejects, the same
change rewrites that pattern in `overrides.toml`. An override exists
only for such a rule. No refresh drops a rule.

It keeps these features of gitleaks' rule format:

- the keywords of a rule, as a first check that ignores case. A rule
  without keywords runs on every file;
- the secret group and the entropy threshold of a rule. A candidate
  whose Shannon entropy isn't above the threshold doesn't match;
- the allowlist patterns, global and per rule, whose `regexTarget` is
  the secret or the match, and the allowlist stop words. Each one
  reads only the candidate, and sets aside that candidate only.

It leaves these out, because each one lets a secret through:

- every path allowlist, global or rule-level. One skips whole files:
  each `go.sum`, image and lock file, and the whole `node_modules`
  tree, for example. An allowlist that holds paths with `condition =
  "AND"` is left out whole;
- every allowlist with `regexTarget = "line"`. In a file of one line,
  one string such as an `import` statement would set aside every
  candidate in the file, and each candidate would read the whole line
  again;
- the `path` scope of a rule. The 221 content rules run on every file;
- the `gitleaks:allow` comment, which lets any line opt out of every
  rule.

Leaving out the line allowlists didn't change a result of the precision
measurement in S08-01-into-the-guest, "Precision" (I306). A file has a
finding when any rule matches. The matcher stops at the first one.

### What it reports

A result is a match with its rule ID, an error with its rule, or
neither. It holds none of the matched bytes, nor their place in the
file. The caller adds the path, and the matcher itself doesn't log.
The session summary, the logs, and the audit records name the rule ID
and the path, never the matched bytes (SEC10-audit).

| Rule | When |
|---|---|
| `secret-scan-match` | a rule matched. The result names the rule ID, such as `github-pat` |
| `secret-scan-undecodable` | the content is undecodable ("What it reads") |
| `secret-scan-archive` | the content is an archive, and the caller didn't opt out ("What it reads") |
| `secret-scan-too-large` | the content is over the matcher's own cap. It isn't read. The caps of the carry-ins are lower and apply first |
| `secret-scan-timeout` | the scan's deadline passed |
| `secret-scan-rules-invalid` | the rules didn't load |

The carry-ins skip a file on `secret-scan-match`,
`secret-scan-undecodable` and `secret-scan-archive`. Every other
error is a scanner failure, and `wb` doesn't send any of the files of
that copy. The seal fails on every result but a clean one.

### Bounds

- **Size:** the matcher's own cap per file. The carry-ins set lower
  caps of their own.
- **Time:** a deadline per file, and one per run: a carry-in, a
  configuration copy, or a seal. Go's `regexp` takes no context. The
  matcher checks the deadline between calls, and each call runs one
  pattern over one bounded input. A scan overruns by one call at most.
  The content isn't cut into pieces, because a match across a cut,
  such as a long private key, would be lost. Past either deadline, the
  scan fails with `secret-scan-timeout`. A running scan is never
  abandoned to run on in the background.
- **Decode passes:** the first pass reads the content, which the cap
  bounds. A pass after it reads the last pass's text with its runs
  decoded, but only within 1 KiB of a run that decoded. Its text is
  never longer than the content.
- **Memory:** one file's content with its decode passes, and the
  compiled rules. The number of candidates a pattern finds doesn't
  change it.

The values are in code. The matcher is a parser of guest bytes in the
seal, and has a fuzz target (C08-git, "Fuzzing").

Linear time is still slow per byte. A throwaway matcher of I306 took
8 to 12 seconds for a 1 MB file of base64 text on an Apple Silicon
Mac. With no keyword check, all 221 patterns took 39 to 110 seconds
for 1 MiB, by the kind of text (I306).

The package's benchmark ran at its cap of 4 MiB on an Apple M6. It
took 2.8 seconds for nested encodings and 33 seconds for one run of
random base64, and 27 seconds with a percent escape after that run.
Text with an escape nested five deep on every line makes each pass
read the whole text, and took 11 seconds. Text that holds every rule's
keywords between runs of word characters took 372 seconds. Each used
42 to 78 MB. 4 MiB of Go source took 5.6 seconds (I946).

One pattern's call over 4 MiB took up to 7.3 seconds, which is how far
a scan can overrun its deadline. The deadline per file is above real
files and every case but the keyword one. Text built to make every
rule run fails closed with `secret-scan-timeout`, as a file over the
cap fails with `secret-scan-too-large`. Such text with escapes on
every line makes each of the six passes read the whole text, and fails
the same way.

### Open risks

- Precision on a guest image isn't measured. A seal that fails on a
  file macOS or Homebrew writes needs a spec change. The seal's scan
  measures it on the base and `homebrew` images once it's built
  (I671). That includes whether the prefix and Homebrew's cache stay
  under the cap and the deadlines.
- The seal doesn't read `/Library`, `/private/var/log`,
  `/private/var/db`, `/usr/local`, or the rest of the system disk's
  writable volume that the walk of S06-02-image-build, "Sealing",
  covers. A base build has no parent manifest to compare them with,
  and a secret a build step leaves there is sealed in.
- The seal doesn't read the TCC-protected paths it skips.
- The matcher misses a secret inside an archive in the seal, inside a
  compressed stream of another format, such as a PDF, and in UTF-16
  text without a byte order mark.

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

### Seal the homes, the prefix, and the temporary folders

The seal's scan reads the homes, the prefix, `/private/etc`, the
temporary folders and, in a named image, what the comparison finds.
The rest of the writable volume isn't read.

- **Why:** precision and time. The rest of the volume, such as
  `/Library/Developer`, `/usr/local`, `/private/var/db` and
  `/private/var/log`, holds what macOS ships, what the build's named
  operations install from checked input, and logs. At the measured
  rate of false matches, a scan of it would fail seals on files no
  build step chose to write. Its time is unmeasured.
- **Rejected:** a scan of everything the walk covers, which closes the
  open risk above at that cost.
- **Decided:** open, for the maintainer (I306).

### Refuse archives in the carry-ins

- **Why:** the carry-ins read the user's files. A zip or tarball that
  holds a key doesn't match as compressed bytes, and skipping the file
  is the strict option. The seal scans guest files as root, where unpacking
  adds attack surface. Refusing archives there would fail every image
  that holds one.
- **Rejected:** scanning archives as raw bytes in the carry-ins, which
  sends such a file.
- **Decided:** open, for the maintainer (I306).

**Status:** Draft
