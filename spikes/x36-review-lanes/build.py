"""X36-review-lanes: build the setup files that x34.py replays.

  python3 -I build.py fp <name> [--reviewer MODEL:EFFORT]
  python3 -I build.py lanes <name> [--lead MODEL:EFFORT] [--lane LANE=MODEL:EFFORT ...]

Writes ../x34-review-replay/setups/<name>.json, where x34.py loads
setups from. MODEL is `opus`, `sonnet`, `fable` or a full model ID, and
every agent is on Opus 5.5 at medium unless a flag says otherwise. LANE
is one of specs, boundaries, correctness, tests and rules.

- `fp`: today's code reviewer (setups/today.json, from origin/main at
  a431dca3) with step 2, the built-in `code-review` skill, replaced by
  prompts/fp-step2.md, and prompts/first-pass.md appended. No `Skill`
  tool. Reviews the kind `code`.
- `lanes`: a review lead as the session's agent (prompts/lead.md) that
  starts five lane agents and merges what they report. Reviews the kind
  `both`.

The four setups of the spike:

  python3 -I build.py fp fp-opus
  python3 -I build.py fp fp-sonnet --reviewer sonnet:medium
  python3 -I build.py lanes lanes-opus
  python3 -I build.py lanes lanes-mixed --lane rules=sonnet:medium --lane tests=sonnet:medium
"""

import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
PROMPTS = HERE / "prompts"
SETUPS = HERE.parent / "x34-review-replay" / "setups"
MODEL_IDS = {"opus": "claude-opus-5-5", "fable": "claude-fable-5-2", "sonnet": "claude-sonnet-5-5"}
LANES = ("specs", "boundaries", "correctness", "tests", "rules")
DEFAULT = "opus:medium"

TODAY_STEP2 = """2. Run the `code-review` skill with the level first, then the worktree
   path and the range: `medium <worktree> origin/<base>...HEAD`. It runs
   as a background fork in the main checkout; its first result is a
   launch notice and the review arrives later. A result that names no
   file from the diff, names files outside your worktree, or never
   arrives is a failed run: say so and review by hand.
"""

LANE_DESCRIPTIONS = {
    "specs": "Review lane: specs, test cases, briefs and claims that the change contradicts or leaves behind.",
    "boundaries": "Review lane: trust boundaries, SEC* controls, fail-closed checks and audit records.",
    "correctness": "Review lane: wrong behavior, races and lock order, with a first pass of fixed angles.",
    "tests": "Review lane: missing violation tests and fuzz targets, timing in tests, and a run of the new tests.",
    "rules": "Review lane: AGENTS.md rules, and the lint and typecheck tasks for the touched areas.",
}
LANE_TOOLS = {"boundaries": ["Read", "Grep", "Glob", "Bash", "WebFetch", "WebSearch"]}
LANE_TURNS = {"boundaries": 120}


def model_effort(spec):
    model, _, effort = spec.partition(":")
    if not model or effort not in ("low", "medium", "high", "xhigh", "max"):
        raise SystemExit(f"want MODEL:EFFORT, got {spec!r}")
    return MODEL_IDS.get(model, model), effort


def read(name):
    return (PROMPTS / name).read_text(encoding="utf-8")


def source(kind, params):
    rev = subprocess.run(["git", "rev-parse", "--short=12", "HEAD"], capture_output=True, text=True,
                         cwd=HERE).stdout.strip()
    return f"spikes/x36-review-lanes/build.py {kind} at {rev}: " + ", ".join(f"{k}={v}" for k, v in params.items())


def build_fp(name, reviewer):
    today = json.loads((SETUPS / "today.json").read_text(encoding="utf-8"))
    base = today["agents"]["x34-code-reviewer"]
    if base["prompt"].count(TODAY_STEP2) != 1:
        raise SystemExit("today's code reviewer prompt has no step 2 to replace")
    model, effort = model_effort(reviewer)
    agent = {
        "description": base["description"].replace("Runs the code-review skill on its worktree",
                                                   "Runs a first pass of fixed angles on its worktree"),
        "prompt": base["prompt"].replace(TODAY_STEP2, read("fp-step2.md")).rstrip("\n") + "\n\n" + read("first-pass.md"),
        "model": model, "effort": effort,
        "tools": [t for t in base["tools"] if t != "Skill"],
        "maxTurns": base["maxTurns"],
    }
    return {"name": name, "source": source("fp", {"reviewer": f"{model}:{effort}"}),
            "reviews": {"code": "x36-fp-reviewer"}, "agents": {"x36-fp-reviewer": agent},
            "forbid_tools": ["Skill", "Agent", "Task"], "named_subagents_only": True}


def build_lanes(name, lead, lanes):
    common = read("lane-common.md")
    agents, params = {}, {"lead": lead}
    for lane in LANES:
        model, effort = model_effort(lanes.get(lane, DEFAULT))
        params[lane] = f"{model}:{effort}"
        body = read(f"lane-{lane}.md").replace("{{FIRST_PASS}}", read("first-pass.md"))
        agents[f"x36-lane-{lane}"] = {
            "description": LANE_DESCRIPTIONS[lane],
            "prompt": common.replace("{{LANE}}", lane).rstrip("\n") + "\n\n" + body,
            "model": model, "effort": effort,
            "tools": LANE_TOOLS.get(lane, ["Read", "Grep", "Glob", "Bash"]),
            "maxTurns": LANE_TURNS.get(lane, 80),
        }
    model, effort = model_effort(lead)
    lead_agent = {
        "description": "Leads one Wraith Box pull request review in five lanes and merges their candidates into "
                       "one review with one rating per finding.",
        "prompt": read("lead.md"),
        "model": model, "effort": effort,
        "tools": ["Agent(" + ", ".join(f"x36-lane-{lane}" for lane in LANES) + ")", "Read", "Grep", "Glob", "Bash"],
        "maxTurns": 80,
    }
    return {"name": name, "source": source("lanes", params), "reviews": {"both": "x36-lanes-lead"},
            "agents": {"x36-lanes-lead": lead_agent, **agents},
            "forbid_tools": ["Skill"], "named_subagents_only": True}


def flag(args, name, default=None):
    if name in args:
        i = args.index(name)
        v = args[i + 1]
        del args[i:i + 2]
        return v
    return default


def main(argv):
    if len(argv) < 2:
        raise SystemExit(__doc__)
    kind, name, args = argv[0], argv[1], argv[2:]
    if kind == "fp":
        setup = build_fp(name, flag(args, "--reviewer", DEFAULT))
    elif kind == "lanes":
        lead = flag(args, "--lead", DEFAULT)
        lanes = {}
        while "--lane" in args:
            lane, _, spec = flag(args, "--lane").partition("=")
            if lane not in LANES:
                raise SystemExit(f"no lane {lane!r}; the lanes are {', '.join(LANES)}")
            lanes[lane] = spec
        setup = build_lanes(name, lead, lanes)
    else:
        raise SystemExit(__doc__)
    if args:
        raise SystemExit(f"unknown arguments {args}")
    out = SETUPS / f"{name}.json"
    out.write_text(json.dumps(setup, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")
    print("wrote", out, {k: f"{a['model']}:{a['effort']}" for k, a in setup["agents"].items()})


main(sys.argv[1:])
