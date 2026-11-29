"""Record each reviewer's own rating on every reference entry, and teach
build_ref.py to write the same field.

Usage: python3 -I addratings.py <review-findings dir>
"""

import json
import re
import sys

d = sys.argv[1]
p = d + "/bin/build_ref.py"
s = open(p).read()
a = '''            "found_by": sorted({g["reviewer"] for g in group}),
        })'''
b = '''            "found_by": sorted({g["reviewer"] for g in group}),
            # each reviewer's own rating: a lower one is not counted wrong
            "ratings": {g["reviewer"]: g["rating"] for g in group},
        })'''
if b not in s:
    assert a in s
    open(p, "w").write(s.replace(a, b))

rp = d + "/reference.json"
raw = open(rp).read()
r = json.loads(raw)
n = 0
for e in r:
    rat = {}
    for f in e.get("findings", []):
        m = re.match(r"(code|security) r\S+ F\d+ \((must-fix|fold|drop)\)", f)
        if m:
            rat[m.group(1)] = m.group(2)
    if rat:
        e["ratings"] = rat
        n += 1
    if len(rat) != len([x for x in e["found_by"] if x != "ci"]):
        print("mismatch", e["pr"], e.get("findings"))
indent = 1 if raw.startswith("[\n ") and not raw.startswith("[\n  ") else 2
with open(rp, "w") as f:
    json.dump(r, f, indent=indent, ensure_ascii=False)
    f.write("\n")
shared = [e for e in r if len(e.get("ratings", {})) == 2]
apart = [e for e in shared if len(set(e["ratings"].values())) == 2]
print("entries with ratings", n, "shared", len(shared), "rated apart", len(apart))
