"""Write one text bundle per PR for reading: findings, commits, re-checks.

Usage: bundle.py <gh-dir> <findings.json> <reviews.json> <outdir> [maxbody]
"""
import json
import pathlib
import sys

d = pathlib.Path(sys.argv[1])
findings = json.loads(pathlib.Path(sys.argv[2]).read_text())
reviews = json.loads(pathlib.Path(sys.argv[3]).read_text())
out = pathlib.Path(sys.argv[4])
maxbody = int(sys.argv[5]) if len(sys.argv) > 5 else 600
out.mkdir(parents=True, exist_ok=True)
for base in (604, 622, 720, 792):
    for pr in json.loads((d / f"prs-{base}.json").read_text()):
        n = pr["number"]
        lines = [f"# PR{n} {pr['title']} ({pr['state']}, +{pr['additions']}/-{pr['deletions']})",
                 "labels: " + ",".join(l["name"] for l in pr["labels"]),
                 "closes: " + ",".join(str(i["number"]) for i in pr.get("closingIssuesReferences") or []), ""]
        lines.append("## Reviews")
        for r in reviews:
            if r["pr"] == n:
                lines.append(f"- {r['reviewer']} r{r['round']} head {(r['head'] or '')[:8]} {r['submitted']} {r['verdict']} {r['model']} len={r['length']}")
                for e in r["earlier"]:
                    lines.append(f"    earlier {e[0]}: {e[1][:160]}")
        lines.append("\n## Findings")
        for f in findings:
            if f["pr"] == n:
                body = f["body"].replace("\n", " ")[:maxbody]
                lines.append(f"\n### {f['reviewer'][:3]} r{f['round']} {f['f']} · {f['rating']} · {f['severity']} · {f['loc']}\n{body}")
        lines.append("\n## Commits")
        for c in json.loads((d / f"commits-{n}.json").read_text()):
            msg = c["commit"]["message"].split("Co-Authored-By")[0].strip()
            lines.append(f"\n{c['sha'][:8]} {c['commit']['committer']['date']}\n{msg[:1500]}")
        lines.append("\n## Comments")
        for c in json.loads((d / f"comments-{n}.json").read_text()):
            b = c["body"] or ""
            if b.startswith(("re-checked", "Decision")):
                lines.append(f"\n{c['created_at']}\n{b.split('Co-Authored-By')[0].strip()[:1200]}")
        (out / f"PR{n}.txt").write_text("\n".join(lines))
print("ok")
