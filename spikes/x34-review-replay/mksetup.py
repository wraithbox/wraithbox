"""Turn agent files into a setup file for x34.py.

Usage: python3 -I mksetup.py <name> <rev> <out.json> code=<agent>[:<model>:<effort>] security=<agent>[:<model>:<effort>]

Reads `.claude/agents/<agent>.md` at git revision <rev> (run it from the
repository), and writes a setup: the agents, renamed `x34-<agent>` so
they can't collide with the `.claude/agents/` of the replayed head,
with the frontmatter's model alias replaced by a full model ID. A model
or effort after the agent name overrides the frontmatter's.
"""

import json
import subprocess
import sys

MODEL_IDS = {"opus": "claude-opus-5-5", "fable": "claude-fable-5-2", "sonnet": "claude-sonnet-5-5"}


def frontmatter(text):
    if not text.startswith("---\n"):
        raise SystemExit("no frontmatter")
    head, _, body = text[4:].partition("\n---\n")
    meta = {}
    for line in head.splitlines():
        key, _, value = line.partition(":")
        meta[key.strip()] = value.strip()
    return meta, body.lstrip("\n")


def agent(rev, spec):
    name, *over = spec.split(":")
    text = subprocess.run(["git", "show", f"{rev}:.claude/agents/{name}.md"],
                          capture_output=True, text=True, check=True).stdout
    meta, body = frontmatter(text)
    model = over[0] if len(over) > 0 and over[0] else meta["model"]
    effort = over[1] if len(over) > 1 and over[1] else meta["effort"]
    out = {
        "description": meta["description"],
        "prompt": body,
        "model": MODEL_IDS.get(model, model),
        "effort": effort,
        "tools": [t.strip() for t in meta["tools"].split(",")],
    }
    if "maxTurns" in meta:
        out["maxTurns"] = int(meta["maxTurns"])
    return "x34-" + name, out


def main():
    name, rev, out = sys.argv[1:4]
    sha = subprocess.run(["git", "rev-parse", rev], capture_output=True, text=True, check=True).stdout.strip()
    setup = {"name": name, "source": f"{rev} at {sha}", "reviews": {}, "agents": {}}
    for arg in sys.argv[4:]:
        review, _, spec = arg.partition("=")
        key, value = agent(rev, spec)
        setup["reviews"][review] = key
        setup["agents"][key] = value
        setup["source"] += f", {spec}"
    with open(out, "w", encoding="utf-8") as f:
        json.dump(setup, f, indent=1)
        f.write("\n")
    print("wrote", out, "agents", list(setup["agents"]))


main()
