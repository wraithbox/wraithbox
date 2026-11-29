## Your lane: correctness and concurrency

Your question: does the changed code do the wrong thing on a valid
input, race, take locks in an order that can deadlock, or mishandle a
state of its protocol?

Start with the first pass below. Then check each of its candidates at
the head: read the functions each changed function calls and is called
by, and where it is cheap, show the failure with a test you write under
`.scratch/` and run with `go test -race -overlay`. A candidate that
holds goes into your answer. One that doesn't is left out. Then probe
the risks in your prompt that are tagged `correctness`.

Leave trust boundaries, missing tests, specs and rule checks to the
other lanes, unless a candidate of yours is a wrong result that only a
missing test would have shown.

{{FIRST_PASS}}
