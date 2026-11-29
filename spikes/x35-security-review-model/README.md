# X35-security-review-model spike

Throwaway code for X35-security-review-model (#824): can a cheaper
security reviewer than today's Fable 5.2 at high keep its findings? The
runs and judgings come from the X34-review-replay tool
(`../x34-review-replay/x34.py`), with the setups
`setups/sec-opus-high.json` and `setups/sec-fable-medium.json` and the
lists `lists/x35-1.txt` and `lists/today-2-rest.txt` there.

`x35.py` reads the runs and judgings in `X34_HOME` and prints the tables
for the result page. It starts no session, uses no network, and writes
nothing to `X34_HOME`.

| Command | What it prints |
|---|---|
| `python3 -I x35.py > results/tables-opus.md` | the tables, judged by Opus 5.5 at medium |
| `python3 -I x35.py claude-sonnet-5-5-medium > results/tables-sonnet.md` | the scorecard and noise, judged by Sonnet 5.5, as a cross-check |
| `python3 -I x35.py --read <label> > ../../.scratch/x35-read-<label>.md` | every finding of a label with its verdict, for reading by hand |

The `--read` output quotes review text, so it goes to `.scratch/` and
never into git. The public tables withhold one finding whose reviewer
asked for private handling, and drop tool versions from location cells.

Labels: `today-1` and `today-2` are today's setup run twice,
`opus-high-1` is Opus 5.5 at high, and `fable-medium-1` is Fable 5.2 at
medium, each once, over the nine pull requests of X34-review-replay.
