"""Wave fill: issues picked against the wave size, and the sentences of each
wave's result that give the reason.

Usage: python3 -I fill.py <campaigns>
"""
import json
import os
import re
import sys

LEDGERS = os.path.expanduser("~/git/wraithbox/wraithbox/.scratch/campaign")
for camp in sys.argv[1].split(","):
    led = json.load(open(os.path.join(LEDGERS, camp, "ledger.json")))
    print(camp, {k: v for k, v in led.items() if k not in ("waves",) and not isinstance(v, (list, dict))})
    print("  limits:", led.get("limits"))
    for w in led["waves"]:
        r = str(w.get("result", ""))
        s = [x for x in re.split(r"(?<=[.])\s+", r) if re.search(r"pick|share|only|fill|fewer|half|stop", x, re.I)]
        print("  w", w["k"], w["issues"], "|", " ".join(s)[:800])
