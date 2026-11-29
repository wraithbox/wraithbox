# R10 campaign efficiency: scripts

The scripts behind R10-campaign-efficiency (I817). Kept, not merged.
Python 3, standard library only. Run each with `python3 -I`.

1. `inventory.py <since>` lists the Claude Code sessions of this
   repository. `proj.py` finds the project's transcript folder.
2. `extract.py <out>` writes `agents.json`: every agent of the four
   campaigns, its role, parent and API calls with their usage and cost.
3. `prs.py <dir of gh pr view JSON> <out>` writes `prs.json`: size, code
   lines, review rounds, verdicts and finding ratings per pull request.
4. `perpr.py agents.json prs.json <out>` writes `perpr.json`: cost per
   pull request by part.
5. The tables: `roles.py`, `bysize.py`, `components.py`, `cold.py`,
   `fit.py`, `reviews.py`, `ci.py`, `timeline.py`, `spawns.py`,
   `fill.py`, `gaps.py`, `refusals.py`, `errors.py`, `iso.py`,
   `reads.py`.

`prs.json` and `perpr.json` are the aggregate outputs. The transcripts,
review texts and CI logs stay on the maintainer's Mac.
