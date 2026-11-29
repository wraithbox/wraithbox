"""Per pull request: size, review rounds, verdicts and finding ratings.

Usage: python3 -I prs.py <dir of gh pr view JSON files> <out.json>

Size is additions plus deletions. "Code lines" leave out Markdown, MDX,
the word lists and generated JSON. A review is a posted review whose
first line names its kind and round, as the coordinator posts them.
A finding is a line that opens `F<k> · <rating> ·`.
"""
import json
import os
import re
import sys

src, out = sys.argv[1], sys.argv[2]
HEAD = re.compile(r"^(Code|Security) (?:re-)?review,? round (\d+)", re.I | re.M)
FIND = re.compile(r"^\**F(\d+)\**\s*[·|-]\s*(?:\w+\s*·\s*)?`?(must-fix|fold|drop)`?", re.I | re.M)
VERD = re.compile(r"Verdict:\s*\**\s*(approve|needs changes)", re.I)
NONCODE = re.compile(r"\.(md|mdx|svg)$|cspell-words\.txt$|accept\.txt$|github-refs\.json$")

rows = []
for name in sorted(os.listdir(src)):
    d = json.load(open(os.path.join(src, name)))
    files = d.get("files") or []
    code = sum(f["additions"] + f["deletions"] for f in files if not NONCODE.search(f["path"]))
    reviews = []
    for r in d.get("reviews") or []:
        body = r.get("body") or ""
        h = HEAD.search(body[:200])
        if not h:
            continue
        ratings = [m.group(2).lower() for m in FIND.finditer(body)]
        v = VERD.search(body)
        reviews.append(dict(kind=h.group(1).lower(), round=int(h.group(2)), at=r["submittedAt"],
                            verdict=v.group(1).lower() if v else None,
                            must=ratings.count("must-fix"), fold=ratings.count("fold"),
                            drop=ratings.count("drop")))
    rechecks = [c["createdAt"] for c in d.get("comments") or [] if (c.get("body") or "").lower().startswith("re-checked")]
    camp = re.search(r"^Campaign: #(\d+)", d.get("body") or "", re.M)
    rows.append(dict(
        number=d["number"], title=d["title"], campaign=camp.group(1) if camp else None,
        base=d["baseRefName"], head=d["headRefName"], state=d["state"],
        created=d["createdAt"], merged=d.get("mergedAt"), closed=d.get("closedAt"),
        size=d["additions"] + d["deletions"], code=code, files=d["changedFiles"],
        commits=len(d.get("commits") or []), labels=[l["name"] for l in d.get("labels") or []],
        issues=[i["number"] for i in d.get("closingIssuesReferences") or []],
        reviews=reviews, rechecks=rechecks,
    ))
json.dump(rows, open(out, "w"), indent=1)
for r in rows:
    rv = " ".join(f"{x['kind'][0]}{x['round']}:{(x['verdict'] or '?')[:2]}/m{x['must']}f{x['fold']}d{x['drop']}" for x in r["reviews"])
    print(r["campaign"], r["number"], r["state"][:6], r["base"], f"size={r['size']} code={r['code']} files={r['files']} commits={r['commits']}", rv, f"rechk={len(r['rechecks'])}")
