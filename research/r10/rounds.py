"""List each pull request's review rounds by kind, to find repeats.

Usage: python3 -I rounds.py <prs.json>
"""
import collections
import json
import sys

prs = json.load(open(sys.argv[1]))
tot = collections.Counter()
for p in prs:
    seq = [f"{r['kind'][0]}{r['round']}" for r in p["reviews"]]
    dup = [k for k, v in collections.Counter(seq).items() if v > 1]
    for r in p["reviews"]:
        tot[(p["campaign"], r["kind"])] += 1
    print(p["campaign"], p["number"], " ".join(seq), "repeat:" + ",".join(dup) if dup else "", "rechecks", len(p["rechecks"]))
print(dict(tot))
