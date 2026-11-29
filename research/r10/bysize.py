"""Typical cost of one build, one code review and one security review, by size.

Usage: python3 -I bysize.py <perpr.json> <campaigns, comma-separated>

Size is code lines changed (perpr.py, prs.py). "One code review" is a
code reviewer's first round plus its code-review skill run. A later round
is a resumed reviewer's next segment. Prints medians and ranges.
"""
import json
import statistics
import sys

rows = [r for r in json.load(open(sys.argv[1]))["rows"] if r["campaign"] in sys.argv[2].split(",")]
BUCKETS = [(0, 100), (100, 500), (500, 1500), (1500, 10**9)]


def fmt(xs):
    xs = [x for x in xs if x is not None]
    if not xs:
        return "-"
    return f"{statistics.median(xs):.2f} [{min(xs):.2f}-{max(xs):.2f}] n={len(xs)}"


for lo, hi in BUCKETS + [(0, 10**9)]:
    b = [r for r in rows if lo <= r["code"] < hi]
    print(f"--- code lines {lo}-{hi if hi < 10**9 else 'up'}: {len(b)} PRs {[r['number'] for r in b]}")
    print(" first build      ", fmt([r["build"] for r in b if r["build"]]))
    print(" fix round (each) ", fmt([x for r in b for x in r["fix_costs"]]))
    print(" fix per PR       ", fmt([r["fix"] for r in b]))
    print(" code review r1   ", fmt([r["code_round_costs"][0] + r["skill"] for r in b if r["code_round_costs"]]))
    print(" code review later", fmt([x for r in b for x in r["code_round_costs"][1:]]))
    print(" sec review r1    ", fmt([r["sec_round_costs"][0] for r in b if r["sec_round_costs"]]))
    print(" sec review later ", fmt([x for r in b for x in r["sec_round_costs"][1:]]))
    print(" sec per PR (with)", fmt([r["sec"] for r in b if r["sec_rounds"]]))
    print(" total per PR     ", fmt([r["total"] for r in b]))
    print(" sum total", round(sum(r["total"] for r in b), 2), "sum sec", round(sum(r["sec"] for r in b), 2))
