# Review findings of campaigns 604, 622, 720 and 792

Data for R11-review-overlap (issue 818). This branch is kept, never merged.

- `findings.json`: every posted finding of the code and security reviews of the
  campaigns' pull requests, with its round, head, reviewer, number, rating,
  severity, location, class, outcome, fix and duplicate. Bodies are cut to
  their first sentence. Some security findings are left out.
- `annot.txt`: the hand annotation (class, outcome, fix, duplicate) that
  `bin/join.py` merges into the findings.
- `reference.json`: the reference defect list, one entry per `must-fix`
  defect, applied `fold` finding and later-found defect, with its head commit
  and mechanical checks. `hand.txt` holds the checks read by hand at the head.
- `later.json`: defects that passed both reviews and were found later.
- `transcripts.json`: per reviewer agent, token usage, turn minutes and the
  locations the forked `code-review` skill reported.
- `bin/`: the scripts that fetched, parsed, joined and counted the data. Each
  says its usage at the top.
