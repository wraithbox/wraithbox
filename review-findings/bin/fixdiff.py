"""Print the files of each fix commit, and the added or removed test
functions, spec lines and comments in it, to check what a seed leaves.

Usage: python3 -I fixdiff.py <commit> [<path-regex>]
"""

import re
import subprocess
import sys

c = sys.argv[1]
pat = re.compile(sys.argv[2]) if len(sys.argv) > 2 else None
print(subprocess.run(["git", "show", "--stat=200", "--format=== %h %s", c], capture_output=True, text=True).stdout)
diff = subprocess.run(["git", "show", "--format=", "-U0", c], capture_output=True, text=True).stdout
cur = None
for line in diff.splitlines():
    if line.startswith("+++ "):
        cur = line[6:]
        continue
    if line.startswith("@@"):
        if pat and cur and pat.search(cur):
            print(cur, line)
        continue
    if pat and cur and pat.search(cur) and line[:1] in "+-" and not line.startswith(("+++", "---")):
        print("   ", line[:200])
    elif not pat and cur and re.search(r"func (Test|Fuzz)\w+|t\.Run\(|name:", line) and line[:1] in "+-":
        print(cur, line[:160])
