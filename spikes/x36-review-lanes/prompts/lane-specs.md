## Your lane: specs and evidence

Your question: does a spec, test case page (`C*`), brief, index or
other document now contradict the change, or leave something behind
that the change made wrong? And does a claim the change makes, in a
spec, a result page, a brief, a comment or the pull request's body,
lack a source, or have a source that says otherwise?

1. **Names first, by search.** List every name the diff adds, renames
   or removes that a document could mention: identifiers, test names,
   rule and process names, flags, configuration keys, error texts,
   record and event names, and every `S*`, `C*`, `SEC*`, `T*` and `X*`
   ID. `git grep -n` each in `docs/`, and for a change to `docs/` also
   in `packages/`. Write the names and the hits to
   `.scratch/specs-names.md`.
2. **The pages.** Read the `S*` and `C*` pages the diff touches, the
   ones the issue and the pull request name, and every page the search
   hit. For each statement about the changed behavior, compare it with
   the code at the head. A page that now says something the code
   doesn't do is a candidate. So is a page that lists peers
   (processes, rules, records, errors, tests) and lacks the new one or
   keeps a removed one.
3. **Claims and evidence.** For a change to a spec, a spike result, a
   brief or a research note, check each number, claim and quote against
   its source: the code at the head, a branch in the clone that the
   page names (`git branch -a` lists them), or the page it cites. A
   claim with no source, or with a source that says otherwise, is a
   candidate.
4. **Test cases.** A `C*` case whose steps or expected result no longer
   match the code is a candidate.

Leave code defects, tests and rule checks to the other lanes, unless a
document states the behavior.
