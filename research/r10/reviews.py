"""Review statistics per campaign, from prs.py's output.

Usage: python3 -I reviews.py <prs.json>

Rounds per pull request, the first-round approve rate by kind, must-fix,
fold and drop counts, and re-checks.
"""
import collections
import json
import sys

prs = json.load(open(sys.argv[1]))
by = collections.defaultdict(list)
for p in prs:
    by[p["campaign"]].append(p)
for camp in sorted(by, key=str):
    ps = by[camp]
    print(f"== {camp}: {len(ps)} PRs, merged {sum(1 for p in ps if p['merged'])}, open {sum(1 for p in ps if p['state'] == 'OPEN')}")
    for kind in ("code", "security"):
        rv = [r for p in ps for r in p["reviews"] if r["kind"] == kind]
        first = [r for r in rv if r["round"] == 1]
        appr = sum(1 for r in first if r["verdict"] == "approve")
        rounds = collections.Counter()
        for p in ps:
            k = max([r["round"] for r in p["reviews"] if r["kind"] == kind] or [0])
            rounds[k] += 1
        print(f"  {kind}: reviews {len(rv)}, first {len(first)}, first approve {appr}, "
              f"must {sum(r['must'] for r in rv)} (first {sum(r['must'] for r in first)}), "
              f"fold {sum(r['fold'] for r in rv)}, drop {sum(r['drop'] for r in rv)}, rounds per PR {dict(sorted(rounds.items()))}")
    rc = [len(p["rechecks"]) for p in ps]
    print(f"  rechecks {sum(rc)} over {sum(1 for x in rc if x)} PRs")
