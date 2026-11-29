"""Split each role's cost into cache writes, cache reads, output and input.

Usage: python3 -I components.py <agents.json> <campaigns, comma-separated>
"""
import collections
import json
import sys

sys.path.insert(0, __import__("os").path.dirname(__import__("os").path.abspath(__file__)))
from extract import PRICES  # noqa: E402

agents = [a for a in json.load(open(sys.argv[1])) if a["campaign"] in sys.argv[2].split(",") and a["wave"]]
t = collections.defaultdict(collections.Counter)
for a in agents:
    for c in a["calls"]:
        p = PRICES.get(c["model"])
        if not p:
            continue
        x = t[a["role"]]
        x["write"] += (c["w5"] * p["w5"] + c["w1h"] * p["w1h"]) / 1e6
        x["read"] += c["read"] * p["hit"] / 1e6
        x["out"] += c["out"] * p["out"] / 1e6
        x["inp"] += c["inp"] * p["inp"] / 1e6
        x["out_tok"] += c["out"]
        x["calls"] += 1
        x["ctx"] += c["ctx"]
for role, x in sorted(t.items(), key=lambda kv: -sum(v for k, v in kv[1].items() if k in ("write", "read", "out", "inp"))):
    tot = x["write"] + x["read"] + x["out"] + x["inp"]
    print(f"{role:22} ${tot:7.2f} write {x['write']/tot:4.0%} read {x['read']/tot:4.0%} out {x['out']/tot:4.0%} "
          f"calls {x['calls']:5} out/call {x['out_tok']/x['calls']:6.0f} ctx/call {x['ctx']/x['calls']/1000:5.0f}k")
