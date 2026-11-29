"""Parse the findings out of every review of the campaign PRs.

Usage: parse_findings.py <gh-dir> <findings.json> <reviews.json>

Reviews are PR reviews, or issue comments, whose first line starts with
`Code review` or `Security review`. A finding opens with a header line
`F<k> · <rating> · <file:line>` (code) or
`F<k> · <severity> · <rating> · <file:line>` (security). Campaign 604
used a numbered list, `1. **fold.** ...`, which gets `F<k>` = item
number. The text up to the next header or a closing section is its body.
"""
import json
import pathlib
import re
import sys

d = pathlib.Path(sys.argv[1])
HDR = re.compile(r"^[#*\s>-]*\**(F\d+)\**\s*·\s*(.+?)$")
LIST = re.compile(r"^(\d+)\.\s+(?:\*\*(.+?)\*\*)?(.*)$")
RATINGS = ("must-fix", "fold", "drop")
SEVS = ("critical", "high", "medium", "low")
STOP = re.compile(
    r"^[#*\s]*(Branch:|Verdict:|Earlier findings|Not covered|Parts of the scope|"
    r"Scope not covered|What I did not cover|Fold findings that need|Risks from the prompt|"
    r"Co-Authored-By|Probes|## )", re.I)


def find_rating(text):
    low = text.lower()
    for r in RATINGS:
        if re.search(r"(?<![\w-])" + re.escape(r) + r"(?![\w-])", low):
            return r
    return None


def find_sev(text):
    low = text.lower()
    for s in SEVS:
        if re.search(r"\b" + s + r"\b", low):
            return s
    return None


def review_head(body, commit_id):
    if commit_id:
        return commit_id
    m = re.search(r"\bat ([0-9a-f]{8,40})\b", body)
    return m.group(1) if m else None


def round_of(first, body):
    m = re.search(r"round (\d+)", first)
    if m:
        return int(m.group(1))
    return None


def model_of(body):
    m = re.search(r"Assisted-by: Claude:(\S+)", body)
    return m.group(1) if m else None


def parse(body, meta, out):
    lines = body.split("\n")
    cur = None
    list_mode = not any(HDR.match(l) and "·" in l for l in lines)
    in_findings = not list_mode
    section = None
    for ln in lines:
        hm = re.match(r"^#+\s*(.*)$", ln) if list_mode else None
        if hm:
            t = hm.group(1).lower()
            if t.startswith(("findings", "new findings", "must-fix", "fold", "drop")):
                in_findings = True
                section = find_rating(t)
            else:
                in_findings = False
                cur = None
            continue
        h = HDR.match(ln) if not list_mode else None
        lm = LIST.match(ln) if list_mode and in_findings else None
        if h:
            rest = h.group(2)
            fields = [p.strip(" *`") for p in re.split(r"\s+·\s+", rest)]
            loc = next((p for p in fields if find_rating(p) is None and find_sev(p) is None
                        or "/" in p or ".go" in p or ".md" in p), "")
            cur = dict(meta, f=h.group(1), rating=find_rating(" ".join(fields[:3])),
                       severity=find_sev(" ".join(fields[:2])) if meta["reviewer"] == "security" else None,
                       loc=loc, header=ln.strip(), body=[])
            out.append(cur)
            continue
        if lm:
            tag = lm.group(2) or ""
            cur = dict(meta, f="F" + lm.group(1), rating=find_rating(tag) or section,
                       severity=find_sev(tag) if meta["reviewer"] == "security" else None,
                       loc="", header=ln.strip(), body=[(tag + " " + lm.group(3)).strip()])
            locm = re.search(r"`?([\w./-]+\.(?:go|md|mdx|swift|proto|json|mjs|toml|yml)(?::[\d,\s-]+)?)`", lm.group(3))
            if locm:
                cur["loc"] = locm.group(1)
            out.append(cur)
            continue
        if cur is not None:
            if STOP.match(ln) or (list_mode and not ln.strip() == "" and not ln.startswith(" ") and not LIST.match(ln) and ln.startswith(("Verdict", "No finding", "Both choices"))):
                cur = None
                continue
            cur["body"].append(ln)


findings, reviews = [], []
for base in (604, 622, 720, 792):
    prs = json.loads((d / f"prs-{base}.json").read_text())
    for pr in prs:
        n = pr["number"]
        items = [(r["body"] or "", r["commit_id"], r["submitted_at"], r["id"], "review")
                 for r in json.loads((d / f"reviews-{n}.json").read_text())]
        items += [(c["body"] or "", None, c["created_at"], c["id"], "comment")
                  for c in json.loads((d / f"comments-{n}.json").read_text())]
        for body, commit, when, rid, kind in items:
            first = body.split("\n")[0]
            m = re.match(r"(Code|Security) review", first)
            if not m:
                continue
            reviewer = m.group(1).lower()
            meta = {
                "campaign": base, "pr": n, "reviewer": reviewer,
                "round": round_of(first, body), "round_title": first,
                "head": review_head(body, commit), "review_id": rid, "kind": kind,
                "submitted": when, "model": model_of(body),
            }
            verdict = re.search(r"Verdict:\s*(approve|needs changes)", body)
            earlier = re.findall(r"^[-*]\s*(F[\d, F]+):\s*(.+)$", body, re.M)
            reviews.append(dict(meta, verdict=verdict.group(1) if verdict else None,
                                length=len(body), earlier=earlier))
            parse(body, meta, findings)
for f in findings:
    f["body"] = "\n".join(f["body"]).strip()
pathlib.Path(sys.argv[2]).write_text(json.dumps(findings, indent=1))
pathlib.Path(sys.argv[3]).write_text(json.dumps(reviews, indent=1))
print(len(findings), len(reviews))
