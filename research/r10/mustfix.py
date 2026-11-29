"""List every must-fix finding line in the reviews and comments of the
campaigns' pull requests, with its round, so repeats can be seen.

Usage: python3 -I mustfix.py <dir of gh pr view JSON files> <prs.json>

Prints, per pull request: where the finding was posted (review or
issue comment), the review's kind and round from its first line, the
finding's number and the first 70 characters of the line.
"""
import json
import os
import re
import sys

src, prs_f = sys.argv[1], sys.argv[2]
camp = {p["number"]: p["campaign"] for p in json.load(open(prs_f))}
HEAD = re.compile(r"^(Code|Security) (?:re-)?review,? round (\d+)", re.I | re.M)
FIND = re.compile(r"^\**F(\d+)\**\s*[·|-]\s*(?:\w+\s*·\s*)?`?(must-fix|fold|drop)`?", re.I | re.M)
for name in sorted(os.listdir(src)):
    d = json.load(open(os.path.join(src, name)))
    n = d["number"]
    if str(camp.get(n)) not in ("720", "792"):
        continue
    posts = [("review", r.get("body") or "") for r in d.get("reviews") or []]
    posts += [("comment", c.get("body") or "") for c in d.get("comments") or []]
    for where, body in posts:
        h = HEAD.search(body)
        for m in FIND.finditer(body):
            if m.group(2).lower() != "must-fix":
                continue
            line = body[m.start():body.find("\n", m.start())]
            kind = f"{h.group(1).lower()}{h.group(2)}" if h else "?"
            print(camp[n], n, where, kind, "F" + m.group(1), line[:70].replace("\n", " "))
