"""Overlap statistics over the joined findings.

Usage: python3 -I stats.py <findings.json> <reviews.json>
"""

import collections
import json
import sys

COARSE = {
    "fail-closed": "security",
    "guest-input": "security",
    "audit": "security",
    "sec-control": "security",
    "correctness": "correctness",
    "concurrency": "correctness",
    "flaky-test": "correctness",
    "test-gap": "test",
    "spec-drift": "docs",
    "evidence": "docs",
    "prose": "docs",
    "rule": "other",
    "design": "other",
}
VALID = {"fixed", "deferred"}


def key(x):
    return (x["pr"], x["reviewer"], x["f"])


def other(x):
    rev = "security" if x["reviewer"] == "code" else "code"
    return (x["pr"], rev, "F" + x["dup"][2:]) if x.get("dup") else None


def group_class(x, by, filt):
    """The class a finding counts under in the group rows.

    A shared defect (both halves of a pair pass the filter) counts under
    the code finding's class on both sides, as "Who found what" counts a
    pair. Every other finding counts under its own class.
    """
    o = by.get(other(x)) if x.get("dup") else None
    if o is not None and filt(o) and x["reviewer"] == "security":
        return o["class"]
    return x["class"]


def main():
    findings = [x for x in json.load(open(sys.argv[1])) if x["class"] != "excluded"]
    reviews = json.load(open(sys.argv[2]))
    excluded = sum(1 for x in json.load(open(sys.argv[1])) if x["class"] == "excluded")
    by = {key(x): x for x in findings}
    both = {
        pr
        for pr in {r["pr"] for r in reviews}
        if {r["reviewer"] for r in reviews if r["pr"] == pr} >= {"code", "security"}
    }
    print("excluded", excluded)
    print("PRs", len({x["pr"] for x in findings}), "with both reviews", len(both), sorted(both))

    # dup symmetry check
    for x in findings:
        o = other(x)
        if o and (o not in by or other(by[o]) != key(x)):
            print("asymmetric dup", key(x), o)

    print("\n== findings by campaign, reviewer, rating")
    c = collections.Counter((x["campaign"], x["reviewer"], x["rating"]) for x in findings)
    for k in sorted(c):
        print(k, c[k])

    print("\n== outcome by reviewer and rating")
    c = collections.Counter((x["reviewer"], x["rating"], x["outcome"]) for x in findings)
    for k in sorted(c):
        print(k, c[k])

    sub = [x for x in findings if x["pr"] in both]
    print("\n== on PRs with both reviews:", len(sub), "findings")
    pairs = sorted({tuple(sorted([key(x), other(x)])) for x in sub if x.get("dup")})
    print("matched pairs", len(pairs))
    for a, b in pairs:
        xa, xb = by[a], by[b]
        print(
            f"  PR{a[0]} code {a[2] if a[1]=='code' else b[2]} = security {b[2] if b[1]=='security' else a[2]}",
            xa["class"], xa["rating"], "/", xb["rating"], xa["outcome"],
        )
    print("\n== pairs by coarse class")
    print(collections.Counter(COARSE[by[a]["class"]] for a, b in pairs))
    print("== pairs by rating agreement")
    print(collections.Counter(tuple(sorted([by[a]["rating"], by[b]["rating"]])) for a, b in pairs))

    for scope_name, filt in [
        ("all actionable (must-fix or fold, valid)", lambda x: x["rating"] in ("must-fix", "fold") and x["outcome"] in VALID),
        ("must-fix only (rated by either)", None),
    ]:
        print("\n== capture-recapture,", scope_name)
        if filt is None:
            continue
        n = {"code": 0, "security": 0}
        m = 0
        for x in sub:
            if not filt(x):
                continue
            n[x["reviewer"]] += 1
            if x.get("dup") and x["reviewer"] == "code" and filt(by[other(x)]):
                m += 1
        n1, n2 = n["code"], n["security"]
        lp = n1 * n2 / m if m else float("inf")
        ch = (n1 + 1) * (n2 + 1) / (m + 1) - 1
        seen = n1 + n2 - m
        print(f"n_code={n1} n_sec={n2} m={m} seen={seen} LP={lp:.0f} Chapman={ch:.0f} missed_est={ch-seen:.0f}")
        for cl in ("security", "correctness", "test", "docs", "other"):
            n = {"code": 0, "security": 0}
            m = 0
            for x in sub:
                if not filt(x) or COARSE[group_class(x, by, filt)] != cl:
                    continue
                n[x["reviewer"]] += 1
                if x.get("dup") and x["reviewer"] == "code" and filt(by[other(x)]):
                    m += 1
            n1, n2 = n["code"], n["security"]
            ch = (n1 + 1) * (n2 + 1) / (m + 1) - 1
            print(f"   {cl}: n_code={n1} n_sec={n2} m={m} seen={n1+n2-m} Chapman={ch:.0f}")

    print("\n== must-fix findings")
    for x in findings:
        if x["rating"] != "must-fix":
            continue
        o = by.get(other(x)) if x.get("dup") else None
        both_flag = "both" if x["pr"] in both else "code-only-PR"
        print(
            f"  PR{x['pr']} {x['reviewer']} r{x['round']} {x['f']} {x['class']} {x['outcome']} {x['fix']}",
            both_flag,
            "dup:" + (o["reviewer"] + " " + o["f"] + " " + o["rating"]) if o else "unique",
        )

    print("\n== per class and reviewer, actionable valid, PRs with both")
    c = collections.Counter(
        (x["class"], x["reviewer"]) for x in sub if x["rating"] in ("must-fix", "fold") and x["outcome"] in VALID
    )
    for cl in sorted({k[0] for k in c}):
        print(f"  {cl}: code={c[(cl,'code')]} security={c[(cl,'security')]}")


main()
