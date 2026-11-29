"""For each seed, find the base its diff starts from: the parent of the
pull request's first commit on the tree's own history.

Usage: python3 -I seedbase.py
"""

import json
import subprocess

SEEDS = [
    (1, 798, "38a84d8f"), (2, 722, "32771b32"), (3, 740, "1dd01357"),
    (4, 746, "4d1a491f"), (5, 804, "e63754c5"), (6, 808, "5de12735"),
    (7, 812, "08e77a6e"), (8, 814, "924df9ee"), (9, 813, "1c5a08cf"),
    (10, 739, "ea0cdb3a"), (11, 628, "68c4f856"), (12, 626, "4cf5f1de"),
]


def git(*a):
    return subprocess.run(["git", *a], capture_output=True, text=True).stdout.strip()


for n, pr, tree in SEEDS:
    data = json.loads(subprocess.run(["gh", "pr", "view", str(pr), "--json", "commits"], capture_output=True, text=True).stdout)
    first_msg = data["commits"][0]["messageHeadline"]
    # walk the tree's first parents back to the commit with the first commit's headline
    revs = git("rev-list", "--first-parent", "--format=%h %s", "-n", "40", tree).splitlines()
    base = None
    for line in revs:
        if line.startswith("commit "):
            continue
        h, _, s = line.partition(" ")
        if s == first_msg:
            base = git("rev-parse", "--short=8", h + "^")
            first = h
    stat = git("diff", "--shortstat", base, tree) if base else ""
    print(n, pr, tree, "first", first if base else None, "base", base, git("log", "-1", "--format=%s", base) if base else "", "|", stat)
