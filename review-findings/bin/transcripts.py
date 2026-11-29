"""Cost, minutes and code-review skill use of the reviewers' transcripts.

Usage: python3 -I transcripts.py <projects-glob> <prs-comma-separated> <out.json>

Reads every subagent of type code-reviewer or security-reviewer whose
description names one of the PRs, and every general-purpose child of a
code reviewer (the forked code-review skill). Per transcript:
- usage of each API call, deduplicated by message ID;
- input-equivalent cost: input 1, 5-minute cache write 1.25, 1-hour
  cache write 2, cache read 0.05 (0.025 on Fable), output 5 (R03);
- turns: a turn starts at a user message that is a prompt, not a tool
  result; minutes are first to last time stamp of each turn, summed;
- the Skill calls of code-review, whether each result says it completed,
  and the findings (file, line, summary) of its JSON block.
"""

import glob
import json
import re
import sys
from datetime import datetime


def ts(d):
    t = d.get("timestamp")
    return datetime.fromisoformat(t.replace("Z", "+00:00")) if t else None


def read(path):
    out = []
    for line in open(path, encoding="utf-8"):
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError:
            pass
    return out


def usage(rows):
    seen = {}
    model = None
    for d in rows:
        m = d.get("message") or {}
        if d.get("type") != "assistant" or not m.get("usage"):
            continue
        model = m.get("model") or model
        seen[m.get("id") or id(d)] = (m["usage"], m.get("model"))
    tot = {"input": 0, "cw5m": 0, "cw1h": 0, "cr": 0, "out": 0, "cost": 0.0, "calls": len(seen)}
    for u, mod in seen.values():
        cc = u.get("cache_creation") or {}
        c5 = cc.get("ephemeral_5m_input_tokens")
        c1 = cc.get("ephemeral_1h_input_tokens", 0)
        if c5 is None:
            c5 = u.get("cache_creation_input_tokens", 0) - c1
        cr = u.get("cache_read_input_tokens", 0)
        rd = 0.025 if mod and "fable" in mod else 0.05
        tot["input"] += u.get("input_tokens", 0)
        tot["cw5m"] += c5
        tot["cw1h"] += c1
        tot["cr"] += cr
        tot["out"] += u.get("output_tokens", 0)
        tot["cost"] += u.get("input_tokens", 0) + 1.25 * c5 + 2 * c1 + rd * cr + 5 * u.get("output_tokens", 0)
    tot["model"] = model
    return tot


def turns(rows):
    spans = []
    cur = None
    for d in rows:
        t = ts(d)
        if t is None:
            continue
        m = d.get("message") or {}
        c = m.get("content")
        prompt = d.get("type") == "user" and (
            isinstance(c, str) or (isinstance(c, list) and any(b.get("type") == "text" for b in c))
        ) and not (isinstance(c, list) and any(b.get("type") == "tool_result" for b in c))
        if prompt or cur is None:
            cur = [t, t]
            spans.append(cur)
        cur[1] = t
    return [round((b - a).total_seconds() / 60, 1) for a, b in spans]


def skill_calls(rows):
    uses = {}
    calls = []
    for d in rows:
        c = (d.get("message") or {}).get("content")
        if not isinstance(c, list):
            continue
        for b in c:
            if b.get("type") == "tool_use" and b.get("name") == "Skill" and (b.get("input") or {}).get("skill") == "code-review":
                uses[b["id"]] = {"args": b["input"].get("args"), "at": d.get("timestamp")}
            if b.get("type") == "tool_result" and b.get("tool_use_id") in uses:
                text = b.get("content")
                if isinstance(text, list):
                    text = "\n".join(x.get("text", "") for x in text if isinstance(x, dict))
                text = text or ""
                found = []
                m = re.search(r"```json\s*(\[.*?\])\s*```", text, re.S)
                if m:
                    try:
                        found = [
                            {"file": f.get("file"), "line": f.get("line"), "summary": (f.get("summary") or "")[:200]}
                            for f in json.loads(m.group(1))
                        ]
                    except json.JSONDecodeError:
                        found = None
                calls.append(uses[b["tool_use_id"]] | {
                    "completed": "completed" in text[:400],
                    "is_error": bool(b.get("is_error")),
                    "json": m is not None,
                    "findings": found,
                    "head": text[:300],
                })
    return calls


def child_result(rows):
    """The findings of a forked code-review run: its last JSON block."""
    texts = []
    for d in rows:
        if d.get("type") != "assistant":
            continue
        for b in (d.get("message") or {}).get("content") or []:
            if b.get("type") == "text":
                texts.append(b.get("text", ""))
            if b.get("type") == "tool_use":
                texts.append(json.dumps(b.get("input"), ensure_ascii=False) if b.get("name") != "SubagentHandback"
                             else (b.get("input") or {}).get("message", ""))
    for t in reversed(texts):
        m = re.search(r"```json\s*(\[.*?\])\s*```", t, re.S)
        if m:
            try:
                return [
                    {"file": f.get("file"), "line": f.get("line"), "summary": (f.get("summary") or "")[:200]}
                    for f in json.loads(m.group(1))
                ], t[:300]
            except json.JSONDecodeError:
                return None, t[:300]
    return None, (texts[-1][:300] if texts else "")


def main():
    prs = {int(p) for p in sys.argv[2].split(",")}
    metas = glob.glob(sys.argv[1])
    by_id = {}
    for p in metas:
        m = json.load(open(p))
        aid = re.search(r"agent-(\w+)\.meta\.json$", p).group(1)
        by_id[aid] = (p, m)
    out = []
    for aid, (p, m) in by_id.items():
        if m.get("agentType") not in ("code-reviewer", "security-reviewer"):
            continue
        desc = m.get("description") or ""
        rows = read(p.replace(".meta.json", ".jsonl"))
        pr = re.search(r"PR\s*#?(\d+)", desc)
        if not pr:
            first = next((d for d in rows if d.get("type") == "user"), {})
            c = (first.get("message") or {}).get("content")
            pr = re.search(r"(?:PR|pull request)\s*#?(\d+)", c if isinstance(c, str) else json.dumps(c))
        if not pr or int(pr.group(1)) not in prs:
            continue
        rec = {
            "agent": aid, "session": p.split("/")[-3], "reviewer": m["agentType"].split("-")[0],
            "pr": int(pr.group(1)), "description": desc, "usage": usage(rows), "turns": turns(rows),
            "start": next((d.get("timestamp") for d in rows if d.get("timestamp")), None),
            "skill": skill_calls(rows), "children": [],
        }
        for cid, (cp, cm) in by_id.items():
            if cm.get("parentAgentId") == aid:
                crow = read(cp.replace(".meta.json", ".jsonl"))
                found, last = child_result(crow)
                rec["children"].append({
                    "agent": cid, "type": cm.get("agentType"), "description": cm.get("description"),
                    "start": next((d.get("timestamp") for d in crow if d.get("timestamp")), None),
                    "usage": usage(crow), "turns": turns(crow), "findings": found, "last": last,
                })
        out.append(rec)
    json.dump(out, open(sys.argv[3], "w", encoding="utf-8"), indent=1)
    print(len(out), "reviewer transcripts")


main()
