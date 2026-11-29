"""Refused tool calls, turn counts near the limit, and code-review skill runs.

Usage: python3 -I refusals.py <agents.json>

A refusal is a tool result marked as an error whose text says the
permission system denied or blocked the call. Turns are an agent's API
calls, counted against the maxTurns of its agent file. Prints counts
and the refused command's first 60 characters only (no transcript prose).
"""
import collections
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

LIMIT = {"builder": 200, "code-reviewer": 80, "security-reviewer": 150, "wave-lead": 300}
DENY = re.compile(r"permission|denied|not allowed|blocked by|requires approval|doesn't want to proceed", re.I)

agents = json.load(open(sys.argv[1]))
kinds = collections.Counter()
per_role = collections.Counter()
examples = collections.defaultdict(list)
for a in agents:
    if a["agent"] == a["session"]:
        path = os.path.join(PROJ, a["session"] + ".jsonl")
    else:
        path = os.path.join(PROJ, a["session"], "subagents", "agent-" + a["agent"] + ".jsonl")
    if not os.path.exists(path):
        continue
    uses = {}
    for line in open(path, errors="replace"):
        try:
            r = json.loads(line)
        except ValueError:
            continue
        msg = r.get("message") or {}
        content = msg.get("content")
        if not isinstance(content, list):
            continue
        for c in content:
            if c.get("type") == "tool_use":
                inp = c.get("input") or {}
                uses[c.get("id")] = (c.get("name"), str(inp.get("command") or inp.get("file_path") or "")[:60])
            elif c.get("type") == "tool_result" and c.get("is_error"):
                txt = c.get("content")
                if isinstance(txt, list):
                    txt = " ".join(x.get("text", "") for x in txt if isinstance(x, dict))
                txt = str(txt or "")
                if DENY.search(txt[:300]):
                    name, cmd = uses.get(c.get("tool_use_id"), ("?", ""))
                    key = (a["campaign"], a["role"])
                    per_role[key] += 1
                    kinds[name] += 1
                    if len(examples[key]) < 6:
                        examples[key].append(f"{name}: {cmd}")
    lim = LIMIT.get(a["role"])
    if lim and a["wave"]:
        n = len(a["calls"])
        if n >= 0.8 * lim:
            print(f"near limit: {a['campaign']} w{a['wave']} {a['role']} {a['description'][:40]!r} calls={n} limit={lim}")
print("refusals by campaign and role:", dict(per_role))
print("by tool:", dict(kinds))
for k, v in examples.items():
    print(k)
    for e in v:
        print("   ", e)

# Code reviewers without a code-review skill child.
kids = collections.Counter(a["parent"] for a in agents if a["role"] == "code-review skill")
for a in agents:
    if a["role"] == "code-reviewer" and a["wave"]:
        if not kids[a["agent"]]:
            print(f"no skill child: {a['campaign']} w{a['wave']} {a['description'][:50]!r} calls={len(a['calls'])}")
        elif kids[a["agent"]] > 1:
            print(f"{kids[a['agent']]} skill children: {a['campaign']} w{a['wave']} {a['description'][:50]!r}")
