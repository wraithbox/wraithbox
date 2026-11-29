"""Extract every API call of the campaign sessions, per agent, with cost.

Usage: python3 -I extract.py <out.json>

Reads the wave sessions named in the campaign ledgers, and the manager
sessions listed below, from this repository's Claude Code project
folder. For each transcript (the session's main file and each subagent)
it keeps one record per API call, deduplicated by message ID, and splits
the calls into segments: a new segment starts at each message from
another agent (a resume or a SendMessage) and at each typed prompt.
Prints nothing from the transcripts' text except the agent's
description from its meta file.
"""
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from proj import PROJ  # noqa: E402

CAMPAIGN_DIR = os.path.join(os.path.dirname(PROJ), "..", "..")  # unused
LEDGERS = os.path.expanduser("~/git/wraithbox/wraithbox/.scratch/campaign")

# USD per million tokens. Opus 5.5 and Fable 5.1 from the pricing page as
# R09 read it (2026-11-02). Fable 5.2 is assumed priced as Fable 5.1, and
# the calibration against the ledger checks it.
PRICES = {
    "claude-opus-5-5": dict(inp=4, w5=5, w1h=8, hit=0.2, out=20),
    "claude-fable-5-1": dict(inp=10, w5=12.5, w1h=20, hit=0.25, out=50),
    "claude-fable-5-2": dict(inp=10, w5=12.5, w1h=20, hit=0.25, out=50),
    "claude-sonnet-5-5": dict(inp=2, w5=2.5, w1h=4, hit=0.1, out=10),
    "claude-opus-4-7": dict(inp=5, w5=6.25, w1h=10, hit=0.5, out=25),
}

# Manager sessions: the interactive session that ran /campaign <n>.
MANAGERS = {
    "604": ["bdb1f424-7feb-489a-af52-781b63a8b260"],
    "622": ["9ed63a6b-49f1-404a-af47-2765ec897627"],
    "720": ["94f84300-0c92-47d6-8082-0ddae08609b3"],
    "792": ["fee75372-4780-4ce3-b177-b65b9040c4a5"],
}


def price(model, u):
    p = PRICES.get(model)
    if not p:
        return None
    cc = u.get("cache_creation") or {}
    w5 = cc.get("ephemeral_5m_input_tokens", u.get("cache_creation_input_tokens", 0) if not cc else 0)
    w1 = cc.get("ephemeral_1h_input_tokens", 0)
    c = (
        u.get("input_tokens", 0) * p["inp"]
        + w5 * p["w5"]
        + w1 * p["w1h"]
        + u.get("cache_read_input_tokens", 0) * p["hit"]
        + u.get("output_tokens", 0) * p["out"]
    ) / 1e6
    if u.get("speed") == "fast":
        c *= 2
    if u.get("inference_geo") == "us":
        c *= 1.1
    return c, w5, w1


def is_tool_results(content):
    return isinstance(content, list) and content and all(
        isinstance(x, dict) and x.get("type") == "tool_result" for x in content
    )


def read_transcript(path):
    calls = {}
    order = []
    boundaries = []  # (ts, kind)
    compactions = []
    first_ts = None
    with open(path, errors="replace") as f:
        for line in f:
            try:
                r = json.loads(line)
            except ValueError:
                continue
            t = r.get("type")
            ts = r.get("timestamp")
            if ts and not first_ts:
                first_ts = ts
            if t == "assistant":
                m = r.get("message") or {}
                u = m.get("usage")
                mid = m.get("id") or r.get("requestId")
                if not u or not mid or m.get("model") == "<synthetic>":
                    continue
                if mid not in calls:
                    order.append(mid)
                    calls[mid] = dict(ts=ts, model=m.get("model"), u=u)
                else:
                    old = calls[mid]["u"]
                    if u.get("output_tokens", 0) > old.get("output_tokens", 0):
                        calls[mid]["u"] = u
            elif t == "system" and r.get("subtype") == "compact_boundary":
                compactions.append(ts)
            elif t == "user":
                m = r.get("message") or {}
                c = m.get("content")
                origin = r.get("origin") or {}
                if isinstance(origin, dict) and origin.get("kind") == "peer":
                    boundaries.append((ts, "peer:" + str(origin.get("name"))))
                elif r.get("isMeta") or is_tool_results(c) or r.get("isCompactSummary"):
                    continue
                elif isinstance(c, str) and c.startswith("This session is being continued"):
                    continue
                elif isinstance(c, str) and "<task-notification>" in c[:200]:
                    boundaries.append((ts, "notification"))
                elif isinstance(c, (str, list)):
                    boundaries.append((ts, "prompt"))
    out = []
    for mid in order:
        c = calls[mid]
        u = c["u"]
        pr = price(c["model"], u)
        if pr is None:
            cost, w5, w1 = 0.0, 0, 0
        else:
            cost, w5, w1 = pr
        inp = u.get("input_tokens", 0)
        rd = u.get("cache_read_input_tokens", 0)
        ctx = inp + w5 + w1 + rd
        out.append(
            dict(
                ts=c["ts"], model=c["model"], inp=inp, w5=w5, w1h=w1, read=rd,
                out=u.get("output_tokens", 0), ctx=ctx, cost=cost,
                cold=bool(ctx > 5000 and rd < ctx / 2),
            )
        )
    return dict(first_ts=first_ts, calls=out, boundaries=boundaries, compactions=compactions)


def agent_rows(session_dir_main, session_id, campaign, wave, kind):
    rows = []
    main = os.path.join(PROJ, session_id + ".jsonl")
    tr = read_transcript(main)
    rows.append(dict(campaign=campaign, wave=wave, session=session_id, agent=session_id,
                     role="dispatcher" if kind == "wave" else "manager",
                     description="", parent=None, depth=0, **tr))
    sub = os.path.join(PROJ, session_id, "subagents")
    if not os.path.isdir(sub):
        return rows
    for name in sorted(os.listdir(sub)):
        if not name.endswith(".jsonl"):
            continue
        aid = name[len("agent-"):-len(".jsonl")]
        meta_path = os.path.join(sub, "agent-" + aid + ".meta.json")
        meta = json.load(open(meta_path)) if os.path.exists(meta_path) else {}
        tr = read_transcript(os.path.join(sub, name))
        rows.append(dict(campaign=campaign, wave=wave, session=session_id, agent=aid,
                         role=meta.get("agentType", "unknown"),
                         description=meta.get("description", ""),
                         parent=meta.get("parentAgentId"), depth=meta.get("spawnDepth"),
                         **tr))
    # The forked code-review skill: a general-purpose agent spawned by a code reviewer.
    by_id = {r["agent"]: r for r in rows}
    for r in rows:
        if r["role"] == "general-purpose":
            p = by_id.get(r["parent"])
            ptype = p["role"] if p else ("manager" if kind == "manager" else "dispatcher")
            r["role"] = "code-review skill" if ptype == "code-reviewer" else "general-purpose under " + ptype
    return rows


def main():
    out = sys.argv[1]
    rows = []
    for camp in ["604", "622", "720", "792"]:
        ledger = json.load(open(os.path.join(LEDGERS, camp, "ledger.json")))
        for w in ledger["waves"]:
            rows += agent_rows(None, w["sessionId"], camp, w["k"], "wave")
        for sid in MANAGERS[camp]:
            rows += agent_rows(None, sid, camp, 0, "manager")
    json.dump(rows, open(out, "w"))
    print(len(rows), "agents")


if __name__ == "__main__":
    main()
