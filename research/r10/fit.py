"""Least-squares fit of a pull request's attributed cost on its code lines.

Usage: python3 -I fit.py <perpr.json> <campaigns>
"""
import json, sys, statistics
rows = [r for r in json.load(open(sys.argv[1]))["rows"] if r["campaign"] in sys.argv[2].split(",") and r["total"] > 0]
for label, sel in (("all", rows),) + tuple((c, [r for r in rows if r["campaign"] == c]) for c in sys.argv[2].split(",")):
    x = [r["code"] for r in sel]; y = [r["total"] for r in sel]
    fit = statistics.linear_regression(x, y)
    r = statistics.correlation(x, y)
    print(label, "n", len(sel), f"cost = {fit.intercept:.2f} + {fit.slope*1000:.2f} per 1000 lines, r={r:.2f}",
          "sum", round(sum(y), 2), "lines", sum(x))
# Same for security alone, and builds alone
x = [r["code"] for r in rows]
for k in ("sec", "build", "fix", "code_review", "overhead"):
    y = [r[k] for r in rows]
    f = statistics.linear_regression(x, y)
    print(k, f"{f.intercept:.2f} + {f.slope*1000:.2f}/1000 lines", "sum", round(sum(y), 2))
