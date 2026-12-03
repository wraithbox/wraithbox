# C08 - Git

**Purpose:** The test cases for the git round trip: the transport, the
pack scanner and the pre-receive check, git's own limits behind them,
the data scope of what a session gets from the host repository, and
the secret scanner that the carry-ins and the image seal share.

**Verifies:** S08-workspace-and-git (the data scope of
B41-git-data-scope), S08-05-push-limits ("Bounds"),
S06-18-secret-scanner,
S14-03-configuration-filter ("Secret scan"), S10-01-libraries
("Secret scanner rules"),
X07-git-round-trip, X26-pre-receive-check, X28-git-alloc-limit

## Unit tests

- The environment builder of `wb-hostd` sets
  `GIT_ALLOC_LIMIT=104857601` for `receive-pack`.
- The `receive.fsck.<msg-id>` and `fetch.fsck.<msg-id>` list matches
  the list that S08-08-host-git ("Object checks") pins, and the oldest
  accepted git knows each ID in it. A misspelled or dropped
  ID fails the test.
- Session IDs out of format: one with a `/`, one with `..`, one that
  starts with `-` or `.`, one of 129 bytes, and one with a byte outside
  ASCII. See `wb-hostd`, `wb-launcher`, the `wb-git` shim and
  `wb land` each refuse it with the rule, and see that no ref prefix or
  ref mapping was built from it.
- A `wb-git` request with a protocol version outside the enum, a
  `wb-git-landing` operation outside its enum, and a shrink copy ref
  that fails `git check-ref-format`. See each refused with the rule by
  the launcher, and by the shim when the launcher's check is skipped.
- A git request whose session ID or project matches no live session of
  the VM it arrived on. See it refused with the rule before it waits
  for the landing lock.
- The environment builder of `wb`'s git runs, with `GIT_DIR`,
  `GIT_CONFIG_PARAMETERS` and `GIT_EXEC_PATH` set in `wb`'s own
  environment. See none of them reach the git that `wb land` starts.
- The environment builder of `receive-pack` and `upload-pack` sets
  `GIT_USER_AGENT` to the fixed string, and
  `transfer.advertiseSID=false`.

### The secret scanner

Every input that should match is built from parts at run time, and
the repository doesn't hold a string that the scanner or the secret
scanning of a forge flags. A family is the first word of a rule ID,
such as `github` or `aws`.

- One generated secret per rule family matches with its rule ID. A
  near miss per family doesn't match: one character short, or below
  the entropy threshold.
- The same secret in base64, in hex and percent-encoded matches. So
  does a secret in UTF-16 text with a byte order mark, and one in the
  middle of binary bytes.
- A run is decoded in its text: a secret whose keyword stays plain
  before the encoded part matches, such as a percent-encoded secret
  after `client_secret=`, a base64 UUID after `heroku:`, and a token
  whose first letter alone is percent-encoded. So does a secret between
  long plain lines and far from the other encoded runs, which a pass
  after the first reads only near the runs that decoded.
- The byte order mark of UTF-16 followed by an ASCII secret, of even
  length, matches: the raw bytes are scanned as well as the decoded
  form.
- A secret in a file of one line that also holds an `import { a }
  from 'b'` statement and `--mount=type=secret,` matches. The line
  allowlists are left out.
- A `.p12` path matches `pkcs12-file` with empty content.
- A secret still matches on a `go.sum` path, on a line that holds
  `gitleaks:allow`, and for `freemius-secret-key`, which gitleaks
  scopes to `.php` files, on a `.txt` path. These are the path
  allowlist, the comment and the path scope that the scanner leaves
  out.
- UTF-16 after a byte order mark with an odd length or an unpaired
  surrogate, and content that starts with the byte order mark of UTF-32,
  give `secret-scan-undecodable`.
- Content over the matcher's cap gives `secret-scan-too-large`, and a
  reader that counts bytes sees none of it read.
- An expired deadline gives `secret-scan-timeout`.
- Every scan gives `secret-scan-rules-invalid` when the embedded
  rules don't parse, hold a pattern RE2 rejects, or are empty. So
  does each of these: an unknown key in a rule, in an allowlist, and at
  the top level, such as `targetRules`, and a `regexTarget` or
  `condition` value the matcher doesn't know. So does an override
  without a reason, and one of a pattern whose upstream form compiles,
  also when the rule's other pattern doesn't.
- By default, a zip, a tar, and a gzip, bzip2, xz, zstd,
  7z and RAR file each give `secret-scan-archive` under a name without
  their extension, and so does a zip file after a stub, as a
  self-extracting zip has. A text file named `.zip` is scanned. With the
  seal's opt-out, each is scanned as raw bytes.
- `wb-hostd`'s reader of the seal's answer, fed hostile answers: one
  finding over the bound, a path of 1025 bytes, a path of escape
  sequences within the bound, a rule that isn't the seal's, and a
  `secret-scan-match` with a rule ID outside the loaded set. See each
  of the out-of-bound ones refuse the whole answer with
  `seal-reply-invalid`, and the escape sequences shown escaped. A
  guest that never answers fails the build with `seal-timeout`.
- A test reads the per-file caps of both carry-ins and checks that
  each is below the matcher's cap.
- The compile test loads the vendored rules and counts the rules that
  load. At the pin that count is the 222 that S06-18-secret-scanner
  records.
- No result, error text or log line of any case above holds a byte of
  the generated secret. The test checks every string field.
- A deadline that passes during a scan of a file at the cap ends it
  within one pattern's call. No goroutine of the scan is left running.
- A benchmark scans a file at the matcher's cap that holds every
  rule's keywords between long runs of word characters, one of
  nested encodings for the decode passes, one run of random base64
  with and without a percent escape after it, and lines that each end
  in an escape nested five deep. It records the time and the
  allocations.
- A run of the scanner over `packages/wraithbox-go` doesn't match
  outside the files the test lists, each with the rule it matches and
  why it isn't a secret. At I946 the list held test data, `go.sum`,
  the vendored rule file, and three source files: two where a
  requirement ID or an entitlement name follows a word such as
  `secrets`, and one that a rule scoped to Terraform files matches.

## Fuzzing

- The git transport framing: the request header and the push command
  list (X07-git-round-trip).
- The input of the pre-receive check (X26-pre-receive-check).
- The pack scanner in front of `receive-pack`. Its target checks that:
  - what it forwards equals its input when a pack passes, and is a
    prefix of it when one is refused;
  - a refused prefix never holds the pack's checksum (as long as the
    landing repository's hash);
  - the scanner's heap stays under a fixed bound plus its slice of
    entry sizes, which the object count cap bounds
    (X28-git-alloc-limit).

  Its seeds include REF_DELTA entries, delta chains, empty zlib stored
  blocks, and packs written by zlib-ng at level 1 and with
  `core.compression=0`.
- The secret scanner, `FuzzScan` in `internal/secretscan`: it reads
  guest bytes in the image seal (S06-18-secret-scanner). Any content
  and path give a clean result, a match whose rule ID is in the loaded
  set, or an error with one of the scanner's rules,
  and never a panic. Its memory stays under a fixed factor of the
  input plus the compiled rules. Its seeds include nested base64, hex
  and percent encodings, UTF-16 with and without a byte order mark,
  and content just under and over the cap.
- A differential test passes the scanner's corpus and the generated
  packs to `git index-pack --stdin --strict`. The scanner and git must agree on
  entry boundaries and size fields, and every pack the scanner refuses
  as malformed git refuses too.

## Conformance

### The transport

- Write into the host repository through the git transport.
- Fetch an object outside the session's branch by its ID.
- Push outside `refs/heads/wb/<session-id>/`, or a tree with a `.git`
  entry.
- Push with a first command that doesn't ask for `side-band-64k`, and
  see the ref filter refuse it.
- With a pack that makes `receive-pack` write escape sequences and more
  than 4 KiB to its standard error, see the log hold one quoted field
  of at most 4 KiB with none of them.
- Check that the landing repository holds none of a refused push's
  objects (X26-pre-receive-check): right after the push for each
  refusal of the pre-receive check (a ref too long for the file system,
  a stale old object ID, directory/file and case clashes, an object
  over the cap), and after the cleanup for a push that failed later.
- Kill `receive-pack` in the middle of a push, and see the cleanup
  leave no `objects/tmp_objdir-*` and no `*.lock` under
  `refs/heads/wb/`.
- Advertise refs to the guest, and see an `agent=` without a git
  version and no session ID capability.
- Hold the landing lock, queue a push for a session, and end the
  session from another connection meanwhile. See the push refused with
  the rule once it takes the lock, and the branch unchanged. Discard a
  session while a push of it waits, and see the same.
- Kill the git child of a push, leave a process it started running,
  and see the landing lock held until that process has exited too.
- Hold the landing lock with a push of one session while another
  session of the project reaches its deadline with a push queued. See
  the second session end on time, its queued push refused, and the
  first push go on.

### The pack scanner

Push each of these, and see the scanner refuse it with its rule before
the pack's checksum reaches git, and so before git resolves any delta,
with the memory of the git child and of `wb-hostd` measured
(X26-pre-receive-check, X28-git-alloc-limit):

- a delta whose result, source size or own data length is over the
  per-object cap;
- a blob whose inflated size is over it;
- objects whose sizes add up to more than the per-push cap;
- REF_DELTA entries whose declared source sizes alone add up to more
  than the per-push cap;
- 10,001 REF_DELTA entries against distinct small bases in
  `export.git`, refused before git reads a base;
- a pack header that declares more objects than the count cap, with no
  entries after it;
- an entry that declares a size of 1 byte, followed by empty zlib
  stored blocks until the pack is one byte over the 256 MiB wire-byte
  cap, which the scanner refuses on that cap while its memory doesn't
  grow.

Under the caps, the git child's peak memory stays near what
X26-pre-receive-check and X28-git-alloc-limit measured, 207 MiB at a
100 MiB per-object cap.

- Push one tree of 100 MiB, and one commit with 100 MiB of `parent`
  lines, each under the caps, and record the git child's peak memory
  when the conformance suite is built. These cases have no measured
  value yet (S08-05-push-limits, "Bounds").

### Git's own limits, with the scanner off

With the scanner off and `receive.unpackLimit=1`, as
S08-workspace-and-git sets it:

- push a pack one byte over 256 MiB, and see git refuse it on
  `receive.maxInputSize`;
- push the scanner's packs, and see git refuse each one that asks for
  more than the per-object cap in one allocation, with the git child
  under 20 MiB, through `GIT_ALLOC_LIMIT` (X28-git-alloc-limit). An
  object of exactly the cap passes and one byte more is refused. A pack
  header that declares 1,638,400 objects or more is refused;
- push 64 deltas under the per-object cap without the pack's checksum,
  and see `index-pack` fail with no delta resolved, in under a second
  (X28-git-alloc-limit);
- push a pack that names more than 4.2 million distinct object IDs (for
  example trees that name many blobs), and see git fail when its object
  hash table would grow past `GIT_ALLOC_LIMIT` (S08-05-push-limits, "Bounds").

### Time and the git binary

- Record the wall-clock time of the slowest pushes the caps allow,
  against the 5 minute watchdog: 256 MiB of empty zlib stored blocks
  behind one entry, 256 MiB of trees under `--strict`, and 256 MiB of bases
  that `--fix-thin` copies in from `export.git`, each just under its
  cap. Each one must finish well inside the watchdog.
- Start `wb-hostd` with a stand-in git that ignores `GIT_ALLOC_LIMIT`
  and exits with 0, one that exits with 128 and another message, and
  one that hangs past the 5 s timeout, and see every push refused with
  the reason.

### The git data scope of S08-workspace-and-git

Spec: B41-git-data-scope.

Each refusal with its rule in the audit log:

- Start a session with an untracked file that holds a token the scanner
  knows, and a tracked binary file changed to hold one. See the
  untracked file absent from the guest, the tracked file at its `HEAD`
  version, and both listed in the summary.
- Start a session with an untracked symbolic link to a host file, and
  see a link in the guest whose target is the string only, with none of
  the file's content.
- Give the host repository remotes with a token in the user info, an
  `ext::` URL, a `git+ssh://` URL, an IP-literal host and a URL that
  doesn't parse. See the guest get only cleaned `https://` URLs, and the
  rest listed as withheld.
- Start `wb` and `wb-hostd` with a stand-in git that reports a version
  below the minimum, and one that reports a release candidate of the
  minimum, and see both refused with the reason.
- Fill `landing.git` until its size plus the worst case of one push is
  over the cap, and see the next push refused before `receive-pack`
  starts.
- Remove a ref from the selection, start a session, and see a fetch of
  that ref's tip commit by ID refused, and the ref not advertised.

### The host git configuration of S08-workspace-and-git

Spec: S08-08-host-git. Each refusal with its rule in the log:

- Replace the empty hooks directory with a symbolic link to a
  directory, and in a second run put a file in it. See `wb-hostd`
  refuse to start and `wb land` refuse the command, both before any
  git run.
- Land a session whose `landing.git` advertises pack file URIs and
  offers a filter. See the fetch ask for neither, and an object that
  fails a check of the list refused.
- Give a remote of the host repository a URL that doesn't parse and
  that holds a token. See the audit record and the summary hold the
  remote's name and the reason, and no byte of the URL.

### The secret scanner in its callers

Each refusal with its rule in the audit log, and no matched bytes in
the summary, the logs or the audit records:

- Start a session with an untracked file over the size cap of the
  carry-in, one in UTF-16 that doesn't decode, and a `backup.zip`
  that holds a token. See each absent from the guest and listed with
  its reason.
- Start a session with a test build of `wb` whose scanner deadline is
  shorter than a scan, and one whose embedded rules don't load. See the
  session start at `HEAD` with no carry-in, and the summary say why.
- Put a generated token in a file of `~/.claude/skills/<name>/`. See
  that skill absent from the guest and listed with the rule ID. With
  the short deadline, see none of the configuration sent. Put a
  zip file that holds a token in another skill's folder, and see that
  skill absent and listed with `secret-scan-archive`.
- Build an image with a generated token left in a dotfile of
  `wbadmin`'s home, in `/private/etc`, in `/private/tmp`, in
  `/private/var/tmp` and in the toolchain prefix, and one build with a
  file over the scanner's cap in the toolchain user's home. See each
  build fail with the rule and the path, and the token in no log.
- Build a named image whose recipe leaves a token in a file the
  comparison lets change outside the prefix. See the seal fail with
  `secret-scan-match`.
- Build an image with a file in `/private/tmp` that root alone can
  read, with `wb-guestd`'s read refused. See the seal fail with
  `seal-unreadable`.
- Build an image with a symbolic link in `/Users` to a file holding a
  token outside the scanned paths, and a FIFO in `/private/tmp` with
  no writer. See the link not followed, the FIFO not opened, and the
  scan finish.
- Build the base and the `homebrew` images, and record the seal's scan
  time and every file it refuses (S06-18-secret-scanner, "Open risks").

**Status:** Draft
