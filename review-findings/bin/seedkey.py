"""Count each seed's answer key: the reference entries of its pull
request that are present and not yet fixed at the seed's commit, plus
the findings.json entries with outcome deferred whose head is in the
seed commit's history, a duplicate pair counted once.

Usage: python3 -I seedkey.py <reference.json> <findings.json>
Run from the repository root: it calls git merge-base --is-ancestor.
"""

import json
import subprocess
import sys

SEEDS = [
    (1, 798, "38a84d8f"), (2, 722, "32771b32"), (3, 740, "1dd01357"),
    (4, 746, "4d1a491f"), (5, 804, "e63754c5"), (6, 808, "5de12735"),
    (7, 812, "08e77a6e"), (8, 814, "924df9ee"), (9, 813, "1c5a08cf"),
    (10, 739, "ea0cdb3a"), (11, 628, "68c4f856"), (12, 626, "4cf5f1de"),
]


def anc(a, b):
    """a is b or an ancestor of b."""
    if not a or not b:
        return False
    return subprocess.run(["git", "merge-base", "--is-ancestor", a, b], capture_output=True).returncode == 0


ref = json.load(open(sys.argv[1]))
fnd = json.load(open(sys.argv[2]))
for n, pr, c in SEEDS:
    # present: its head is in c's history; not fixed: its fix is not in
    # it. At a fix commit the seed's own entry comes on top of these.
    key = [e for e in ref if e["pr"] == pr and anc(e["head"], c)
           and (not e.get("fix") or not anc(e["fix"], c))]
    deferred = [x for x in fnd if x["pr"] == pr and x["outcome"] == "deferred" and anc(x["head"], c)]
    # a duplicate pair is one defect: drop the half whose partner is kept
    names = {(x["reviewer"], x["f"]) for x in deferred}
    deferred = [x for x in deferred if not (x.get("dup") and x["reviewer"] == "security"
                and ("code", "F" + x["dup"][2:]) in names)]
    print(n, pr, c, "reference", len(key), "deferred", len(deferred),
          [e["findings"][0] for e in key][:12], [f"{x['reviewer']} {x['f']}" for x in deferred])
