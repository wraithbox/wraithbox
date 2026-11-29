"""Cold calls per role: the idle gap before each, and what came before it.

Usage: python3 -I cold.py <agents.json> <campaigns>

A cold call reads less than half of its context from the cache. The gap
is the minutes since the agent's previous call. "resume" means a message
from another agent arrived in the gap.
"""
import collections
import json
import sys
from datetime import datetime


def t(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


agents = [a for a in json.load(open(sys.argv[1])) if a["campaign"] in sys.argv[2].split(",") and a["wave"]]
out = collections.defaultdict(lambda: collections.defaultdict(lambda: [0, 0.0, 0]))
gaps = collections.defaultdict(list)
for a in agents:
    peers = [b[0] for b in a["boundaries"] if b[0]]
    cs = a["calls"]
    for i, c in enumerate(cs):
        if not c["cold"] or i == 0:
            continue
        prev = cs[i - 1]["ts"]
        g = (t(c["ts"]) - t(prev)).total_seconds() / 60
        kind = "resume/notice" if any(prev < p <= c["ts"] for p in peers) else ("compaction" if any(prev < x <= c["ts"] for x in a["compactions"]) else "gap")
        b = "<5" if g < 5 else "5-60" if g < 60 else ">60"
        x = out[a["role"]][(kind, b)]
        x[0] += 1
        x[1] += c["cost"]
        x[2] += c["w5"] + c["w1h"]
        gaps[a["role"]].append(round(g, 1))
for role, d in out.items():
    print(role)
    for k, (n, cost, tok) in sorted(d.items()):
        print("   ", k, n, f"${cost:.2f}", f"{tok/1e6:.2f}M")
    print("    gaps:", sorted(gaps[role]))
