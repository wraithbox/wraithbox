"""Cost by role and campaign, from extract.py's output.

Usage: python3 -I roles.py <agents.json>

A builder's first build is every call before the first message from
another agent. Its fix rounds are the calls after. The cache-read share
is cache reads over all input tokens (input, writes and reads). A cold
call reads less than half of its context from the cache.
"""
import bisect
import collections
import json
import sys

rows = json.load(open(sys.argv[1]))


def split(r):
    """Calls before and after the first message from another agent."""
    peers = sorted(ts for ts, k in r["boundaries"] if k.startswith("peer"))
    if not peers or r["role"] not in ("builder", "spike-builder", "researcher"):
        return r["calls"], []
    first = peers[0]
    return [c for c in r["calls"] if c["ts"] < first], [c for c in r["calls"] if c["ts"] >= first]


def acc():
    return collections.Counter()


def add(a, calls):
    for c in calls:
        a["cost"] += c["cost"]
        a["calls"] += 1
        a["inp_all"] += c["ctx"]
        a["read"] += c["read"]
        a["out"] += c["out"]
        if c["cold"]:
            a["cold"] += 1
            a["cold_tokens"] += c["w5"] + c["w1h"] + c["inp"]
            a["cold_cost"] += c["cost"]


table = collections.defaultdict(acc)
agents = collections.defaultdict(set)
for r in rows:
    camp = r["campaign"]
    if r["wave"] == 0:
        role = "manager (interactive)" if r["role"] == "manager" else r["role"] + " (manager's)"
    else:
        role = r["role"]
    if role == "builder":
        first, fix = split(r)
        add(table[(camp, "builder: first build")], first)
        add(table[(camp, "builder: fix rounds")], fix)
        agents[(camp, "builder: first build")].add(r["agent"])
        if fix:
            agents[(camp, "builder: fix rounds")].add(r["agent"])
    else:
        add(table[(camp, role)], r["calls"])
        agents[(camp, role)].add(r["agent"])

camps = ["604", "622", "720", "792"]
roles = sorted({k[1] for k in table})
print("role | " + " | ".join(camps) + " | all")
for role in roles:
    cells = []
    tot = acc()
    for c in camps:
        a = table.get((c, role))
        if a:
            tot.update(a)
            cells.append(f"{a['cost']:.2f} ({len(agents[(c, role)])})")
        else:
            cells.append("-")
    share = tot["read"] / tot["inp_all"] if tot["inp_all"] else 0
    print(f"{role} | " + " | ".join(cells) + f" | {tot['cost']:.2f} read={share:.0%} cold={tot['cold']} coldtok={tot['cold_tokens']/1e6:.1f}M coldcost={tot['cold_cost']:.2f} calls={tot['calls']}")
for c in camps:
    t = sum(a["cost"] for (cc, _), a in table.items() if cc == c)
    w = sum(a["cost"] for (cc, role), a in table.items() if cc == c and "manager" not in role and "(manager's)" not in role)
    print(c, "total", round(t, 2), "waves", round(w, 2))
