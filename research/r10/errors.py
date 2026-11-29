"""Error tool results by role: the first 50 characters of each kind.

Usage: python3 -I errors.py <agents.json> <campaigns>

Groups error results by their first 50 characters with digits removed,
so a reader can tell refusals from failed commands.
"""
import collections
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

agents = json.load(open(sys.argv[1]))
camps = set(sys.argv[2].split(","))
heads = collections.Counter()
for a in agents:
    if a["campaign"] not in camps or not a["wave"]:
        continue
    if a["agent"] == a["session"]:
        path = os.path.join(PROJ, a["session"] + ".jsonl")
    else:
        path = os.path.join(PROJ, a["session"], "subagents", "agent-" + a["agent"] + ".jsonl")
    if not os.path.exists(path):
        continue
    for line in open(path, errors="replace"):
        try:
            r = json.loads(line)
        except ValueError:
            continue
        content = (r.get("message") or {}).get("content")
        if not isinstance(content, list):
            continue
        for c in content:
            if c.get("type") == "tool_result" and c.get("is_error"):
                txt = c.get("content")
                if isinstance(txt, list):
                    txt = " ".join(x.get("text", "") for x in txt if isinstance(x, dict))
                head = re.sub(r"\d+", "#", str(txt or "").strip())[:50]
                heads[(a["role"], head)] += 1
for (role, head), n in heads.most_common(40):
    print(n, role, repr(head))
