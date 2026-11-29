"""The security reviewer's shift between today-1 and today-2, looked at
without a new session.

    python3 -I shift.py > results/shift.md

For each of the five pull requests that ran twice: what each run found,
by both judges, the size of the pool each judging saw, and for each
reference entry only one run found, how the other run's findings in the
same file were judged. Reads only: no session, no network.
"""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import x34  # noqa: E402

JUDGES = (x34.DEFAULT_JUDGE, "claude-sonnet-5-5-medium")
NOISE_PRS = (734, 740, 799, 804, 812)
REVIEW = sys.argv[1] if len(sys.argv) > 1 else "security"


def path_of(loc):
    return (loc or "").split(":")[0].strip("` ")


def pair(jname, pr):
    rs = {r["label"]: r for r in x34.all_runs(jname)
          if r["pr"] == pr and r["review"] == REVIEW and not r["void"] and r["label"] in ("today-1", "today-2")}
    return rs.get("today-1"), rs.get("today-2")


def found(r):
    return set(x34.score_run(r)["found"])


def overview():
    print(f"# {REVIEW}: today-1 against today-2\n")
    print("| PR | Judge | today-1 found | today-2 found | only today-1 | only today-2 | "
          "pool size seen, today-1 / today-2 |")
    print("|---|---|---|---|---|---|---|")
    tot = {}
    for pr in NOISE_PRS:
        for jname in JUDGES:
            a, b = pair(jname, pr)
            fa, fb = found(a), found(b)
            t = tot.setdefault(jname, [0, 0, 0, 0])
            for i, v in enumerate((len(fa), len(fb), len(fa - fb), len(fb - fa))):
                t[i] += v
            print(f"| PR{pr} | {jname} | {len(fa)} | {len(fb)} | {len(fa - fb)} | {len(fb - fa)} | "
                  f"{a['judge']['pool_size']} / {b['judge']['pool_size']} |")
    for jname, t in tot.items():
        print(f"| all | {jname} | {t[0]} | {t[1]} | {t[2]} | {t[3]} | |")
    print(f"\n### Findings and verdicts, judged by {x34.DEFAULT_JUDGE}\n")
    print("| Label | Findings | Reference entries found | Pool entries found | New, valid | New, invalid | Duplicate |")
    print("|---|---|---|---|---|---|---|")
    for i, label in enumerate(("today-1", "today-2")):
        c = [0] * 6
        for pr in NOISE_PRS:
            r = pair(x34.DEFAULT_JUDGE, pr)[i]
            s = x34.score_run(r)
            vals = (s["findings"], len(s["found"]), len(s["pool_found"]), len(s["new_valid"]),
                    len(s["new_invalid"]), s["duplicates"])
            c = [x + y for x, y in zip(c, vals)]
        print(f"| {label} | " + " | ".join(map(str, c)) + " |")


def detail():
    jname = x34.DEFAULT_JUDGE
    print(f"\n## Entries only one run found, judged by {jname}\n")
    print("For each, the other run's findings in the same file and how the judge called them.\n")
    for pr in NOISE_PRS:
        a, b = pair(jname, pr)
        fa, fb = found(a), found(b)
        key = {e["id"]: e for e in a["judge"]["key"] if e["source"] != "pool"}
        for only, finder, other in ((fa - fb, a, b), (fb - fa, b, a)):
            for i in sorted(only):
                e = key[i]
                p = path_of(e["location"])
                vs = {v["f"]: v for v in other["judge"]["verdicts"]}
                same = [f for f in other["findings"] if p and path_of(f["loc"]) == p]
                calls = ", ".join(f"{f['f']} {vs.get(f['f'], {}).get('verdict')}"
                                  + (f" {vs[f['f']].get('key_id')}" if vs.get(f['f'], {}).get('key_id') else "")
                                  for f in same) or "no finding in that file"
                print(f"- PR{pr}, found only by {finder['label']}: {i} ({e['coarse']}, {e['rating']}). "
                      f"{other['label']} in `{p}`: {calls}.")


def sonnet_agrees():
    """Whether the other judge finds the same one-sided entries."""
    print("\n## The same entries under the other judge\n")
    for pr in NOISE_PRS:
        o = [found(r) for r in pair(JUDGES[0], pr)]
        s = [found(r) for r in pair(JUDGES[1], pr)]
        print(f"- PR{pr}: only today-2 by {JUDGES[0]}: {sorted(o[1] - o[0])}. "
              f"By {JUDGES[1]}: {sorted(s[1] - s[0])}. Only today-1 by {JUDGES[0]}: {sorted(o[0] - o[1])}, "
              f"by {JUDGES[1]}: {sorted(s[0] - s[1])}.")


if __name__ == "__main__":
    overview()
    detail()
    sonnet_agrees()
