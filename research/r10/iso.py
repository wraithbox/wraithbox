"""Count worktree-isolation refusals by campaign and role, with the refused tool.

Usage: python3 -I iso.py <agents.json>
"""
import collections, json, os, re, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ
agents = json.load(open(sys.argv[1]))
sample_set = set(); cnt = collections.Counter(); tools = collections.Counter(); sample = None; per_agent = collections.Counter()
for a in agents:
    path = os.path.join(PROJ, a["session"] + ".jsonl") if a["agent"] == a["session"] else os.path.join(PROJ, a["session"], "subagents", "agent-" + a["agent"] + ".jsonl")
    if not os.path.exists(path):
        continue
    uses = {}
    for line in open(path, errors="replace"):
        try: r = json.loads(line)
        except ValueError: continue
        content = (r.get("message") or {}).get("content")
        if not isinstance(content, list): continue
        for c in content:
            if c.get("type") == "tool_use":
                inp = c.get("input") or {}
                uses[c.get("id")] = (c.get("name"), "path" if inp.get("file_path") or inp.get("path") else "cmd")
            elif c.get("type") == "tool_result" and c.get("is_error"):
                txt = c.get("content")
                if isinstance(txt, list): txt = " ".join(x.get("text", "") for x in txt if isinstance(x, dict))
                txt = str(txt or "")
                if "is isolated in the worktree" in txt:
                    cnt[(a["campaign"], a["wave"] > 0, a["role"])] += 1
                    tools[uses.get(c.get("tool_use_id"), ("?", "?"))] += 1
                    per_agent[a["agent"]] += 1
                    sample_set.add(re.sub(r"/Users/\S+", "<path>", txt)[:200])
                    if sample is None:
                        sample = re.sub(r"/Users/\S+", "<path>", txt)
print("template:", sample[:600])
for k in sorted(cnt): print(k, cnt[k])
print(tools)
print("agents with any:", len(per_agent), "max per agent:", max(per_agent.values()))
for s in sorted(sample_set): print("  variant:", s)
