## Your lane: tests

Your question: does each new check have a test that feeds it a
violation, does each new parser of guest bytes have a fuzz target, and
do the tests the diff adds or changes wait for the right thing?

1. **Checks.** List each place the diff adds or changes a refusal, a
   limit, a validation or an error path. Find the test that feeds it a
   violation and sees it refuse. A check with no such test is a
   candidate.
2. **Parsers.** List each new parser of bytes from the guest or from a
   less trusted process. Each needs a fuzz target (`func Fuzz...`). A
   parser without one is a candidate.
3. **Timing.** Read each test the diff adds or changes. Does it wait for
   the event it means, or for time: a sleep, a deadline that a loaded CI
   machine can miss, an order between goroutines or processes that
   nothing enforces, a full socket buffer taken as a sign that the
   other side has read?
4. **Run them.** Run the tests the diff adds or changes, in
   `packages/wraithbox-go`, with
   `go test -race -count=5 -run '<names>' ./<package>/`, and run the
   `test` tasks of `mise` for the areas the diff touches
   (`docs/agents/working.md`, "Area"). Report each failure, and each
   test that passes only some of the time, as a candidate with its
   output.
5. **Removed tests.** A test the diff deletes or weakens without a
   replacement that covers the same case is a candidate.

Leave the code's own defects, boundaries, specs and rule checks to the
other lanes.
