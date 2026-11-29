"""Minutes between one wave's end and the next one's start, per campaign.

Usage: python3 -I gaps.py <campaigns>
"""
import json, os, sys
from datetime import datetime
L = os.path.expanduser("~/" + "git/wraithbox/wraithbox/.scratch/campaign")
t = lambda s: datetime.fromisoformat(s.replace("Z", "+00:00"))
for c in sys.argv[1].split(","):
    w = json.load(open(os.path.join(L, c, "ledger.json")))["waves"]
    active = sum((t(x["endedAt"]) - t(x["startedAt"])).total_seconds() for x in w) / 60
    gaps = [round((t(b["startedAt"]) - t(a["endedAt"])).total_seconds() / 60) for a, b in zip(w, w[1:])]
    span = (t(w[-1]["endedAt"]) - t(w[0]["startedAt"])).total_seconds() / 60
    print(c, "waves", round(active), "min; gaps", gaps, "; span", round(span))
