## First pass

Run this pass yourself, in this session, before you probe anything
else. Don't start an agent for it and don't call a skill. It takes the
diff in `.scratch/review.diff` and ends with a list of candidates in
`.scratch/first-pass.md`.

Read the diff once from end to end with the pull request's body and
the issue, so you know what the change is meant to do. Then go over it
once for each of the six angles below, one after the other. Each
angle notes candidates: the `file:line`, what goes wrong, and the
input, state or timing that makes it go wrong. Note a candidate as soon
as you can name how it fails. Don't talk yourself out of one here: the
steps after this pass decide which candidates become findings, and a
candidate dropped here is a defect nobody looks at again.

1. **Each changed line.** Go hunk by hunk, and read the whole function
   around each hunk: an unchanged line in a changed function is in
   scope. For each line, ask which input, state, ordering or platform
   makes it wrong. Look for a condition the wrong way round, a bound
   off by one, a nil, zero or empty value, an error dropped or turned
   into success, a value taken from the wrong variable, an integer that
   overflows or truncates, and a length used before it is checked.
2. **What the change takes away.** For each line the diff deletes or
   replaces, say what it guaranteed: a check, an error path, a limit, a
   log or audit record, a test case. Then find where the new code
   guarantees the same. If nothing does, that is a candidate.
3. **Callers and callees.** For each function, method or type the diff
   changes, find its callers with `git grep` and read them. A caller
   breaks when the change adds a precondition, returns or fails
   differently, reorders its side effects, or starts to block. Then the
   other way: does the changed code call something while holding a
   lock, after a close, or before the setup the callee needs?
4. **Failure paths.** Follow every error return, early exit, timeout,
   cancellation and shutdown that the change adds or touches. A refusal
   must stay a refusal on that path (fail closed). Every resource must
   be closed and every goroutine must end. The record or log line the
   event needs must still be written, once, for the right process or
   session, and before the state it describes is gone.
5. **Shared state and order.** List what the change shares between
   goroutines, processes or callbacks: fields under a mutex, channels,
   maps, files, sockets. For each, find who writes it, who reads it,
   and under which lock. Look for a read outside the lock, a lock held
   across a blocking call, two locks taken in different orders, a
   channel closed twice or written after close, and a notice that can
   arrive before the state it announces.
6. **Names the change adds, renames or removes.** List the identifiers,
   test names, rule and process names, flags, configuration keys,
   error texts and `S*`, `C*` and `SEC*` IDs that the diff adds, renames
   or removes. `git grep` each one in `docs/` and in the code. A spec,
   test case page, brief or comment that still describes the old
   behavior is a candidate. So is a list of peers in a spec (processes,
   rules, records, errors) that now lacks the new one.

Then pool the candidates and merge the ones that are the same defect:
the same cause in the same code, so one fix fixes both. Write
`.scratch/first-pass.md` with one line per candidate, the most serious
first: `file:line`, the angle that found it, and the failure in one
sentence. Keep every candidate with a concrete failure. Most diffs give
between 4 and 12.
