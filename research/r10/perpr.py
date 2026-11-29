"""Cost per pull request and per role, by pull request size.

Usage: python3 -I perpr.py <agents.json> <prs.json> <out.json>

Maps each agent to a pull request: a builder by the issue number in its
description and the pull request's branch, a reviewer by the pull
request number in its description, the code-review skill through its
parent reviewer. Splits every agent's calls into segments at each
message from another agent (a resume). Segment 0 of a builder is its
first build, later segments are fix rounds. Segment k of a reviewer is
its review round k+1. The lead and dispatcher are wave overhead and are
shared evenly over the wave's pull requests.
"""
import collections
import json
import re
import statistics
import sys

prs = json.load(open(sys.argv[2]))
by_num = {p["number"]: p for p in prs}
by_issue = {}
for p in prs:
    m = re.match(r"[a-z]+/(\d+)-", p["head"])
    if m:
        by_issue.setdefault(int(m.group(1)), []).append(p["number"])
    for i in p["issues"]:
        by_issue.setdefault(i, []).append(p["number"])
# Builders whose branch names another issue (by hand, from the descriptions).
MANUAL = {"Spike #262 X30 installer trust": 620, "Resume spike X30 #262": 620, "Spike #448 X31 admin channel": 619, "Resume spike X31 #448": 619, "Docs and gate for #615": 803, "Build #614 admin path": 813, "Fix #615 guest panic gate": 803,
          "Fix 633 fresh handoff EINVAL": 638, "Build #648 vmd descriptor keep": None,
          "Spike X33 restore downgrade": 802}


def segments(a):
    peers = sorted(ts for ts, k in a["boundaries"] if k.startswith("peer"))
    segs = [[] for _ in range(len(peers) + 1)]
    for c in a["calls"]:
        i = sum(1 for p in peers if c["ts"] >= p)
        segs[i].append(c)
    return [s for s in segs if s]


def pr_of(a, idx):
    d = a["description"] or ""
    if d in MANUAL:
        return MANUAL[d]
    m = re.search(r"PR #?(\d+)", d)
    if m:
        return int(m.group(1))
    m = re.search(r"#(\d+)", d)
    if m:
        n = int(m.group(1))
        cands = [x for x in by_issue.get(n, []) if by_num[x]["campaign"] == a["campaign"]]
        if cands:
            return cands[0]
    if a["role"] == "code-review skill":
        p = idx.get(a["parent"])
        return pr_of(p, idx) if p else None
    return None


def main():
    agents = json.load(open(sys.argv[1]))
    idx = {a["agent"]: a for a in agents}
    per = collections.defaultdict(lambda: collections.defaultdict(list))
    wave_prs = collections.defaultdict(set)
    overhead = collections.Counter()
    unmapped = []
    for a in agents:
        cost = sum(c["cost"] for c in a["calls"])
        if a["role"] in ("wave-lead", "dispatcher"):
            overhead[(a["campaign"], a["wave"])] += cost
            continue
        if a["role"] in ("manager", "train-reporter", "general-purpose under manager"):
            continue
        pr = pr_of(a, idx)
        if pr is None or pr not in by_num:
            unmapped.append((a["campaign"], a["wave"], a["role"], a["description"], round(cost, 2)))
            continue
        if a["wave"]:
            wave_prs[(a["campaign"], a["wave"])].add(pr)
        segs = segments(a)
        role = a["role"]
        if role in ("builder", "spike-builder"):
            per[pr]["build"].append(sum(c["cost"] for c in segs[0]) if a["wave"] else 0)
            rest = segs[1:] if a["wave"] else segs
            per[pr]["fix"] += [sum(c["cost"] for c in s) for s in rest]
            per[pr]["build_compactions"].append(len(a["compactions"]))
        elif role == "code-reviewer":
            per[pr]["code"] += [sum(c["cost"] for c in s) for s in segs]
        elif role == "code-review skill":
            per[pr]["skill"].append(cost)
        elif role == "security-reviewer":
            per[pr]["sec"] += [sum(c["cost"] for c in s) for s in segs]
        per[pr]["manager_side" if not a["wave"] else "wave_side"].append(cost)

    for k, s in wave_prs.items():
        for pr in s:
            per[pr]["overhead"].append(overhead[k] / len(s))

    rows = []
    for p in prs:
        d = per.get(p["number"], {})
        row = dict(number=p["number"], campaign=p["campaign"], code=p["code"], size=p["size"],
                   build=sum(d.get("build", [])), fix=sum(d.get("fix", [])), fix_rounds=len(d.get("fix", [])),
                   code_review=sum(d.get("code", [])) + sum(d.get("skill", [])), code_rounds=len(d.get("code", [])),
                   skill=sum(d.get("skill", [])), sec=sum(d.get("sec", [])), sec_rounds=len(d.get("sec", [])),
                   overhead=sum(d.get("overhead", [])), compactions=sum(d.get("build_compactions", [])),
                   code_round_costs=d.get("code", []), sec_round_costs=d.get("sec", []), fix_costs=d.get("fix", []),
                   manager_side=sum(d.get("manager_side", [])))
        row["total"] = row["build"] + row["fix"] + row["code_review"] + row["sec"] + row["overhead"]
        rows.append(row)
    json.dump(dict(rows=rows, unmapped=unmapped), open(sys.argv[3], "w"), indent=1)
    print("unmapped:", unmapped)
    print("pr camp code | build fix(n) | code(n) sec(n) | ovh | total cmp")
    for r in rows:
        print(r["number"], r["campaign"], r["code"], "|", round(r["build"], 2), f"{r['fix']:.2f}({r['fix_rounds']})", "|",
              f"{r['code_review']:.2f}({r['code_rounds']})", f"{r['sec']:.2f}({r['sec_rounds']})", "|",
              round(r["overhead"], 2), "|", round(r["total"], 2), r["compactions"], "mgr", round(r["manager_side"], 2))


if __name__ == "__main__":
    main()
