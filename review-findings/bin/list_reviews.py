"""List every review of every campaign PR: PR, round title, commit, time, length."""
import json
import pathlib
import sys

d = pathlib.Path(sys.argv[1])
for base in (604, 622, 720, 792):
    prs = json.loads((d / f"prs-{base}.json").read_text())
    for pr in sorted(prs, key=lambda p: p["number"]):
        n = pr["number"]
        revs = json.loads((d / f"reviews-{n}.json").read_text())
        coms = json.loads((d / f"comments-{n}.json").read_text())
        labels = ",".join(l["name"] for l in pr["labels"] if l["name"].startswith("comp:"))
        print(f"== {base} PR{n} {pr['state']} +{pr['additions']}/-{pr['deletions']} {labels} {pr['title']}")
        for r in revs:
            first = (r["body"] or "").split("\n")[0][:70]
            print(f"   R {r['commit_id'][:8]} {r['submitted_at']} {len(r['body'] or '')} {first}")
        for c in coms:
            first = (c["body"] or "").split("\n")[0][:70]
            print(f"   C {c['created_at']} {first}")
