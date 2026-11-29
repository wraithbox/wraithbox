"""Join parsed review findings with the hand annotations.

Usage: python3 -I join.py <findings_raw.json> <reviews.json> <annot.txt> <out.json>

Fixes known parse quirks first:
- PR619 code round 2 restarts at F1; its F1, F2 become F11, F12.
- PR747's untitled code re-review is round 3, and its F1 becomes F6.
- A review posted both as a comment and as a review is kept once.
"""

import json
import sys


def load_annot(path):
    out = {}
    for line in open(path, encoding="utf-8"):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split()
        pr, rev, f, cls, outcome, fix, dup = parts[:7]
        note = " ".join(parts[7:])
        key = (int(pr), "code" if rev == "c" else "security", f)
        if key in out:
            raise SystemExit(f"duplicate annotation {key}")
        out[key] = {
            "class": cls,
            "outcome": outcome,
            "fix": None if fix == "-" else fix,
            "dup": None if dup == "-" else dup,
            "note": note,
        }
    return out


def fix_quirks(findings):
    seen = set()
    kept = []
    for x in findings:
        if x["pr"] == 619 and x["reviewer"] == "code" and x["round"] == 2:
            x["f"] = {"F1": "F11", "F2": "F12"}[x["f"]]
        if x["pr"] == 747 and x["reviewer"] == "code" and x["round"] is None:
            x["round"] = 3
            x["f"] = "F6"
        key = (x["pr"], x["reviewer"], x["f"])
        if key in seen:
            continue
        seen.add(key)
        kept.append(x)
    return kept


def main():
    raw, reviews_path, annot_path, out_path = sys.argv[1:5]
    findings = fix_quirks(json.load(open(raw, encoding="utf-8")))
    annot = load_annot(annot_path)
    missing = []
    for x in findings:
        key = (x["pr"], x["reviewer"], x["f"])
        a = annot.pop(key, None)
        if a is None:
            missing.append(key)
            continue
        x.update(a)
    for key in missing:
        print("not annotated:", key)
    for key in annot:
        print("annotation without finding:", key)
    json.dump(findings, open(out_path, "w", encoding="utf-8"), indent=1)
    print(len(findings), "findings written")


main()
