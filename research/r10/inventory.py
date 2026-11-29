"""Inventory of the top-level sessions in one Claude Code project folder.

Usage: python3 -I inventory.py <project-dir> <since-iso>
Prints one line per session that has activity after <since-iso>:
id, first and last time stamp, models, number of subagents, and which
campaign numbers its user messages name.
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ as proj
since = sys.argv[1]
CAMP = re.compile(r"campaign[^0-9]{0,12}(604|622|720|792)", re.I)

for name in sorted(os.listdir(proj)):
    if not name.endswith(".jsonl"):
        continue
    sid = name[:-6]
    first = last = None
    models = set()
    camps = set()
    typed = []
    with open(os.path.join(proj, name), errors="replace") as f:
        for line in f:
            try:
                r = json.loads(line)
            except ValueError:
                continue
            ts = r.get("timestamp")
            if ts:
                first = first or ts
                last = ts
            m = r.get("message") or {}
            if r.get("type") == "assistant" and m.get("model"):
                models.add(m["model"])
            if r.get("type") == "user" and not r.get("isSidechain"):
                c = m.get("content")
                if isinstance(c, str):
                    for x in CAMP.findall(c[:3000]):
                        camps.add(x)
                    if c.startswith("<command-name>") or c.startswith("/"):
                        typed.append(c[:80].replace("\n", " "))
    if not last or last < since:
        continue
    sub = os.path.join(proj, sid, "subagents")
    nsub = len([x for x in os.listdir(sub) if x.endswith(".jsonl")]) if os.path.isdir(sub) else 0
    print(sid, first, last, sorted(models), nsub, sorted(camps), typed[:3])
