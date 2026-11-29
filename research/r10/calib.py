"""Transcript cost of each wave over the ledger's cost for it.

Usage: python3 -I calib.py <agents.json> <campaigns>
"""
import collections, json, os, sys
L = os.path.expanduser("~/" + "git/wraithbox/wraithbox/.scratch/campaign")
a = json.load(open(sys.argv[1]))
c = collections.Counter()
models = collections.Counter()
for x in a:
    for k in x["calls"]:
        c[(x["campaign"], x["wave"])] += k["cost"]
        if x["role"] == "security-reviewer":
            models[(x["campaign"], k["model"])] += 1
for camp in sys.argv[2].split(","):
    for w in json.load(open(os.path.join(L, camp, "ledger.json")))["waves"]:
        t = c[(camp, w["k"])]
        print(camp, w["k"], round(t, 2), w["costUsd"], round(t / w["costUsd"], 3))
print("security reviewer calls by model:", dict(models))
