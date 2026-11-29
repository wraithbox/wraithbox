"""Time per wave: what each pull request's agents did, and when.

Usage: python3 -I timeline.py <agents.json> <prs.json> <runs dir> <campaigns>

For each wave: its start and end from the ledger, and per pull request
the builder's first build (first to last call before the first message
from the lead), the time the pull request opened, each review round
(the reviewer's calls in one segment), each fix round, the CI runs on
its branch (created to updated), and its merge. A pull request is done
when its last agent call or CI run ends. The wave waits for the
slowest. Minutes are from the wave's start.
"""
import collections
import json
import os
import sys
from datetime import datetime

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import perpr  # noqa: E402,F401  (reuses its mapping when imported with argv set)


def t(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00")) if s else None


agents_f, prs_f, runs_dir, camps = sys.argv[1:5]
agents = json.load(open(agents_f))
prs = {p["number"]: p for p in json.load(open(prs_f))}
LEDGERS = os.path.expanduser("~/git/wraithbox/wraithbox/.scratch/campaign")
idx = {a["agent"]: a for a in agents}

summary = []
for camp in camps.split(","):
    ledger = json.load(open(os.path.join(LEDGERS, camp, "ledger.json")))
    for w in ledger["waves"]:
        t0, t1 = t(w["startedAt"]), t(w["endedAt"])
        m = lambda s: round((t(s) - t0).total_seconds() / 60) if s else None  # noqa: E731
        wa = [a for a in agents if a["campaign"] == camp and a["wave"] == w["k"]]
        lead = [a for a in wa if a["role"] == "wave-lead"]
        lead_end = max(c["ts"] for a in lead for c in a["calls"]) if lead else None
        print(f"== {camp} wave {w['k']}: {round((t1 - t0).total_seconds() / 60)} min, lead ends {m(lead_end)}, "
              f"cost {w['costUsd']:.2f}, issues {w['issues']}")
        per = collections.defaultdict(list)
        for a in wa:
            if a["role"] in ("wave-lead", "dispatcher") or not a["calls"]:
                continue
            pr = perpr.pr_of(a, idx)
            segs = perpr.segments(a)
            for i, s in enumerate(segs):
                kind = {"builder": "B", "spike-builder": "B", "code-reviewer": "C", "security-reviewer": "S",
                        "code-review skill": "k"}.get(a["role"], "?")
                if kind == "B" and i > 0:
                    kind = "F"
                per[pr].append((m(s[0]["ts"]), m(s[-1]["ts"]), kind + (str(i + 1) if kind in "CS" else "")))
        done = {}
        for pr, ev in sorted(per.items(), key=lambda kv: str(kv[0])):
            p = prs.get(pr)
            runs = []
            if p and os.path.exists(os.path.join(runs_dir, f"{pr}.json")):
                for r in json.load(open(os.path.join(runs_dir, f"{pr}.json"))):
                    if t0 <= t(r["createdAt"]) <= t1:
                        runs.append((m(r["createdAt"]), m(r["updatedAt"]), "CI" + ("x" if r["conclusion"] == "failure" else "")))
            ev = sorted(ev + runs)
            last = max(e[1] for e in ev)
            done[pr] = last
            opened = m(p["created"]) if p else None
            merged = m(p["merged"]) if p and p["merged"] and t(p["merged"]) <= t1 + (t1 - t1) else None
            print(f"  PR{pr} code={p['code'] if p else '-'} open@{opened} merged@{merged} done@{last}: "
                  + " ".join(f"{k}[{a}-{b}]" for a, b, k in ev))
        if done:
            slow = max(done.values())
            wait = sum(slow - v for v in done.values())
            summary.append((camp, w["k"], round((t1 - t0).total_seconds() / 60), m(lead_end), slow, wait, len(done)))
print("camp wave minutes lead_end slowest_done pr_minutes_waiting n")
for s in summary:
    print(*s)
