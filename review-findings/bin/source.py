"""Which posted code-review findings the forked code-review skill also raised.

Usage: python3 -I source.py <findings.json> <transcripts.json> [loose]

With a third argument, any line of the same file matches (an upper bound).

A posted finding counts as from the fork when a fork finding of the same
PR names the same file (by base name) within 10 lines, or the same file
when either side has no line. A location match only: the summaries are
printed for the pairs so they can be read.
"""

import collections
import json
import os.path
import re
import sys
LOOSE = len(sys.argv) > 3

findings = [x for x in json.load(open(sys.argv[1])) if x["class"] != "excluded" and x["reviewer"] == "code"]
trans = json.load(open(sys.argv[2]))
fork = collections.defaultdict(list)
for r in trans:
    for c in r["children"]:
        for f in c["findings"] or []:
            fork[r["pr"]].append(f)


def loc(s):
    m = re.search(r"([\w.@+-]+\.(?:go|swift|mdx|md|proto|json|mjs|yml|toml))(?::(\d+))?", s or "")
    return (m.group(1), int(m.group(2)) if m.group(2) else None) if m else (None, None)


tally = collections.Counter()
used = collections.defaultdict(set)
for x in findings:
    if x["pr"] not in fork:
        tally[(x["rating"], "no fork transcript")] += 1
        continue
    name, line = loc(x["loc"])
    if name is None:
        name, line = loc(x["body"])
    hit = None
    for i, f in enumerate(fork[x["pr"]]):
        fname = os.path.basename(f["file"] or "")
        if name and fname == name and (LOOSE or line is None or f["line"] is None or abs(int(f["line"]) - line) <= 10):
            hit = i
            break
    src = "fork" if hit is not None else "own"
    if hit is not None:
        used[x["pr"]].add(hit)
    x["source"] = src
    tally[(x["rating"], src)] += 1
for k in sorted(tally):
    print(k, tally[k])
forked = sum(len(v) for v in fork.values())
print("fork findings", forked, "matched to a posted finding", sum(len(v) for v in used.values()))
print("must-fix by source:")
for x in findings:
    if x["rating"] == "must-fix":
        print("  PR%d %s %s %s" % (x["pr"], x["f"], x.get("source"), x["class"]))
json.dump({f"{x['pr']} {x['f']}": x.get("source") for x in findings}, open(sys.argv[2].replace("transcripts", "source"), "w"), indent=0)
