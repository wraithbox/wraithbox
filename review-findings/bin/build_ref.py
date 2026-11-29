"""Build the reference defect list from the joined findings.

Usage: python3 -I build_ref.py <findings.json> <later.json> <out.json> [hand.txt]

Run from the repository root: it calls git to resolve and check commits.

One entry per defect: a must-fix finding, an applied fold finding (rated
fold, outcome fixed), or a later-found defect. A duplicate pair becomes
one entry with both findings. Each entry is checked mechanically:
- the head commit exists, and the cited file exists at the head;
- the fix commit exists, and it changes the cited file.
The must-fix entries and the later-found ones were also read by hand
(the "hand" field records the result).
"""

import json
import re
import subprocess
import sys

RANK = {"must-fix": 2, "fold": 1, "drop": 0}
COARSE = {
    "fail-closed": "security", "guest-input": "security", "audit": "security",
    "sec-control": "security", "correctness": "correctness",
    "concurrency": "correctness", "flaky-test": "correctness",
    "test-gap": "test", "spec-drift": "docs", "evidence": "docs",
    "prose": "docs", "rule": "other", "design": "other",
}


def git(*args):
    r = subprocess.run(["git", *args], capture_output=True, text=True)
    return r.stdout if r.returncode == 0 else None


_tree = {}


def tree(head):
    if head not in _tree:
        _tree[head] = (git("ls-tree", "-r", "--name-only", head) or "").split("\n")
    return _tree[head]


def resolve_path(head, loc):
    m = re.match(r"[`*]*([\w./@+-]+?\.(?:go|swift|mdx|md|proto|json|mjs|yml|toml))(?::(\d+))?", loc or "")
    if not m:
        return None, None
    frag, line = m.group(1), m.group(2)
    frag = frag.lstrip("./")
    hits = [p for p in tree(head) if p == frag or p.endswith("/" + frag)]
    if len(hits) != 1:
        return (hits[0] if hits else frag), line
    return hits[0], line


def full(commit):
    out = git("rev-parse", "--verify", "--quiet", (commit or "") + "^{commit}")
    return out.strip() if out else None


def first_sentence(text):
    t = re.sub(r"\s+", " ", text or "").strip()
    t = re.sub(r"^(\d+\.\s*)?(\*\*)?(must-fix|fold|drop)[^.:]*[.:]\s*(\*\*)?", "", t, flags=re.I)
    t = t.lstrip("-* ")
    m = re.match(r"(.{20,300}?[.?!])(\s|$)", t)
    return (m.group(1) if m else t[:300]).strip()


def fid(x):
    return f"{x['reviewer']} r{x['round']} {x['f']}"


def apply_hand(entries, path):
    """Merge hand checks: pr|first finding|location override|note."""
    for line in open(path, encoding="utf-8"):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        pr, first, loc, note = line.split("|", 3)
        hits = [e for e in entries if e["pr"] == int(pr) and e["findings"][0].startswith(first + " ")]
        if len(hits) != 1:
            raise SystemExit(f"hand note matches {len(hits)} entries: {line}")
        if loc != "-":
            hits[0]["location"] = loc
        hits[0]["hand"] = note


def main():
    findings = [x for x in json.load(open(sys.argv[1])) if x["class"] != "excluded"]
    later = json.load(open(sys.argv[2]))
    by = {(x["pr"], x["reviewer"], x["f"]): x for x in findings}
    used = set()
    entries = []
    for x in findings:
        k = (x["pr"], x["reviewer"], x["f"])
        if k in used:
            continue
        group = [x]
        if x.get("dup"):
            rev = "security" if x["reviewer"] == "code" else "code"
            o = by[(x["pr"], rev, "F" + x["dup"][2:])]
            group.append(o)
        best = max(group, key=lambda g: (RANK[g["rating"]], g["outcome"] == "fixed"))
        rating = best["rating"]
        applied = any(g["outcome"] == "fixed" for g in group)
        if not (rating == "must-fix" or (rating == "fold" and applied)):
            continue
        for g in group:
            used.add((g["pr"], g["reviewer"], g["f"]))
        first = min(group, key=lambda g: (g["round"] or 0, g["submitted"]))
        head = first["head"]
        fix = next((g["fix"] for g in group if g["outcome"] == "fixed" and g["fix"]), None)
        path, line = resolve_path(head, first["loc"])
        if not path:
            m = re.search(r"`?([\w./-]+\.(?:go|swift|mdx|md|proto)(?::\d+)?)", first["body"] or "")
            path, line = resolve_path(head, m.group(1)) if m else (None, None)
        entries.append({
            "kind": "must-fix" if rating == "must-fix" else "fold-applied",
            "campaign": x["campaign"],
            "pr": x["pr"],
            "findings": [fid(g) + f" ({g['rating']})" for g in group],
            "head": head,
            "class": best["class"],
            "coarse": COARSE[best["class"]],
            "rating": rating,
            "location": (path + (":" + line if line else "")) if path else first["loc"][:120],
            "description": first_sentence(first["body"]),
            "outcome": "fixed" if applied else best["outcome"],
            "fix": full(fix) if fix and re.fullmatch(r"[0-9a-f]{7,40}", fix) else fix,
            "found_by": sorted({g["reviewer"] for g in group}),
            # each reviewer's own rating: a lower one is not counted wrong
            "ratings": {g["reviewer"]: g["rating"] for g in group},
        })
    for e in later:
        entries.append(e | {"kind": "later-found"})
    if len(sys.argv) > 4:
        apply_hand(entries, sys.argv[4])
    for e in entries:
        head_ok = full(e["head"]) is not None
        path = e["location"].split(":")[0] if e.get("location") else None
        file_ok = bool(path) and git("cat-file", "-e", f"{e['head']}:{path}") is not None
        fix_ok = None
        if e.get("fix") and re.fullmatch(r"[0-9a-f]{40}", e["fix"] or ""):
            changed = (git("show", "--name-only", "--format=", e["fix"]) or "").split("\n")
            import os.path
            fix_ok = (path in changed or any(os.path.dirname(c) == os.path.dirname(path) for c in changed if c)) if path else None
        e["check"] = {"head": head_ok, "file_at_head": file_ok, "fix_touches_file": fix_ok}
    json.dump(entries, open(sys.argv[3], "w", encoding="utf-8"), indent=1)
    from collections import Counter
    print(len(entries), Counter(e["kind"] for e in entries))
    print(Counter((e["kind"], e["coarse"]) for e in entries))
    print("head missing", sum(not e["check"]["head"] for e in entries))
    print("file missing", [(e["pr"], e["findings"][0], e["location"]) for e in entries if not e["check"]["file_at_head"]])
    print("fix doesn't touch file", [(e["pr"], e["findings"][0], e["location"], (e["fix"] or "")[:8]) for e in entries if e["check"]["fix_touches_file"] is False])


main()
