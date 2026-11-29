"""CI runs of the campaigns' pull requests and trains: durations, failures, reruns.

Usage: python3 -I ci.py <runs dir> <jobs dir> <prs.json>

A run's wall time is its creation to its last update. A job's time is
its start to its completion. A rerun is a run whose attempt is above 1.
"""
import collections
import json
import os
import statistics
import sys
from datetime import datetime


def t(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00")) if s else None


runs_dir, jobs_dir, prs_file = sys.argv[1:4]
prs = {str(p["number"]): p for p in json.load(open(prs_file))}
camp_of = {}
for name in os.listdir(runs_dir):
    key = name[:-5]
    camp = key.split("-")[1] if key.startswith("train") else prs[key]["campaign"]
    for r in json.load(open(os.path.join(runs_dir, name))):
        camp_of[r["databaseId"]] = (camp, key)

stats = collections.defaultdict(collections.Counter)
jobtimes = collections.defaultdict(list)
walls = collections.defaultdict(list)
fails = collections.defaultdict(collections.Counter)
failed_runs = []
for name in os.listdir(jobs_dir):
    rid = int(name[:-5])
    d = json.load(open(os.path.join(jobs_dir, name)))
    camp, key = camp_of[rid]
    s = stats[(camp, "train" if key.startswith("train") else "pr")]
    s["runs"] += 1
    s["attempts>1"] += d["attempt"] > 1
    s["extra attempts"] += d["attempt"] - 1
    s[d["conclusion"] or "none"] += 1
    w = (t(d["updatedAt"]) - t(d["createdAt"])).total_seconds() / 60
    if d["conclusion"] in ("success", "failure"):
        walls[(camp, "train" if key.startswith("train") else "pr")].append(w)
    for j in d["jobs"]:
        if j.get("startedAt") and j.get("completedAt") and j["conclusion"] in ("success", "failure"):
            jt = (t(j["completedAt"]) - t(j["startedAt"])).total_seconds() / 60
            if jt >= 0:
                jobtimes[j["name"]].append(jt)
        if j["conclusion"] == "failure":
            fails[camp][j["name"]] += 1
            failed_runs.append((camp, key, rid, d["attempt"], j["name"], d["createdAt"]))
for k in sorted(stats):
    print(k, dict(stats[k]))
for c in sorted(walls):
    w = walls[c]
    print(c, "run wall minutes median", round(statistics.median(w), 1), "max", round(max(w), 1), "n", len(w))
print("job minutes (median, p90, max, n):")
for name, xs in sorted(jobtimes.items(), key=lambda kv: -statistics.median(kv[1])):
    xs = sorted(xs)
    if statistics.median(xs) < 0.5:
        continue
    p90 = xs[max(0, int(len(xs) * 0.9) - 1)]
    print(f"  {name[:50]:50} {statistics.median(xs):5.1f} {p90:5.1f} {xs[-1]:5.1f} {len(xs)}")
for c in sorted(fails):
    print(c, "failed jobs:", dict(fails[c]))
print("failed runs:")
for f in sorted(failed_runs):
    print("  ", f)
