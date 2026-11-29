"""today-1: misses of both reviewers together, extra finds, rating differences by direction."""
import sys
from collections import Counter

sys.path.insert(0, sys.argv[1])
import x34  # noqa: E402

ORDER = {"drop": 0, "fold": 1, "must-fix": 2}
rows = [(r, x34.score_run(r)) for r in x34.all_runs() if r["label"] == "today-1"]
total_review = sum(r["cost_usd"] for r in x34.load_runs())
print("review $ all runs", round(total_review, 2))
print("\n## Missed by both reviewers\n")
for pr in sorted({r["pr"] for r, _ in rows}):
    rs = [x for x in rows if x[0]["pr"] == pr]
    found = set()
    key = {}
    for r, s in rs:
        found |= set(s["found"])
        key |= {e["id"]: (e, r["head"]) for e in r["judge"]["key"] if e["source"] != "pool"}
    for i, (e, head) in key.items():
        if i not in found:
            print(f"| PR{pr} | {i} | {e['coarse']} | {e['rating']} | {x34.loc_link(head, e['location'])} |")
print("\n## Extra finds (new and valid)\n")
for r, s in sorted(rows, key=lambda x: (x[0]["pr"], x[0]["review"])):
    v = {x["f"]: x for x in r["judge"]["verdicts"]}
    for f in r["findings"]:
        if f["f"] in s["new_valid"]:
            print(f"| PR{r['pr']} | {r['review']} | {f['f']} | {v[f['f']]['class']} | {f['rating']} | "
                  f"{v[f['f']]['confidence']} | {x34.loc_link(r['head'], f['loc'])} |")
print("\n## Rating differences\n")
c = Counter()
for r, s in rows:
    for d in s["rating_diff"]:
        _, rest = d.split(": replay ", 1)
        mine, theirs = rest.split(", ")
        who, orig = theirs.split(" ")
        if orig not in ORDER or mine not in ORDER:
            c[f"{r['review']} a rating is missing: {d}"] += 1
        elif ORDER[mine] > ORDER[orig]:
            c[f"{r['review']} replay higher than original {who}"] += 1
        else:
            c[f"{r['review']} replay lower than original {who}"] += 1
        c[f"{mine} vs {orig}"] += 1
for k, n in sorted(c.items()):
    print(k, n)
print("matched findings", sum(1 for r, s in rows for v in r["judge"]["verdicts"] if v["verdict"] == "match"))
