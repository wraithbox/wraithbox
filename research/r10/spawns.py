"""How each wave lead spawned its agents: per Agent tool call, the minute
from the wave start, the subagent type, whether it ran in the background,
and how many Agent calls shared its assistant message.

Usage: python3 -I spawns.py <agents.json> <campaigns>
"""
import collections
import json
import os
import sys
from datetime import datetime

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

LEDGERS = os.path.expanduser("~/" + "git/wraithbox/wraithbox/.scratch/campaign")


def t(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


agents = json.load(open(sys.argv[1]))
for camp in sys.argv[2].split(","):
    waves = {w["k"]: w for w in json.load(open(os.path.join(LEDGERS, camp, "ledger.json")))["waves"]}
    for a in agents:
        if a["campaign"] != camp or a["role"] != "wave-lead":
            continue
        t0 = t(waves[a["wave"]]["startedAt"])
        path = os.path.join(PROJ, a["session"], "subagents", "agent-" + a["agent"] + ".jsonl")
        per_msg = collections.defaultdict(list)
        for line in open(path, errors="replace"):
            try:
                r = json.loads(line)
            except ValueError:
                continue
            msg = r.get("message") or {}
            if not isinstance(msg.get("content"), list):
                continue
            for c in msg["content"]:
                if c.get("type") == "tool_use" and c.get("name") in ("Agent", "Task", "SendMessage"):
                    inp = c.get("input") or {}
                    if "timestamp" not in r:
                        continue
                    m = round((t(r["timestamp"]) - t0).total_seconds() / 60)
                    per_msg[msg.get("id")].append((m, c["name"], inp.get("subagent_type", ""), bool(inp.get("run_in_background"))))
        print(f"{camp} w{a['wave']}:", " | ".join(
            f"@{v[0][0]} {len(v)}x {v[0][1]}:{v[0][2]} bg={sum(x[3] for x in v)}" for v in per_msg.values()))
