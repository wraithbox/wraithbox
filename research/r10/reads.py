"""What each reviewer and builder loads into its context, by kind of source.

Usage: python3 -I reads.py <agents.json> <campaigns>

For every tool call of the role, the size in characters of its result,
grouped by what it read: docs/agents and .claude (harness), docs/ other
(specs, requirements, threats), packages/ (code), gh (pull request and
issue text), git (diffs and logs), other. Counts only the first segment
(round 1 or the first build). Prints shares of characters, not content.
"""
import collections
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

agents = json.load(open(sys.argv[1]))


def first_end(a):
    peers = sorted(ts for ts, k in a["boundaries"] if k.startswith("peer"))
    return peers[0] if peers else "9999"

camps = set(sys.argv[2].split(","))


def kind(name, inp):
    target = str(inp.get("file_path") or inp.get("path") or inp.get("command") or inp.get("pattern") or "")
    if name == "Bash":
        cmd = target.strip()
        if re.match(r"(cd \S+ && )?gh ", cmd):
            return "gh"
        if re.match(r"(cd \S+ && )?git ", cmd):
            return "git"
        if "mise run" in cmd or "go test" in cmd or "go build" in cmd:
            return "build/test"
    target = re.sub(r"\S*/\.claude/worktrees/[^/\s]+/", "", target)
    if "docs/agents" in target or target.startswith(".claude/") or "/.claude/agents" in target or "/.claude/skills" in target or "AGENTS.md" in target:
        return "harness"
    if "docs/" in target:
        return "docs"
    if "packages/" in target or target.endswith(".go") or target.endswith(".swift"):
        return "code"
    return "other"


by_role = collections.defaultdict(collections.Counter)
for a in agents:
    if a["campaign"] not in camps or not a["wave"] or a["role"] not in ("security-reviewer", "code-reviewer", "builder"):
        continue
    end = first_end(a)
    path = os.path.join(PROJ, a["session"], "subagents", "agent-" + a["agent"] + ".jsonl")
    uses = {}
    for line in open(path, errors="replace"):
        try:
            r = json.loads(line)
        except ValueError:
            continue
        if r.get("timestamp", "") >= end:
            break
        content = (r.get("message") or {}).get("content")
        if not isinstance(content, list):
            continue
        for c in content:
            if c.get("type") == "tool_use":
                uses[c.get("id")] = kind(c.get("name"), c.get("input") or {})
            elif c.get("type") == "tool_result":
                txt = c.get("content")
                if isinstance(txt, list):
                    txt = " ".join(x.get("text", "") for x in txt if isinstance(x, dict))
                by_role[a["role"]][uses.get(c.get("tool_use_id"), "?")] += len(str(txt or ""))
for role, c in by_role.items():
    tot = sum(c.values())
    print(role, f"{tot/1e6:.1f}M chars:", ", ".join(f"{k} {v/tot:.0%}" for k, v in c.most_common()))
