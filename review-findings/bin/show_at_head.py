"""Print the cited lines of each must-fix entry at its head commit.

Usage: python3 -I show_at_head.py <reference.json> [context]
Run from the repository root.
"""

import json
import subprocess
import sys

ctx = int(sys.argv[2]) if len(sys.argv) > 2 else 6
for e in json.load(open(sys.argv[1])):
    if e["kind"] != "must-fix":
        continue
    path, _, line = e["location"].partition(":")
    r = subprocess.run(["git", "show", f"{e['head']}:{path}"], capture_output=True, text=True)
    lines = r.stdout.split("\n")
    n = int(line) if line.isdigit() else 1
    print(f"===== PR{e['pr']} {e['findings'][0]} {e['head'][:8]} {e['location']}")
    for i in range(max(0, n - 1 - ctx), min(len(lines), n + ctx)):
        print(f"{i+1:5} {lines[i][:150]}")
