"""Print the dispatcher's own text about the pick, for given waves.

Usage: python3 -I pickwhy.py <campaign>:<wave> ...

Reads the wave's main session transcript (the dispatcher) and prints
the assistant text blocks that mention the pick, a comp label, half,
fill or skip, cut to 600 characters. Harness reasoning only.
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

LEDGERS = os.path.expanduser("~/" + "git/wraithbox/wraithbox/.scratch/campaign")
KEY = re.compile(r"pick|comp:|half|fill|skip|places|wave of|blocked|ready", re.I)
for arg in sys.argv[1:]:
    camp, k = arg.split(":")
    w = [x for x in json.load(open(os.path.join(LEDGERS, camp, "ledger.json")))["waves"] if str(x["k"]) == k][0]
    print("==", camp, k, w["issues"], (w.get("result") or "")[:300] if isinstance(w.get("result"), str) else "")
    with open(os.path.join(PROJ, w["sessionId"] + ".jsonl"), errors="replace") as f:
        n = 0
        for line in f:
            try:
                r = json.loads(line)
            except ValueError:
                continue
            if r.get("type") != "assistant":
                continue
            for b in (r.get("message") or {}).get("content") or []:
                if isinstance(b, dict) and b.get("type") == "text" and (n < 6 or KEY.search(b.get("text", ""))):
                    print("--", b["text"][:600].replace("\n", " "))
                    n += 1
            if n >= 12:
                break
