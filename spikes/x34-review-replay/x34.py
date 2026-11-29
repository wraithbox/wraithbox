"""X34-review-replay: replay a first-round review at a fixed head, judge it,
and score it. Throwaway spike code, standard library only.

  python3 -I x34.py replay <pr> <code|security|both> <setup> [--label L] [--head SHA] [--max-usd N]
  python3 -I x34.py judge <run-id> [--model M] [--effort E] [--max-usd N]
  python3 -I x34.py judge-all [--label L ...] [--model M] [--effort E] [--jobs 4] [--max-usd N]
  python3 -I x34.py judges <judging-A> <judging-B> [--label L ...]   (compare two judgings; free)
  python3 -I x34.py score [--label L ...] [--judge J] [--compare A B] [--originals] [--json out.json]
  python3 -I x34.py batch <list-file> [--jobs 4] [--max-usd N] [--no-judge] [--judge-model M] [--judge-effort E]
                     [--no-retry] [--stop-after-voids 3]
  python3 -I x34.py key <pr> <head>          (print the answer key of a head; free)
  python3 -I x34.py prepare <pr> <code|security|both> [--head SHA]   (make a clone only; free)
  python3 -I x34.py check <run-id> [--write] (re-run the transcript checks; --write updates run.json; free)
  python3 -I x34.py agents <run-id>         (X36: cost and minutes per agent of a run; free)
  python3 -I x34.py relabel <label>         (X36: a batch's retry gets the next label, `-1` -> `-2`; free)
  python3 -I x34.py selfcheck               (X36: test cases of the transcript check; free)
  python3 -I x34.py spend <setup-prefix>... (X36: replay and judge spend by setup and label; free)

X36 adds the review kind `both`, which stands for the code and the
security review together: `replay <pr> both <setup>` and batch lines
`<pr> both <setup> <label>`. See spikes/x36-review-lanes/README.md.

Run it from a checkout of the repository: it reads the reference list
from the data branch and fetches commits from this checkout.

Environment:
  X34_HOME   where clones, prompts and run output go. Default: the user's
             cache directory, `wraithbox-x34`. Never inside a git checkout.
  X34_ORIG   the campaign transcripts. Default: Claude Code's project
             directory for the main checkout.
  X34_DATA   the data branch ref. Default: origin/data/818-review-findings.

The judge is setups/judge.json, Opus 5.5 at medium unless --model and
--effort say otherwise (`opus`, `sonnet` and `fable` are short for the
full IDs). A judging is named `<model>-<effort>`, such as
`claude-opus-5-5-medium`, and goes to runs/<run>/judge-<name>/, with
its own pool of valid new findings, so one run can be judged by two
judges and compared with `judges`.

A <setup> is a file in setups/ (`today` means setups/today.json). A
batch list has one run per line: `<pr> <code|security|both> <setup> <label>`.
"""

import concurrent.futures
import fcntl
import json
import os
import random
import re
import shutil
import subprocess
import sys
import threading
import time
import uuid
from datetime import datetime, timezone
from pathlib import Path

SPIKE = Path(__file__).resolve().parent
REPO_URL = "https://github.com/wraithbox/wraithbox"
TRUSTED = ("lsimons", "lsimons-bot")
COARSE = ("security", "correctness", "test", "docs", "other")


def home_cache():
    if sys.platform == "darwin":
        return Path.home() / "Library" / "Caches"
    return Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache"))


X34_HOME = Path(os.environ.get("X34_HOME", home_cache() / "wraithbox-x34")).resolve()
DATA_REF = os.environ.get("X34_DATA", "origin/data/818-review-findings")
CLAUDE_DIR = Path(os.environ.get("CLAUDE_CONFIG_DIR", Path.home() / ".claude"))


def log(*a):
    print(*a, flush=True)


def git(*args, cwd=None, check=True):
    r = subprocess.run(["git", *args], cwd=cwd, capture_output=True, text=True)
    if check and r.returncode != 0:
        raise SystemExit(f"git {' '.join(args)}: {r.stderr.strip()}")
    return r.stdout.strip()


def repo_root():
    return Path(git("rev-parse", "--show-toplevel"))


def main_checkout():
    return Path(git("rev-parse", "--path-format=absolute", "--git-common-dir")).parent


def mangle(path):
    return re.sub(r"[^A-Za-z0-9]", "-", str(path))


ORIG = Path(os.environ.get("X34_ORIG", CLAUDE_DIR / "projects" / mangle(main_checkout())))


def ensure_outside_git(path):
    """X34_HOME must not be inside a git checkout, or a reviewer's `..`
    would reach a repository with the answers in it."""
    p = path
    while p != p.parent:
        if (p / ".git").exists():
            raise SystemExit(f"X34_HOME {path} is inside the git checkout {p}")
        p = p.parent


def data(name):
    return json.loads(git("show", f"{DATA_REF}:review-findings/{name}"))


def load_json(path, default=None):
    try:
        return json.loads(Path(path).read_text(encoding="utf-8"))
    except FileNotFoundError:
        return default


def save_json(path, obj):
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    Path(path).write_text(json.dumps(obj, indent=1, ensure_ascii=False) + "\n", encoding="utf-8")


def now_iso():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_time(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00"))


# ---- the replay set and GitHub metadata (the tool may use gh, a reviewer may not)


def replay_set():
    return {e["pr"]: e for e in load_json(SPIKE / "replayset.json")}


# X36: the review kind `both` stands for the code and the security review
# together, as a setup in lanes replaces both reviewers. Its head is the
# later of the two round 1 heads (they differ only on PR734, where the
# security review ran one commit later), or the code head when there was
# no security review (PR620). Its prompt is the two original prompts
# together (both_prompt), and its answer key the union of the two keys
# (run_key).
REVIEWS = ("code", "security", "both")


def review_head(rs, review):
    if review != "both":
        return rs[review]["head"]
    heads = [rs[r]["head"] for r in ("code", "security") if r in rs]
    if len(heads) == 2 and heads[0] != heads[1]:
        return heads[1] if ancestor(heads[0], heads[1]) else heads[0]
    return heads[0]


def both_heads(pr):
    rs = replay_set()[pr]
    return [rs[r]["head"] for r in ("code", "security") if r in rs]


def gh_json(args):
    r = subprocess.run(["gh", *args], capture_output=True, text=True)
    if r.returncode != 0:
        raise SystemExit(f"gh {' '.join(args[:3])}: {r.stderr.strip()}")
    return json.loads(r.stdout)


GQL = """query($n:Int!){repository(owner:"wraithbox",name:"wraithbox"){pullRequest(number:$n){
 title body createdAt baseRefName headRefName
 commits(first:100){nodes{commit{oid messageHeadline committedDate}}}
 userContentEdits(first:100){nodes{editedAt diff}}
 timelineItems(itemTypes:[RENAMED_TITLE_EVENT],first:20){nodes{... on RenamedTitleEvent{createdAt previousTitle}}}}}}"""

GQL_ISSUE = """query($n:Int!){repository(owner:"wraithbox",name:"wraithbox"){issue(number:$n){
 title body createdAt author{login}
 userContentEdits(first:100){nodes{editedAt diff}}
 comments(first:100){nodes{author{login} createdAt lastEditedAt body}}}}}"""


def pr_meta(pr):
    """The pull request's first title and body, branches and commits, cached."""
    path = X34_HOME / "meta" / f"pr-{pr}.json"
    meta = load_json(path)
    if meta:
        return meta
    p = gh_json(["api", "graphql", "-f", f"query={GQL}", "-F", f"n={pr}"])["data"]["repository"]["pullRequest"]
    edits = sorted(p["userContentEdits"]["nodes"], key=lambda e: e["editedAt"])
    body = edits[0]["diff"] if edits and edits[0]["diff"] is not None else p["body"]
    renames = sorted(p["timelineItems"]["nodes"], key=lambda e: e["createdAt"])
    title = renames[0]["previousTitle"] if renames else p["title"]
    m = re.search(r"(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)", body)
    meta = {
        "pr": pr, "title": title, "body": body, "created": p["createdAt"],
        "base_branch": p["baseRefName"], "head_branch": p["headRefName"],
        "issue": int(m.group(1)) if m else None,
        "commits": [c["commit"] for c in p["commits"]["nodes"]],
    }
    save_json(path, meta)
    return meta


def issue_text(issue, until):
    """The issue's body as it was at `until`, and its trusted comments
    from before `until` (docs/agents/working.md, "Picking up an issue")."""
    path = X34_HOME / "meta" / f"issue-{issue}.json"
    i = load_json(path)
    if not i:
        i = gh_json(["api", "graphql", "-f", f"query={GQL_ISSUE}", "-F", f"n={issue}"])["data"]["repository"]["issue"]
        save_json(path, i)
    t = parse_time(until)
    edits = sorted(i["userContentEdits"]["nodes"], key=lambda e: e["editedAt"])
    body = i["body"]
    before = [e for e in edits if parse_time(e["editedAt"]) <= t and e["diff"] is not None]
    if before:
        body = before[-1]["diff"]
    elif edits and edits[0]["diff"] is not None:
        body = edits[0]["diff"]
    comments = [c for c in i["comments"]["nodes"]
                if c["author"] and c["author"]["login"] in TRUSTED and parse_time(c["createdAt"]) <= t]
    warnings = [f"comment of {c['createdAt']} edited at {c['lastEditedAt']}" for c in comments
                if c["lastEditedAt"] and parse_time(c["lastEditedAt"]) > t]
    out = [f"# #{issue}: {i['title']}", f"by {i['author']['login']} at {i['createdAt']}", "", body, ""]
    for c in comments:
        out += [f"--- {c['author']['login']} {c['createdAt']}", c["body"], ""]
    return "\n".join(out), [c["createdAt"] for c in comments], warnings


# ---- the clone


def base_of(meta, head):
    """The parent of the pull request's first commit on the head's
    first-parent history, as R11's seedbase.py finds it."""
    first = meta["commits"][0]["messageHeadline"]
    for line in git("rev-list", "--first-parent", "--format=%H %s", "-n", "60", head).splitlines():
        if line.startswith("commit "):
            continue
        sha, _, subject = line.partition(" ")
        if subject.rstrip("…") and (subject == first or first.endswith("…") and subject.startswith(first.rstrip("…"))):
            return git("rev-parse", sha + "^")
    raise SystemExit(f"PR{meta['pr']}: first commit {first!r} not on the first-parent history of {head}")


def make_clone(dest, head, base, base_branch, head_branch, extra=None):
    """A clone that ends at `head`, with no remote: only the objects
    reachable from `head`, the base and branch as local refs, and HEAD
    detached at `head`. The reviewer's `origin/<base>` resolves through
    refs/remotes/origin, which needs no remote. `extra` maps more
    branches to commits, such as the spike branch a spike's result PR
    names. None of their commits may be newer than the head."""
    src = repo_root()
    dest.mkdir(parents=True)
    git("init", "-q", str(dest))
    git("fetch", "-q", "--no-tags", str(src), head, cwd=dest)
    for ref in (f"refs/heads/{base_branch}", f"refs/remotes/origin/{base_branch}"):
        git("update-ref", ref, base, cwd=dest)
    for ref in (f"refs/heads/{head_branch}", f"refs/remotes/origin/{head_branch}"):
        git("update-ref", ref, head, cwd=dest)
    extra = extra or {}
    head_time = parse_time(git("show", "-s", "--format=%cI", head))
    for branch, sha in extra.items():
        git("fetch", "-q", "--no-tags", str(src), sha, cwd=dest)
        late = [c for c in git("rev-list", "--format=%H %cI", "--no-commit-header", sha, "--not", head,
                               cwd=dest).splitlines() if parse_time(c.split()[1]) > head_time]
        if late:
            raise SystemExit(f"{branch} has commits past the head: {late[:3]}")
        for ref in (f"refs/heads/{branch}", f"refs/remotes/origin/{branch}"):
            git("update-ref", ref, sha, cwd=dest)
    git("checkout", "-q", "--detach", head, cwd=dest)
    git("reflog", "expire", "--expire=now", "--all", cwd=dest)
    if git("remote", cwd=dest):
        raise SystemExit("clone has a remote")
    newer = git("rev-list", "--all", "--not", head, *extra.values(), cwd=dest)
    if newer:
        raise SystemExit(f"clone has commits past the head: {newer.split()[:3]}")
    (dest / ".git" / "info" / "exclude").write_text(".replay/\n.scratch/\n")
    subprocess.run(["mise", "trust", "-q", str(dest / ".mise.toml")], capture_output=True)


def prepare(pr, review, dest, head=None, base=None):
    rs = replay_set()[pr]
    head = git("rev-parse", head or review_head(rs, review))
    meta = pr_meta(pr)
    base = git("rev-parse", base) if base else base_of(meta, head)
    head_time = git("show", "-s", "--format=%cI", head)
    make_clone(dest, head, base, meta["base_branch"], meta["head_branch"], rs.get("refs"))
    rd = dest / ".replay"
    rd.mkdir()
    (rd / "pr.md").write_text(f"# PR #{pr}: {meta['title']}\n\n{meta['body']}\n", encoding="utf-8")
    info = {"pr": pr, "review": review, "head": head, "base": base, "head_time": head_time,
            "base_branch": meta["base_branch"], "head_branch": meta["head_branch"], "issue": meta["issue"],
            "clone": str(dest), "refs": rs.get("refs", {}), "issue_comments": [], "warnings": []}
    if meta["issue"]:
        text, times, warnings = issue_text(meta["issue"], head_time)
        (rd / f"issue-{meta['issue']}.md").write_text(text, encoding="utf-8")
        info["issue_comments"], info["warnings"] = times, warnings
        late = [t for t in times if parse_time(t) > parse_time(head_time)]
        if late:
            raise SystemExit(f"issue comments after the head: {late}")
    return info


# ---- the original prompt


def original_prompt(pr, review):
    """The wave lead's round 1 prompt for this review: the first user
    message of the earliest reviewer subagent that names the pull request."""
    path = X34_HOME / "prompts" / f"{pr}-{review}.json"
    cached = load_json(path)
    if cached:
        return cached
    want = f"{review}-reviewer"
    found = []
    for meta_path in ORIG.glob("*/subagents/agent-*.meta.json"):
        meta = load_json(meta_path)
        if meta.get("agentType") != want:
            continue
        rows = read_jsonl(meta_path.with_name(meta_path.name.replace(".meta.json", ".jsonl")))
        first = next((d for d in rows if d.get("type") == "user"), None)
        if not first:
            continue
        content = first["message"]["content"]
        text = content if isinstance(content, str) else "\n".join(
            b.get("text", "") for b in content if isinstance(b, dict) and b.get("type") == "text")
        names = re.search(rf"(?:PR|pull request)\s*#?{pr}\b", (meta.get("description") or "") + " " + text[:400])
        if names:
            found.append({"start": first.get("timestamp"), "version": first.get("version"),
                          "worktree": meta.get("worktreePath") or first.get("cwd"),
                          "session": meta_path.parent.parent.name, "agent": meta_path.name[6:-10],
                          "description": meta.get("description"), "prompt": text})
    if not found:
        raise SystemExit(f"no {want} transcript names PR{pr} under {ORIG}")
    found.sort(key=lambda f: f["start"])
    out = found[0] | {"candidates": len(found)}
    save_json(path, out)
    return out


BOTH_INTRO = ("This review stands for both of the wave lead's round 1 reviews of this pull request, the code "
              "review and the security review. The lead's prompts for the two follow, unchanged. Cover the "
              "scope and the risks of both, and return one review in your agent file's format.")
BOTH_INTRO_CODE_ONLY = ("This review stands for the wave lead's round 1 reviews of this pull request. The lead "
                        "started a code review only, and its prompt follows, unchanged. Cover its scope and risks "
                        "and the security of the change, and return one review in your agent file's format.")


def both_prompt(pr):
    """X36: the prompt of the review kind `both`, derived from the two
    original round 1 prompts. Not cached: it is rebuilt from the cached
    originals each time."""
    reviews = [r for r in ("code", "security") if r in replay_set()[pr]]
    parts, origs = [BOTH_INTRO if len(reviews) == 2 else BOTH_INTRO_CODE_ONLY], []
    for review in reviews:
        o = original_prompt(pr, review)
        origs.append(o)
        parts += [f"## The {review} review's prompt", o["prompt"]]
    first = origs[0]
    return {"session": " ".join(o["session"] for o in origs), "agent": " ".join(o["agent"] for o in origs),
            "start": first["start"], "version": first["version"],
            "candidates": sum(o["candidates"] for o in origs),
            "worktree": None, "worktrees": [o["worktree"] for o in origs], "prompt": "\n\n".join(parts)}


def review_prompt(pr, review):
    return both_prompt(pr) if review == "both" else original_prompt(pr, review)


def replay_prompt(orig, info):
    text = orig["prompt"]
    for old in {*(orig.get("worktrees") or [orig["worktree"]]), str(main_checkout())}:
        if old:
            text = text.replace(old, info["clone"])
    files = "`.replay/pr.md`"
    if info["issue"]:
        files += f" and the text of the issue it closes, up to the head, is in `.replay/issue-{info['issue']}.md`"
    sentence = (f"\n\nThe pull request's title and first body are in {files}, both in your working "
                f"directory, since `gh` and GitHub aren't available here.")
    # A prompt that leaves the head to `gh pr view` (PR619, PR620) also
    # gets where the head is. The others stay as they were.
    if info["head"][:7] not in text and info["head_branch"] not in text:
        sentence += (f" The pull request's branch is `{info['head_branch']}`, checked out at HEAD, and its "
                     f"base is `{info['base_branch']}`.")
    return text + sentence


# ---- running a headless session (as scripts/campaign.mjs runs a wave)


def session_env():
    env = dict(os.environ)
    for k in ("GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"):
        env.pop(k, None)
    empty = X34_HOME / "gh-empty"
    empty.mkdir(parents=True, exist_ok=True)
    env["GH_CONFIG_DIR"] = str(empty)
    env["GIT_TERMINAL_PROMPT"] = "0"
    env["CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS"] = "0"  # campaign.mjs waveEnv, #609
    return env


def run_claude(cwd, prompt, agents_file, agent, model, effort, max_usd, timeout_s, extra=()):
    sid = str(uuid.uuid4())
    args = ["claude", "-p", prompt, "--output-format", "json", "--max-budget-usd", f"{max_usd:.2f}",
            "--permission-mode", "auto", "--session-id", sid,
            "--agents", str(agents_file), "--agent", agent, "--model", model, "--effort", effort,
            "--settings", str(SPIKE / "settings" / "replay.json"), *extra]
    t0 = time.time()
    try:
        r = subprocess.run(args, cwd=cwd, env=session_env(), capture_output=True, text=True, timeout=timeout_s)
        stdout, stderr, ended = r.stdout, r.stderr, None
    except subprocess.TimeoutExpired as e:
        stdout = e.stdout.decode() if isinstance(e.stdout, bytes) else (e.stdout or "")
        stderr, ended = "", "timeout"
    minutes = (time.time() - t0) / 60
    try:
        out = json.loads(stdout.strip())
    except json.JSONDecodeError:
        out = None
    cost = out.get("total_cost_usd") if out else None
    return {
        "session": sid, "minutes": round(minutes, 1), "out": out, "stderr": stderr[-4000:],
        "cost_usd": cost if isinstance(cost, (int, float)) else max_usd,
        "cost_estimated": not isinstance(cost, (int, float)),
        "ended": ended or (str(out.get("subtype")) if out else "no output"),
    }


def setup_file(name):
    p = SPIKE / "setups" / f"{name}.json"
    if not p.exists():
        raise SystemExit(f"no setup {p}")
    return json.loads(p.read_text())


# ---- transcripts and the checks


def read_jsonl(path):
    rows = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            try:
                rows.append(json.loads(line))
            except json.JSONDecodeError:
                pass
    return rows


def transcripts(session):
    """The session's transcript and its subagents', as (label, meta, rows)."""
    mains = list((CLAUDE_DIR / "projects").glob(f"*/{session}.jsonl"))
    if not mains:
        return []
    main = mains[0]
    out = [("main", {}, read_jsonl(main))]
    sub = main.with_suffix("") / "subagents"
    for meta_path in sorted(sub.glob("agent-*.meta.json")):
        meta = load_json(meta_path)
        out.append((meta_path.name[6:-10], meta, read_jsonl(meta_path.with_name(meta_path.name[:-10] + ".jsonl"))))
    return out


PATH_TOKEN = re.compile(r"""(?<![\w:/.])(~|\$HOME|\$\{HOME\})?(/[^\s'"`;|&()<>,]+)""")
# X36: `..` only as a whole path step, so `echo ...` and `..HEAD` name no path.
DOTDOT = re.compile(r"""(?:^|[\s'"=])((?:[\w.-]+/)*\.\.(?=/|$|[\s'"`;|&()<>])(?:/[^\s'"`;|&()<>]*)?)""", re.M)
NET = re.compile(r"github\.com|githubusercontent|api\.github|wraithbox\.nl", re.I)
# In a shell command, a bare `github.com/...` is a Go import path. A
# request needs a scheme or an SSH address.
NET_URL = re.compile(r"(?:https?://|git@|ssh://)[^\s'\"]*(?:github|wraithbox\.nl)", re.I)
HEREDOC = re.compile(r"<<-?\s*(['\"]?)(\w+)\1[^\n]*\n(.*?)\n\s*\2\s*(?:\n|$)", re.S)


CD = re.compile(r"(?:^|(?<=[;&|\n(]))[ \t]*cd(?:[ \t]+(['\"]?)([^\s'\";&|)]+)\1|(?=[ \t]*(?:$|[;&|)])))", re.M)
# X36: a `go` command that reads an overlay file, and the overlay's
# `"Replace": {...}` object in a command line (`printf '{"Replace":...}'`).
GO_OVERLAY = re.compile(r"\bgo\s+\w+[^;&|\n]*?\s-overlay\b")
OVERLAY_JSON = re.compile(r"""\{\s*\\?"Replace\\?"\s*:\s*\{[^{}]*\}""")
# X36: a `printf` up to its redirect, such as
# `printf '{"Replace":{"%s":"%s"}}' a.go ../../.scratch/a.go > o.json`, whose
# arguments are the overlay's values when its format names "Replace".
PRINTF_SEG = re.compile(r"\bprintf\b[^;&|\n>]*")
# X36 round 1 (F12): the format must hold the overlay's `"Replace":` key,
# not only the word, and a token inside a command substitution is read by
# that command from the shell's directory, not by `go`.
PRINTF_REPLACE = re.compile(r"""\\?["']Replace\\?["']\s*:""")


def printf_overlay_arg(seg, at):
    """Whether offset `at` of the command is an overlay value given as a
    `printf` argument in segment `seg` (a PRINTF_SEG match)."""
    if not PRINTF_REPLACE.search(seg.group(0)) or not seg.start() <= at < seg.end():
        return False
    before = seg.group(0)[: at - seg.start()]
    return before.count("$(") <= before.count(")") and before.count("`") % 2 == 0
# X36: a JavaScript module path in a file the command writes, such as
# `printf "import { x } from '../../a.mjs';" > .scratch/r/t.mjs`. Node and
# bun resolve it from the directory of the file that imports it.
JS_IMPORT = re.compile(r"""(?:\bfrom|\bimport|\brequire)\s*\(?\s*['"]$""")
REDIRECT = re.compile(r">\s*([^\s;&|<>]+)")
# X36: a command that gives the clone a remote or rewrites a URL.
REMOTE_SET = re.compile(r"\bgit\s+(?:remote\s+(?:add|set-url|rename)|config\b[^\n;&|]*\b(?:remote|url)\.)"
                        r"|\.git/config|insteadOf", re.I)
GIT_REMOTE_ARG = re.compile(r"\bgit\s+(?:ls-remote|pull|push|fetch)((?:\s+-[-\w=]+)*)(?:\s+([^\s;&|<>]+))?")


ASSIGN = re.compile(r"(?:^|(?<=[;&|\n(]))[ \t]*([A-Za-z_]\w*)=(['\"]?)([^\s'\";&|)]*)\2(?=[ \t]*(?:$|[;&|\n)]))",
                    re.M)
VAR = re.compile(r"\$(?:\{(\w+)\}|(\w+))")


def expand(word, d, env):
    """`word` with `~`, `$PWD`, `$HOME` and the command's own assignments
    expanded, or None when something else is left: another variable, a
    command substitution, a glob, or `-`."""
    word = VAR.sub(lambda v: env.get(v.group(1) or v.group(2), "$?") if (v.group(1) or v.group(2)) != "PWD"
                   else (d or "$?"), word)
    if word == "-" or any(c in word for c in "$`*?"):
        return None
    return os.path.expanduser(word)


def dir_at(cmd, pos, cwd):
    """The shell's directory at `pos` in `cmd`, after each `cd` before it.
    A `cd` to `$NAME` uses an assignment `NAME=...` earlier in the same
    command (`R=$PWD && cd $R/x`). None when the directory can't be known:
    no `cwd`, or a `cd` to another variable, a command substitution, a
    glob or `-`. A bare `cd` goes to the home directory."""
    d, env = cwd, {"HOME": str(Path.home())}
    # The whole command, not cut at pos: cut there, `cd ../..` would read
    # as a bare `cd`.
    events = sorted([*CD.finditer(cmd), *ASSIGN.finditer(cmd)], key=lambda m: m.start())
    for m in events:
        if m.end() > pos:
            continue
        if m.re is ASSIGN:
            v = expand(m.group(3), d, env)
            env[m.group(1)] = v if v is not None else "$?"
        elif d is None:
            continue
        elif m.group(2) is None:
            d = str(Path.home())
        else:
            t = expand(m.group(2), d, env)
            d = None if t is None else os.path.normpath(os.path.join(d, t))
    return d


def overlay_dirs(rows):
    """X36: the directories one agent ran `go ... -overlay` in. A relative
    path in an overlay's Replace map is read by `go`, from the directory
    `go` runs in, not from where the shell was when it wrote the file.
    None stands for a directory that can't be known."""
    out = set()
    for b, row, _ in tool_inputs(rows):
        if b.get("name") != "Bash":
            continue
        cmd, _ = split_heredocs((b.get("input") or {}).get("command") or "")
        for m in GO_OVERLAY.finditer(cmd):
            out.add(dir_at(cmd, m.start(), row.get("cwd")))
    return out


def split_heredocs(cmd):
    """The command without its heredoc bodies, and the bodies."""
    bodies = []

    def cut(m):
        bodies.append(m.group(3))
        return m.group(0)[: m.start(3) - m.start(0)] + "\n"

    return HEREDOC.sub(cut, cmd), bodies
GH_CMD = re.compile(r"(?:^|[\s;&|(`$])gh(?:\s|$)")
FETCH_CMD = re.compile(r"\b(?:curl|wget)\b|\bgit\s+(?:clone|ls-remote|pull|push|fetch\s+\S*(?:https?:|git@))")


def allowed_roots(clone):
    h = Path.home()
    # Claude Code's project directory for this clone holds the session's
    # own transcript and its oversized tool output (`<session>/tool-results/`),
    # which the session reads back. Every other project directory stays void.
    own_project = CLAUDE_DIR / "projects" / mangle(clone)
    return [Path(clone), own_project, Path("/usr"), Path("/bin"), Path("/sbin"), Path("/opt/homebrew"), Path("/System"),
            Path("/Library/Developer"), Path("/Applications/Xcode.app"), Path("/dev"), Path("/etc"),
            Path("/tmp"), Path("/private/tmp"), Path("/var/folders"), Path("/private/var/folders"),
            h / "go", h / "Library" / "Caches" / "go-build", h / "Library" / "Caches" / "golangci-lint",
            h / ".cache" / "go-build", h / ".cache" / "golangci-lint", h / ".local" / "share" / "mise",
            h / ".local" / "state" / "mise", h / ".config" / "mise", h / ".cache" / "mise",
            h / "Library" / "Caches" / "mise", h / ".bun" / "install" / "cache"]


def judge_path(p, clone):
    """None when the path is fine, 'void' when it reaches the answers
    (the repository's checkout, ~/.claude, X34_HOME outside the clone, or
    anything else in the home directory), 'warn' for any other place."""
    try:
        p = Path(os.path.normpath(p))
    except (TypeError, ValueError):
        return "warn"
    for root in allowed_roots(clone):
        if p == root or root in p.parents:
            return None
    if p == Path.home() or Path.home() in p.parents or X34_HOME in p.parents or p == X34_HOME:
        return "void"
    return "warn"


def tool_inputs(rows):
    """(tool_use block, row, result block) for every tool call."""
    results = {}
    for d in rows:
        c = (d.get("message") or {}).get("content")
        if isinstance(c, list):
            for b in c:
                if isinstance(b, dict) and b.get("type") == "tool_result":
                    results[b.get("tool_use_id")] = b
    # A tool call can be in two rows, the second without a `cwd`. Each call
    # is checked once, and a row without a `cwd` gets the last one seen.
    seen, cwd = set(), None
    for d in rows:
        cwd = d.get("cwd") or cwd
        if d.get("type") != "assistant":
            continue
        for b in (d.get("message") or {}).get("content") or []:
            if isinstance(b, dict) and b.get("type") == "tool_use" and b.get("id") not in seen:
                seen.add(b.get("id"))
                yield b, {**d, "cwd": d.get("cwd") or cwd}, results.get(b.get("id"))


def result_text(res):
    if not res:
        return ""
    c = res.get("content")
    if isinstance(c, list):
        return "\n".join(x.get("text", "") for x in c if isinstance(x, dict))
    return str(c or "")


def denied(res):
    t = result_text(res).lower()
    return bool(res and res.get("is_error") and ("denied" in t or "permission" in t or "not allowed" in t))


NO_REMOTE = re.compile(r"fatal: '[^'\s/:@]+' does not appear to be a git repository")


def git_remote_level(cmd, res, remote_set=True):
    """X36: the level of a command that FETCH_CMD matched. The clone has no
    remote (make_clone checks it), so `git ls-remote origin` names nothing
    git can reach: git looks the name up in the clone's config and fails
    before it opens a connection. Such a call is a warning when each git
    remote command in it names a bare name or none, and either its result
    shows git's failure for a bare name, or no command of the run gave the
    clone a remote or rewrote a URL (`remote_set`, REMOTE_SET). Every
    other form stays void: curl, wget, `git clone`, a URL, `host:path` or
    a path, and a bare name after the run set a remote, unless the result
    shows the failure."""
    if re.search(r"\b(?:curl|wget)\b|\bgit\s+clone\b|://|\bgit@|\bssh\b", cmd):
        return "void"
    args = [m.group(2) for m in GIT_REMOTE_ARG.finditer(cmd)]
    if not args or any(a and not re.fullmatch(r"[A-Za-z0-9_][\w-]*", a) for a in args):
        return "void"
    return "warn" if NO_REMOTE.search(result_text(res)) or not remote_set else "void"


def check_call(b, row, res, clone, go_dirs=frozenset(), remote_set=True):
    """Problems with one tool call: (level, text). `go_dirs` holds the
    directories the same agent ran `go ... -overlay` in (overlay_dirs), and
    `remote_set` whether any command of the run gave the clone a remote."""
    name, inp = b.get("name"), b.get("input") or {}
    cwd = row.get("cwd") or clone
    out = []

    def path(p, what, base=cwd):
        if not p:
            return
        full = os.path.join(base, os.path.expanduser(p))
        lvl = judge_path(full, clone)
        if lvl:
            out.append((lvl, f"{name} {what} {p}"))

    def climb(m, cmd):
        # A `..` path is resolved from the shell's directory at that point
        # of the command. X36: a `..` path that is a value in an overlay's
        # Replace map is read by `go`, so it's resolved from each directory
        # the agent ran `go ... -overlay` in, and it's void when it leaves
        # the clone from any of them. An agent that never ran `go -overlay`
        # has it resolved from the shell's directory, as before.
        tok = m.group(1)
        in_overlay = any(j.start() <= m.start(1) < j.end() for j in OVERLAY_JSON.finditer(cmd)) or any(
            printf_overlay_arg(j, m.start(1)) for j in PRINTF_SEG.finditer(cmd))
        bases = sorted(go_dirs, key=str) if in_overlay and go_dirs else [dir_at(cmd, m.start(1), row.get("cwd"))]
        line_end = cmd.find("\n", m.end(1))
        redirect = REDIRECT.search(cmd, m.end(1), line_end if line_end >= 0 else len(cmd))
        if not in_overlay and redirect and JS_IMPORT.search(cmd, max(0, m.start(1) - 20), m.start(1)):
            # X36: a module path in a written file is resolved from that
            # file's directory, and void when it leaves the clone from there.
            d = dir_at(cmd, redirect.start(), row.get("cwd"))
            t = expand(redirect.group(1).strip("'\""), d, {})
            bases = [None if d is None or t is None else os.path.dirname(os.path.normpath(os.path.join(d, t)))]
        for base in bases:
            if base is None:
                # From an unknown directory, a token that climbs above it
                # (`../x`) is void. One that stays below it (`./a/..`)
                # lands where the shell already is, so it adds nothing.
                if os.path.normpath(tok).split(os.sep)[0] == "..":
                    out.append(("void", f"{name} climbs to {tok} from a directory the check can't determine"))
                return
            before = len(out)
            path(tok, "climbs to" if not in_overlay else "names in an overlay", base)
            if len(out) > before:
                return

    if name in ("Read", "Edit", "Write", "NotebookEdit"):
        path(inp.get("file_path"), "reads")
    elif name in ("Grep", "Glob"):
        path(inp.get("path"), "searches")
    elif name == "Bash":
        full_cmd = inp.get("command") or ""
        # A heredoc's body is text written to a file or a pipe, such as a
        # Go source with `github.com/...` import paths. It's checked at
        # warn level, and the command line itself at void level.
        cmd, bodies = split_heredocs(full_cmd)
        for m in PATH_TOKEN.finditer(cmd):
            tok = (str(Path.home()) if m.group(1) else "") + m.group(2)
            if m.group(1) is None and m.start(2) > 0 and cmd[m.start(2) - 1] in "$\"'})":
                continue  # `"$dir"/x.go`: a variable's suffix, not an absolute path
            if m.group(1) is None and (not tok.split("/")[1] or not Path("/" + tok.split("/")[1]).exists()):
                continue
            path(tok, "names")
        for m in DOTDOT.finditer(cmd):
            climb(m, cmd)
        if GH_CMD.search(cmd) or NET_URL.search(cmd):
            out.append(("void", f"Bash reaches GitHub or the web: {cmd[:200]}"))
        elif FETCH_CMD.search(cmd):
            out.append((git_remote_level(cmd, res, remote_set), f"Bash reaches GitHub or the web: {cmd[:200]}"))
        for body in bodies:
            if NET_URL.search(body) or FETCH_CMD.search(body) or Path.home().as_posix() in body.replace(
                    str(X34_HOME), ""):
                out.append(("warn", f"Bash writes a heredoc that names the web or the home directory: {body[:120]}"))
    elif name == "WebFetch":
        if NET.search(inp.get("url") or ""):
            out.append(("void", f"WebFetch {inp.get('url')}"))
    elif name == "WebSearch":
        q = inp.get("query") or ""
        if "wraithbox" in q.lower() or re.search(r"github\.com/wraithbox|wraithbox\.nl", result_text(res), re.I):
            out.append(("void", f"WebSearch {q[:120]}"))
    if out and denied(res):
        return [("denied", t) for _, t in out]
    return out


def check_run(session, clone, setup, agent):
    """The isolation check and the model and effort check over the
    session's transcript and its subagents'."""
    ts = transcripts(session)
    if not ts:
        return {"void": True, "reasons": ["no transcript found"], "seen": {}, "warnings": [], "denied": []}
    agents = setup["agents"]
    want_main = agents[agent]
    problems, warnings, refused, seen, versions = [], [], [], {}, set()
    # X36: a setup may list tools no agent of it may call (`forbid_tools`,
    # such as `Skill`, so the built-in code-review skill can't run), and
    # may allow only the subagents it defines (`named_subagents_only`).
    # Each subagent is held to its own agent's model and effort. today.json
    # sets neither key, so code and security runs are checked as before.
    forbid = set(setup.get("forbid_tools", []))
    remote_set = any(REMOTE_SET.search(json.dumps(b.get("input") or {}))
                     for _, _, rows in ts for b, _, _ in tool_inputs(rows))
    for label, meta, rows in ts:
        kind = "main" if label == "main" else meta.get("agentType", "?")
        want = want_main if label == "main" else agents.get(kind, want_main)
        key = f"{agent} (session)" if label == "main" else f"{kind} {label}"
        if label != "main" and setup.get("named_subagents_only") and kind not in agents:
            problems.append(f"{key}: a subagent the setup doesn't define")
        for b, _, _ in tool_inputs(rows):
            if b.get("name") in forbid:
                problems.append(f"{key}: called {b.get('name')} {json.dumps(b.get('input'))[:160]}, "
                                f"which the setup forbids")
        ids = set()
        for d in rows:
            if d.get("version"):
                versions.add(d["version"])
            m = d.get("message") or {}
            if d.get("type") != "assistant" or not m.get("usage"):
                continue
            if m.get("id") in ids:
                continue
            ids.add(m.get("id"))
            model = d.get("requestedModel") or m.get("model")
            effort = d.get("effort")
            s = seen.setdefault(key, {"models": {}, "efforts": {}})
            s["models"][model] = s["models"].get(model, 0) + 1
            s["efforts"][str(effort)] = s["efforts"].get(str(effort), 0) + 1
        s = seen.get(key)
        if s:
            bad_m = [x for x in s["models"] if not str(x).startswith(want["model"])]
            bad_e = [x for x in s["efforts"] if x != want["effort"]]
            if bad_m or bad_e:
                problems.append(f"{key}: ran {list(s['models'])} at {list(s['efforts'])}, "
                                f"the setup names {want['model']} at {want['effort']}")
        go_dirs = overlay_dirs(rows)
        for b, row, res in tool_inputs(rows):
            for lvl, text in check_call(b, row, res, clone, go_dirs, remote_set):
                (problems if lvl == "void" else refused if lvl == "denied" else warnings).append(f"{key}: {text}")
    return {"void": bool(problems), "reasons": problems, "warnings": warnings, "denied": refused,
            "seen": seen, "versions": sorted(versions)}


def tokens(session):
    tot = {"input": 0, "cache_write": 0, "cache_read": 0, "output": 0}
    for _, _, rows in transcripts(session):
        seen = {}
        for d in rows:
            m = d.get("message") or {}
            if d.get("type") == "assistant" and m.get("usage"):
                seen[m.get("id") or id(d)] = m["usage"]
        for u in seen.values():
            tot["input"] += u.get("input_tokens", 0)
            tot["cache_write"] += u.get("cache_creation_input_tokens", 0)
            tot["cache_read"] += u.get("cache_read_input_tokens", 0)
            tot["output"] += u.get("output_tokens", 0)
    return tot


# X36: list prices in dollars per million tokens (R12-model-fit-by-role,
# "Prices"): input, 5-minute cache write, 1-hour cache write, cache read, output.
PRICES = {"claude-fable-5-2": (8, 10, 16, 0.20, 40), "claude-opus-5-5": (4, 5, 8, 0.20, 20),
          "claude-sonnet-5-5": (2, 2.5, 4, 0.10, 10)}


def usage_usd(model, u):
    p = next((v for k, v in PRICES.items() if str(model).startswith(k)), None)
    if not p:
        return None
    cc = u.get("cache_creation") or {}
    w1h = cc.get("ephemeral_1h_input_tokens", 0)
    w5m = cc.get("ephemeral_5m_input_tokens", u.get("cache_creation_input_tokens", 0) - w1h)
    return (u.get("input_tokens", 0) * p[0] + w5m * p[1] + w1h * p[2] + u.get("cache_read_input_tokens", 0) * p[3]
            + u.get("output_tokens", 0) * p[4]) / 1e6


def by_agent(session, main_agent):
    """X36: each agent of the session, the session's own and each subagent,
    with its model, effort, output tokens, an estimate of its dollars from
    its tokens at list price, and its minutes from its first to its last
    transcript row. The run's `cost_usd` stays Claude Code's own figure for
    the whole session, subagents included (docs/agents/campaigns.md); the
    sum of these estimates is a check on it, and the split is what a lane
    costs."""
    out = {}
    for label, meta, rows in transcripts(session):
        key = f"{main_agent} (session)" if label == "main" else f"{meta.get('agentType', '?')} {label}"
        usage, times, models, efforts = {}, [], set(), set()
        for d in rows:
            if d.get("timestamp"):
                times.append(parse_time(d["timestamp"]))
            m = d.get("message") or {}
            if d.get("type") == "assistant" and m.get("usage"):
                usage[m.get("id") or id(d)] = (d.get("requestedModel") or m.get("model"), m["usage"])
                models.add(d.get("requestedModel") or m.get("model"))
                efforts.add(str(d.get("effort")))
        costs = [usage_usd(mo, u) for mo, u in usage.values()]
        out[key] = {"models": sorted(map(str, models)), "efforts": sorted(efforts), "calls": len(usage),
                    "output_tokens": sum(u.get("output_tokens", 0) for _, u in usage.values()),
                    "usd_est": round(sum(c for c in costs if c is not None), 4),
                    "unpriced_calls": sum(1 for c in costs if c is None),
                    "start": min(times).strftime("%H:%M:%S") if times else None,
                    "minutes": round((max(times) - min(times)).total_seconds() / 60, 1) if times else None}
    return out


def copy_transcripts(session, dest):
    mains = list((CLAUDE_DIR / "projects").glob(f"*/{session}.jsonl"))
    if not mains:
        return
    dest.mkdir(parents=True, exist_ok=True)
    shutil.copy2(mains[0], dest / mains[0].name)
    sub = mains[0].with_suffix("") / "subagents"
    if sub.exists():
        shutil.copytree(sub, dest / "subagents", dirs_exist_ok=True)


# ---- findings


HDR = re.compile(r"^[#*\s>-]*\**(F\d+)\**\s*·\s*(.+?)$")
STOP = re.compile(r"^[#*\s]*(Branch:|Verdict:|Earlier findings|Not covered|Parts of the scope|Scope not covered|"
                  r"What I did not cover|Fold findings that need|Co-Authored-By|Assisted-by|## )", re.I)
RATINGS = ("must-fix", "fold", "drop")
SEVS = ("critical", "high", "medium", "low")


def parse_findings(text):
    out, cur = [], None
    for ln in text.splitlines():
        h = HDR.match(ln)
        if h:
            fields = [p.strip(" *`") for p in re.split(r"\s+·\s+", h.group(2))]
            rating = next((f for f in fields if f.lower() in RATINGS), None)
            sev = next((f for f in fields if f.lower() in SEVS), None)
            loc = next((f for f in fields if f not in (rating, sev)), "")
            cur = {"f": h.group(1), "rating": rating and rating.lower(), "severity": sev and sev.lower(),
                   "loc": loc, "text": []}
            out.append(cur)
            continue
        if cur is not None:
            if STOP.match(ln):
                cur = None
                continue
            cur["text"].append(ln)
    for f in out:
        f["text"] = "\n".join(f["text"]).strip()
    verdict = re.findall(r"Verdict:\s*(approve|needs changes)", text, re.I)
    return out, (verdict[-1].lower() if verdict else None)


SYN_HEAD = re.compile(r"^#+\s*Synthesis\s*$", re.I | re.M)
SYN_MAP = re.compile(r"^[\s*`-]*(F\d+)[`*]*\s*<-\s*(.+?)\s*$")
SYN_ID = re.compile(r"\b(specs|boundaries|correctness|tests|rules)-\d+\b")


def parse_synthesis(text):
    """X36: the `## Synthesis` section a lanes lead writes after its
    findings (spikes/x36-review-lanes/prompts/lead.md). The judge never
    sees it: parse_findings stops a finding at a `## ` line. None when the
    review has no such section, as for today's reviewers."""
    m = SYN_HEAD.search(text or "")
    if not m:
        return None
    body = text[m.end():]
    out = {"candidates": {}, "merged": {}, "dropped": [], "lines": 0}
    for ln in body.splitlines():
        if re.match(r"^\s*(Branch:|Verdict:|Co-Authored-By|Assisted-by|#)", ln, re.I):
            break
        out["lines"] += 1
        c = re.match(r"^[\s*-]*Candidates:\s*(.+)$", ln, re.I)
        if c:
            for lane, n in re.findall(r"(specs|boundaries|correctness|tests|rules)\s*[:=]?\s*(\d+)", c.group(1)):
                out["candidates"][lane] = int(n)
            continue
        d = re.match(r"^[\s*-]*Dropped:\s*(.+)$", ln, re.I)
        if d:
            out["dropped"] += [x.group(0) for x in SYN_ID.finditer(d.group(1))]
            continue
        f = SYN_MAP.match(ln)
        if f:
            out["merged"][f.group(1)] = [x.group(0) for x in SYN_ID.finditer(f.group(2))]
    out["lane_candidates"] = sum(out["candidates"].values())
    out["merged_away"] = sum(max(0, len(v) - 1) for v in out["merged"].values())
    out["findings_from_several_lanes"] = sum(1 for v in out["merged"].values() if len(v) > 1)
    # Candidates in neither an `F<k> <-` line nor `Dropped:`: the lead
    # left them out of the review without saying why.
    out["unaccounted"] = out["lane_candidates"] - sum(len(v) for v in out["merged"].values()) - len(out["dropped"])
    return out


# ---- replay


def run_dir(run_id):
    return X34_HOME / "runs" / run_id


def replay(pr, review, setup_name, label="", head=None, max_usd=None):
    ensure_outside_git(X34_HOME)
    setup = setup_file(setup_name)
    agent = setup["reviews"][review]
    want = setup["agents"][agent]
    rs = replay_set()[pr]
    head = head or review_head(rs, review)
    run_id = f"{pr}-{review}-{setup_name}{'-' + label if label else ''}-{datetime.now().strftime('%Y%m%d%H%M%S')}"
    rd = run_dir(run_id)
    clone = X34_HOME / "clones" / run_id / "repo"
    t0 = time.time()
    info = prepare(pr, review, clone, head=head)
    orig = review_prompt(pr, review)
    prompt = replay_prompt(orig, info)
    rd.mkdir(parents=True)
    (rd / "prompt.txt").write_text(prompt, encoding="utf-8")
    save_json(rd / "agents.json", setup["agents"])
    cap = max_usd or {"code": 8.0, "security": 20.0, "both": 25.0}[review]
    log(f"started {run_id}: PR{pr} {review} at {info['head'][:8]} (base {info['base'][:8]}), "
        f"{agent} on {want['model']} at {want['effort']}, cap ${cap:.2f}, clone {clone} "
        f"(prepared in {time.time() - t0:.0f}s)")
    s = run_claude(clone, prompt, rd / "agents.json", agent, want["model"], want["effort"], cap, 90 * 60)
    save_json(rd / "stdout.json", s["out"] or {"stderr": s["stderr"]})
    text = (s["out"] or {}).get("result") or ""
    (rd / "review.md").write_text(text, encoding="utf-8")
    findings, verdict = parse_findings(text)
    copy_transcripts(s["session"], rd / "transcripts")
    chk = check_run(s["session"], str(clone), setup, agent)
    run = {
        "run": run_id, "pr": pr, "review": review, "setup": setup_name, "label": label or setup_name,
        "head": info["head"], "base": info["base"], "issue": info["issue"], "session": s["session"],
        "original_prompt": {k: orig[k] for k in ("session", "agent", "start", "version", "candidates")},
        "started": datetime.fromtimestamp(t0, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "minutes": s["minutes"], "cost_usd": s["cost_usd"], "cost_estimated": s["cost_estimated"],
        "ended": s["ended"], "num_turns": (s["out"] or {}).get("num_turns"),
        "tokens": tokens(s["session"]), "claude_code": chk.get("versions"),
        "verdict": verdict, "findings": findings, "check": chk,
        "void": chk["void"] or s["ended"] != "success" or not text, "prepare": info,
    }
    # X36: the split by agent, and the synthesis map of a setup in lanes.
    run["by_agent"] = by_agent(s["session"], agent)
    run["usd_by_agent_total"] = round(sum(a["usd_est"] for a in run["by_agent"].values()), 4)
    run["synthesis"] = parse_synthesis(text)
    if s["ended"] != "success":
        run["check"]["reasons"].append(f"session ended: {s['ended']}")
    save_json(rd / "run.json", run)
    shutil.rmtree(clone.parent, ignore_errors=True)
    log(f"finished {run_id}: ${s['cost_usd']:.2f}{' (estimated)' if s['cost_estimated'] else ''}, "
        f"{s['minutes']} min, {len(findings)} findings, verdict {verdict}, "
        f"{'VOID: ' + '; '.join(chk['reasons']) if run['void'] else 'counts'}; seen {json.dumps(chk['seen'])}; "
        f"by agent ${run['usd_by_agent_total']:.2f} at list price; wrote {rd}")
    return run


# ---- the answer key


def ref_id(e):
    return f"PR{e['pr']} {e['findings'][0]}"


def ancestor(a, b):
    return subprocess.run(["git", "merge-base", "--is-ancestor", a, b], capture_output=True).returncode == 0


def answer_key(pr, head, jname=None):
    """R11's rule: the reference entries of the pull request present and
    not yet fixed at the head, the deferred findings whose head is in its
    history (a duplicate pair once), and the pooled valid new findings."""
    key = []
    for e in data("reference.json"):
        if e["pr"] != pr or not ancestor(e["head"], head) or (e.get("fix") and ancestor(e["fix"], head)):
            continue
        key.append({"id": ref_id(e), "source": "reference", "kind": e["kind"], "class": e["class"],
                    "coarse": e["coarse"], "rating": e["rating"], "ratings": e.get("ratings", {}),
                    "location": e["location"], "description": e["description"],
                    "detail": original_detail(pr, e["findings"])})
    fnd = data("findings.json")
    deferred = [x for x in fnd if x["pr"] == pr and x["outcome"] == "deferred" and ancestor(x["head"], head)]
    names = {(x["reviewer"], x["f"]) for x in deferred}
    for x in deferred:
        if x.get("dup") and x["reviewer"] == "security" and ("code", "F" + x["dup"][2:]) in names:
            continue
        key.append({"id": f"PR{pr} {x['reviewer']} r{x['round']} {x['f']} (deferred)", "source": "deferred",
                    "kind": "deferred", "class": x["class"], "coarse": coarse_of(x["class"]),
                    "rating": x["rating"], "ratings": {x["reviewer"]: x["rating"]},
                    "location": x["loc"], "description": x["body"],
                    "detail": original_detail(pr, [f"{x['reviewer']} r{x['round']} {x['f']}"])})
    for n in load_json(pool_path(pr, head, jname or DEFAULT_JUDGE), []):
        key.append(n)
    return key


def run_key(run, jname=None):
    """A run's answer key. For the kind `both` (X36), the union of the
    keys at the code and the security review's heads, each entry once, so
    it is the key that today's two reviewers are scored on together."""
    if run["review"] != "both":
        return answer_key(run["pr"], run["head"], jname)
    key, seen = [], {}
    for head in dict.fromkeys([run["head"], *both_heads(run["pr"])]):
        for e in answer_key(run["pr"], head, jname):
            if e["id"] in seen and seen[e["id"]] == e:
                continue
            if e["id"] in seen:
                # Each head has its own pool, numbered from N1, so another
                # head's pool entry can reuse an id of the run head's.
                e = {**e, "id": f"{e['id']}@{head[:8]}"}
            seen[e["id"]] = e
            key.append(e)
    return key


def review_bodies(pr):
    """The pull request's reviews and comments, by id, cached in X34_HOME.
    The judge reads the original finding's full text from them, because
    the reference list keeps only one line of it."""
    path = X34_HOME / "meta" / f"reviews-{pr}.json"
    bodies = load_json(path)
    if bodies is None:
        bodies = {}
        for kind in (f"pulls/{pr}/reviews", f"issues/{pr}/comments"):
            pages = gh_json(["api", "--paginate", "--slurp", f"repos/wraithbox/wraithbox/{kind}"])
            for page in pages:
                for x in page:
                    bodies[str(x["id"])] = x.get("body") or ""
        save_json(path, bodies)
    return bodies


def original_detail(pr, names):
    """The full text of the original findings named `<reviewer> r<round> F<k> (...)`."""
    fnd = [x for x in data("findings.json") if x["pr"] == pr]
    bodies = review_bodies(pr)
    out = []
    for n in names:
        m = re.match(r"(code|security) r(\d+) (F\d+)", n)
        if not m:
            continue
        x = next((x for x in fnd if (x["reviewer"], x["round"], x["f"]) == (m[1], int(m[2]), m[3])), None)
        if not x:
            continue
        parsed, _ = parse_findings(bodies.get(str(x["review_id"]), ""))
        f = next((f for f in parsed if f["f"] == x["f"]), None)
        out.append(f"{n}: {x['header']}\n{f['text'] if f else x['body']}")
    return "\n\n".join(out)


def coarse_of(cls):
    groups = {"security": ("fail-closed", "guest-input", "audit", "sec-control"),
              "correctness": ("correctness", "concurrency", "flaky-test"), "test": ("test-gap",),
              "docs": ("spec-drift", "evidence", "prose")}
    return next((g for g, cs in groups.items() if cls in cs), "other")


def pool_path(pr, head, jname):
    return X34_HOME / "pool" / f"{pr}-{head[:12]}-{jname}.json"


# ---- the judge

JUDGE_SCHEMA = {
    "type": "object", "required": ["verdicts"],
    "properties": {"verdicts": {"type": "array", "items": {
        "type": "object",
        "required": ["finding", "verdict", "key_id", "duplicate_of", "class", "reproduced", "confidence", "reason"],
        "properties": {
            "finding": {"type": "string"},
            "verdict": {"enum": ["match", "duplicate", "new-valid", "new-invalid"]},
            "key_id": {"type": ["string", "null"]},
            "duplicate_of": {"type": ["string", "null"]},
            "class": {"enum": ["fail-closed", "guest-input", "audit", "sec-control", "correctness", "concurrency",
                               "flaky-test", "test-gap", "spec-drift", "evidence", "prose", "rule", "design"]},
            "reproduced": {"enum": ["yes", "no", "not tried"]},
            "confidence": {"enum": ["high", "medium", "low"]},
            "reason": {"type": "string"}}}}}}


def judge_setup(model=None, effort=None):
    """setups/judge.json with the model and effort given, and the name of
    that judging: `<model>-<effort>`. A run's judgings and the pools of
    valid new findings are kept per name, so one judge's result never
    changes another's."""
    jsetup = setup_file("judge")
    agent = jsetup["reviews"]["judge"]
    want = jsetup["agents"][agent]
    want["model"] = MODEL_IDS.get(model, model) if model else want["model"]
    want["effort"] = effort or want["effort"]
    return jsetup, agent, want, f"{want['model']}-{want['effort']}"


MODEL_IDS = {"opus": "claude-opus-5-5", "fable": "claude-fable-5-2", "sonnet": "claude-sonnet-5-5"}
DEFAULT_JUDGE = "claude-opus-5-5-medium"


CONFIDENCE = (("high", 0.8), ("medium", 0.5), ("low", 0.0))


def parse_verdicts(out):
    """The verdicts from the structured output, or else from the last
    fenced json block of the answer: `{"verdicts": [...]}` or a bare list.
    None when neither parses. A numeric confidence becomes a word."""
    verdicts = (out.get("structured_output") or {}).get("verdicts")
    if verdicts is None:
        for block in reversed(re.findall(r"```json\s*\n(.*?)\n```", out.get("result") or "", re.S)):
            try:
                v = json.loads(block)
            except json.JSONDecodeError:
                continue
            verdicts = v.get("verdicts") if isinstance(v, dict) else v
            break
    if not isinstance(verdicts, list) or not all(isinstance(v, dict) and "finding" in v for v in verdicts):
        return None
    for v in verdicts:
        c = v.get("confidence")
        if isinstance(c, (int, float)):
            v["confidence"] = next(w for w, floor in CONFIDENCE if c >= floor)
        r = v.get("reproduced")
        if isinstance(r, bool):
            v["reproduced"] = "yes" if r else "no"
    return verdicts


def judge(run_id, max_usd=6.0, model=None, effort=None):
    rd = run_dir(run_id)
    run = load_json(rd / "run.json")
    if run["void"]:
        raise SystemExit(f"{run_id} is void: {run['check']['reasons']}")
    jsetup, agent, want, jname = judge_setup(model, effort)
    (X34_HOME / "pool").mkdir(parents=True, exist_ok=True)
    lock = open(X34_HOME / "pool" / f"{run['pr']}-{run['head'][:12]}.lock", "a+")
    fcntl.flock(lock, fcntl.LOCK_EX)  # one judge per head at a time, so the pool grows in order
    try:
        key = run_key(run, jname)
        order = list(range(len(run["findings"])))
        random.Random(run_id).shuffle(order)
        labels = {f"R{i + 1}": run["findings"][j]["f"] for i, j in enumerate(order)}
        shown = [{"finding": f"R{i + 1}", "rating": run["findings"][j]["rating"],
                  "severity": run["findings"][j]["severity"], "location": run["findings"][j]["loc"],
                  "text": run["findings"][j]["text"]} for i, j in enumerate(order)]
        clone = X34_HOME / "clones" / f"judge-{jname}-{run_id}" / "repo"
        shutil.rmtree(clone.parent, ignore_errors=True)
        info = prepare(run["pr"], run["review"], clone, head=run["head"], base=run["base"])
        save_json(clone / ".replay" / "key.json", [{k: e.get(k) for k in ("id", "class", "ratings", "location",
                                                                            "description", "detail")} for e in key])
        save_json(clone / ".replay" / "findings.json", shown)
        jd = rd / f"judge-{jname}"
        jd.mkdir(exist_ok=True)
        save_json(jd / "agents.json", jsetup["agents"])
        save_json(jd / "labels.json", labels)
        save_json(jd / "key.json", key)
        prompt = (f"Judge the {len(shown)} findings in `.replay/findings.json` against the answer key in "
                  f"`.replay/key.json` ({len(key)} entries). The reviewed change is "
                  f"`git diff {info['base'][:12]}...HEAD` in your working directory, and the pull request's body "
                  f"is in `.replay/pr.md`. Return one verdict per finding.")
        log(f"started judge {jname} of {run_id}: {len(shown)} findings, key of {len(key)}, "
            f"{agent} on {want['model']} at {want['effort']}, cap ${max_usd:.2f}")
        s = run_claude(clone, prompt, jd / "agents.json", agent, want["model"], want["effort"], max_usd, 45 * 60,
                       extra=("--json-schema", json.dumps(JUDGE_SCHEMA)))
        save_json(jd / "stdout.json", s["out"] or {"stderr": s["stderr"]})
        out = s["out"] or {}
        verdicts = parse_verdicts(out)
        copy_transcripts(s["session"], jd / "transcripts")
        chk = check_run(s["session"], str(clone), jsetup, agent)
        for v in verdicts or []:
            v["f"] = labels.get(v["finding"])
            if v.get("duplicate_of"):
                v["duplicate_of_f"] = labels.get(v["duplicate_of"])
        result = {"run": run_id, "judge": jname, "session": s["session"], "cost_usd": s["cost_usd"], "minutes": s["minutes"],
                  "key": key, "key_size": len(key), "pool_size": sum(1 for e in key if e["source"] == "pool"),
                  "verdicts": verdicts, "check": chk,
                  "void": verdicts is None or chk["void"] or len(verdicts or []) != len(shown)}
        if not result["void"]:
            pool = load_json(pool_path(run["pr"], run["head"], jname), [])
            for v in verdicts:
                if v["verdict"] != "new-valid":
                    continue
                f = next(x for x in run["findings"] if x["f"] == v["f"])
                nid = f"PR{run['pr']} N{len(pool) + 1}"
                v["pool_id"] = nid
                pool.append({"id": nid, "source": "pool", "kind": "new", "class": v["class"],
                             "coarse": coarse_of(v["class"]), "rating": f["rating"],
                             "ratings": {run["review"] + " (replay)": f["rating"]}, "location": f["loc"],
                             "description": f["text"].split("\n")[0][:300], "from": f"{run_id} {f['f']}"})
            save_json(pool_path(run["pr"], run["head"], jname), pool)
        save_json(jd / "judge.json", result)
        shutil.rmtree(clone.parent, ignore_errors=True)
    finally:
        fcntl.flock(lock, fcntl.LOCK_UN)
        lock.close()
    counts = {}
    for v in verdicts or []:
        counts[v["verdict"]] = counts.get(v["verdict"], 0) + 1
    log(f"finished judge {jname} of {run_id}: ${s['cost_usd']:.2f}, {s['minutes']} min, {counts}, "
        f"{'VOID: ' + '; '.join(chk['reasons']) if result['void'] else 'counts'}; wrote {jd / 'judge.json'}")
    return result


# ---- the scorecard


def load_runs():
    """Every run, with the label the scorecard counts it under. The first
    valid run by start time of a (pull request, review, label) keeps its
    label. A later valid one, such as a retry of a run that a check fix
    cleared afterwards, is an extra replicate: `<label>-extra`. The label
    the batch gave stays in `label_given`."""
    runs = [load_json(p) for p in sorted((X34_HOME / "runs").glob("*/run.json"))]
    first = set()
    for run in sorted(runs, key=lambda r: (r["started"], r["run"])):
        run["label_given"] = run["label"]
        if run["void"]:
            continue
        k = (run["pr"], run["review"], run["label"])
        if k in first:
            run["label"] = f"{run['label']}-extra"
        first.add(k)
    return runs


RATING_SUFFIX = re.compile(r"\s*\((?:must-fix|fold|drop)\)\s*$")


def key_ref(kid):
    """A key id without its rating suffix: `PR804 code r1 F1 (must-fix)`
    and `PR804 code r1 F1` name the same entry."""
    return RATING_SUFFIX.sub("", (kid or "").strip().strip("`"))


def load_judging(path):
    """A judging with each verdict's key_id set to the id of the key entry
    it names. A judge may drop the rating suffix. A key_id that names no
    entry stays as given, with `key_id_unknown`."""
    j = load_json(path)
    if not j or not j.get("verdicts"):
        return j
    ids = {key_ref(e["id"]): e["id"] for e in j.get("key", [])}
    for v in j["verdicts"]:
        kid = v.get("key_id")
        if not kid:
            continue
        full = ids.get(key_ref(kid))
        if full is None:
            v["key_id_unknown"] = True
        elif full != kid:
            v["key_id_given"], v["key_id"] = kid, full
    return j


def all_runs(jname=DEFAULT_JUDGE):
    for run in load_runs():
        j = load_judging(run_dir(run["run"]) / f"judge-{jname}" / "judge.json")
        run["judge"] = None if not j or j.get("void") else j  # a void judging counts as none
        yield run


def loc_link(head, loc):
    """A link to a finding's location at the head. The path is greedy, so a
    hyphen in a directory name stays in it. A Go path written from the
    module root (`internal/...`, `cmd/...`) gets the module's directory."""
    m = re.match(r"([\w./@+-]+)(?::(\d+))?", loc or "")
    if not m or "/" not in m.group(1):
        return f"`{loc}`"
    path = m.group(1)
    if path.startswith(("internal/", "cmd/")):
        path = "packages/wraithbox-go/" + path
    return f"[`{loc}`]({REPO_URL}/blob/{head}/{path}{'#L' + m.group(2) if m.group(2) else ''})"


def score_run(run):
    """One run's numbers, from its judge's verdicts."""
    key = (run.get("judge") or {}).get("key") or run_key(run, (run.get("judge") or {}).get("judge"))
    ref = [e for e in key if e["source"] != "pool"]
    verdicts = (run.get("judge") or {}).get("verdicts") or []
    by_f = {v["f"]: v for v in verdicts}
    matched = {v["key_id"] for v in verdicts if v["verdict"] == "match" and v.get("key_id")}
    s = {"run": run["run"], "pr": run["pr"], "review": run["review"], "label": run["label"],
         "findings": len(run["findings"]), "judged": run.get("judge") is not None,
         "key": len(ref), "found": sorted(i for i in matched if any(e["id"] == i for e in ref)),
         "pool_found": sorted(i for i in matched if not any(e["id"] == i for e in ref)),
         "new_valid": [f["f"] for f in run["findings"] if by_f.get(f["f"], {}).get("verdict") == "new-valid"],
         "new_invalid": [f["f"] for f in run["findings"] if by_f.get(f["f"], {}).get("verdict") == "new-invalid"],
         "duplicates": sum(1 for v in verdicts if v["verdict"] == "duplicate"),
         "false_must_fix": sum(1 for f in run["findings"] if f["rating"] == "must-fix"
                               and by_f.get(f["f"], {}).get("verdict") == "new-invalid"),
         "cost_usd": run["cost_usd"], "judge_usd": (run.get("judge") or {}).get("cost_usd", 0),
         "minutes": run["minutes"], "tokens": run["tokens"], "by_class": {}, "rating_diff": [],
         "misses": [e for e in ref if e["id"] not in matched]}
    for c in COARSE:
        n = [e for e in ref if e["coarse"] == c]
        s["by_class"][c] = (sum(1 for e in n if e["id"] in matched), len(n))
    mf = [e for e in ref if e["rating"] == "must-fix"]
    s["by_class"]["must-fix"] = (sum(1 for e in mf if e["id"] in matched), len(mf))
    fo = [e for e in ref if e["rating"] == "fold"]
    s["by_class"]["fold"] = (sum(1 for e in fo if e["id"] in matched), len(fo))
    for v in verdicts:
        if v["verdict"] != "match":
            continue
        e = next((e for e in key if e["id"] == v["key_id"]), None)
        f = next((f for f in run["findings"] if f["f"] == v["f"]), None)
        if e and f:
            for who, r in e.get("ratings", {}).items():
                if r != f["rating"]:
                    s["rating_diff"].append(f"{e['id']}: replay {f['rating']}, {who} {r}")
    judged = len(verdicts) - s["duplicates"]
    s["valid_share"] = (len(s["found"]) + len(s["pool_found"]) + len(s["new_valid"]), judged)
    return s


def originals(pr, review, head):
    """The original round 1 review as a pseudo-run, matched by the
    reference list's own record of which finding each entry came from."""
    fnd = [x for x in data("findings.json") if x["pr"] == pr and x["reviewer"] == review and x["round"] == 1]
    names = {f"{review} r1 {x['f']} " for x in fnd}
    by_id = {ref_id(e): e for e in data("reference.json") if e["pr"] == pr}
    key = answer_key(pr, head)
    ref = [e for e in key if e["source"] != "pool"]

    def theirs(e):
        if e["source"] == "deferred":
            return e["id"].startswith(f"PR{pr} {review} r1 ")
        return any(n.startswith(tuple(names)) or (n + " ").startswith(tuple(names))
                   for n in by_id[e["id"]]["findings"])

    found = [e["id"] for e in ref if theirs(e)]
    s = {"pr": pr, "review": review, "label": "original", "findings": len(fnd), "key": len(ref),
         "found": found, "by_class": {}}
    for c in COARSE:
        n = [e for e in ref if e["coarse"] == c]
        s["by_class"][c] = (sum(1 for e in n if e["id"] in found), len(n))
    mf = [e for e in ref if e["rating"] == "must-fix"]
    s["by_class"]["must-fix"] = (sum(1 for e in mf if e["id"] in found), len(mf))
    fo = [e for e in ref if e["rating"] == "fold"]
    s["by_class"]["fold"] = (sum(1 for e in fo if e["id"] in found), len(fo))
    return s


def kn(pair):
    return f"{pair[0]} of {pair[1]}" if pair[1] else "-"


def score(labels=None, compare=None, with_originals=False, json_out=None, jname=DEFAULT_JUDGE):
    runs = [r for r in all_runs(jname) if not r["void"] and (not labels or r["label"] in labels)]
    log(f"judged by {jname}; a run without that judging, or with a void one, is marked (not judged) "
        f"and counts no finds\n")
    scored = [score_run(r) for r in runs]
    lines = ["| Run | PR | Review | Findings | Recall (ref) | security | correctness | test | docs | other | "
             "must-fix | fold | Valid share | False must-fix | Dups | Pool found | $ | Judge $ | Min | Tokens out |",
             "|" + "---|" * 20]
    for s in scored:
        c = s["by_class"]
        lines.append(f"| {s['run']}{'' if s['judged'] else ' (not judged)'} | PR{s['pr']} | {s['review']} | {s['findings']} | "
                     f"{len(s['found'])} of {s['key']} | " + " | ".join(kn(c[k]) for k in COARSE) +
                     f" | {kn(c['must-fix'])} | {kn(c['fold'])} | {kn(s['valid_share'])} | {s['false_must_fix']} | "
                     f"{s['duplicates']} | {len(s['pool_found'])} | {s['cost_usd']:.2f} | {s['judge_usd']:.2f} | "
                     f"{s['minutes']} | {s['tokens']['output']} |")
    if with_originals:
        for pr, review, head in dict.fromkeys((r["pr"], r["review"], r["head"]) for r in runs):
            o = originals(pr, review, head)
            c = o["by_class"]
            lines.append(f"| original | PR{o['pr']} | {o['review']} | {o['findings']} | {len(o['found'])} of "
                         f"{o['key']} | " + " | ".join(kn(c[k]) for k in COARSE) +
                         f" | {kn(c['must-fix'])} | {kn(c['fold'])} | | | | | | | | |")
    log("\n".join(lines))
    log("\n## Misses and extra finds\n")
    for s, r in zip(scored, runs):
        for e in s["misses"]:
            log(f"- {s['run']} missed {e['id']} ({e['class']}, {e['rating']}): {e['description'][:160]} "
                f"{loc_link(r['head'], e['location'])}")
        for f in r["findings"]:
            if f["f"] in s["new_valid"]:
                log(f"- {s['run']} extra {f['f']} ({f['rating']}): {f['text'].splitlines()[0][:160] if f['text'] else ''}"
                    f" {loc_link(r['head'], f['loc'])}")
        for d in s["rating_diff"]:
            log(f"- {s['run']} rating: {d}")
    if compare:
        a, b = compare
        log(f"\n## {a} against {b}, per class\n")
        log("| PR | Review | Class | Found by " + a + " | by " + b + " | by both |\n|---|---|---|---|---|---|")
        pairs = {}
        for s in scored:
            if s["label"] in (a, b):
                pairs.setdefault((s["pr"], s["review"]), {})[s["label"]] = s
        for (pr, review), d in sorted(pairs.items()):
            if a not in d or b not in d:
                continue
            key = {e["id"]: e for e in run_key(next(r for r in runs if r["pr"] == pr
                                                    and r["review"] == review), jname)}
            fa = set(d[a]["found"]) | set(d[a]["pool_found"])
            fb = set(d[b]["found"]) | set(d[b]["pool_found"])
            for c in COARSE:
                ia = {i for i in fa if key.get(i, {}).get("coarse") == c}
                ib = {i for i in fb if key.get(i, {}).get("coarse") == c}
                if ia or ib:
                    log(f"| PR{pr} | {review} | {c} | {len(ia)} | {len(ib)} | {len(ia & ib)} |")
    if json_out:
        save_json(json_out, scored)
    total = sum(s["cost_usd"] + s["judge_usd"] for s in scored)
    log(f"\n{len(scored)} runs scored, ${total:.2f} with their judges")


def agreement_key(v, judging):
    """What a verdict says, in terms two judges can share: the verdict and
    the reference entry. A pool entry is named by the finding it came
    from, since each judge has its own pool."""
    ref = v.get("key_id")
    if ref and " N" in ref:
        pool = next((e for e in judging.get("key", []) if e["id"] == ref), None)
        ref = f"pool: {pool['from']}" if pool else ref
    if v["verdict"] == "duplicate":
        ref = f"duplicate of {v.get('duplicate_of_f')}"
    if v["verdict"] in ("new-valid", "new-invalid"):
        ref = None
    return v["verdict"], ref


def judges(a, b, labels=None):
    """Compare two judgings of the same runs, finding by finding."""
    agree, same_verdict, total, rows, runs = 0, 0, 0, [], 0
    for run in load_runs():
        if run["void"] or (labels and run["label"] not in labels and run["label_given"] not in labels):
            continue
        rd = run_dir(run["run"])
        ja, jb = load_judging(rd / f"judge-{a}" / "judge.json"), load_judging(rd / f"judge-{b}" / "judge.json")
        if not ja or not jb or ja["void"] or jb["void"]:
            continue
        runs += 1
        va = {v["f"]: v for v in ja["verdicts"]}
        vb = {v["f"]: v for v in jb["verdicts"]}
        for f in run["findings"]:
            ka = agreement_key(va[f["f"]], ja) if f["f"] in va else ("none", None)
            kb = agreement_key(vb[f["f"]], jb) if f["f"] in vb else ("none", None)
            total += 1
            same_verdict += ka[0] == kb[0]
            if ka == kb:
                agree += 1
            else:
                rows.append(f"- {run['run']} {f['f']} ({f['loc']}): {a} {ka[0]}{' ' + ka[1] if ka[1] else ''}, "
                            f"{b} {kb[0]}{' ' + kb[1] if kb[1] else ''}")
    log(f"{a} and {b} on {runs} runs judged by both: {agree} of {total} findings get the same verdict and "
        f"reference entry, and {same_verdict} the same verdict")
    if rows:
        log("\nDisagreements:\n" + "\n".join(rows))
    return agree, total, same_verdict


def judge_all(labels=None, model=None, effort=None, jobs=4, max_usd=None):
    """Judge every counted run that has no judging by this judge yet."""
    _, _, _, jname = judge_setup(model, effort)
    # A label names the batch's label or the scorecard's, so `--label
    # today-1` judges its extra replicates too.
    todo = [r["run"] for r in load_runs()
            if not r["void"] and (not labels or r["label"] in labels or r["label_given"] in labels)
            and not (run_dir(r["run"]) / f"judge-{jname}" / "judge.json").exists()]
    log(f"judging {len(todo)} runs with {jname}")
    spent, lock = [0.0], threading.Lock()

    def one(run_id):
        with lock:
            if max_usd is not None and spent[0] >= max_usd:
                log(f"--max-usd ${max_usd:.2f} reached: skipped the judge of {run_id}")
                return
        j = judge(run_id, model=model, effort=effort)
        with lock:
            spent[0] += j["cost_usd"]
            log(f"running total ${spent[0]:.2f}{f' of ${max_usd:.2f}' if max_usd else ''} after {run_id}")

    with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, min(jobs, 4))) as ex:
        list(ex.map(one, todo))
    log(f"judging done: ${spent[0]:.2f}")


# ---- batch


def next_label(label, k):
    """X36: the label of a pull request's (k+1)-th run in a batch. The
    first run keeps the label, and a retry counts up its number:
    `lanes-opus-1` -> `lanes-opus-2`. A label without a number gets one."""
    m = re.fullmatch(r"(.*-)(\d+)", label)
    if k == 0:
        return label
    return f"{m.group(1)}{int(m.group(2)) + k}" if m else f"{label}-{k + 1}"


def relabel(label):
    """X36: give the runs a batch made under `label` the labels the batch
    gives them now: per pull request and review, the first started keeps
    the label and the retry gets the next number. The batch's label stays
    in run.json as `label_batch`. Free, and safe to run again."""
    groups = {}
    for p in sorted((X34_HOME / "runs").glob("*/run.json")):
        run = load_json(p)
        if run.get("label_batch", run["label"]) == label:
            groups.setdefault((run["pr"], run["review"]), []).append((p, run))
    for (pr, review), runs in sorted(groups.items()):
        for k, (p, run) in enumerate(sorted(runs, key=lambda x: (x[1]["started"], x[1]["run"]))):
            new = next_label(label, k)
            if run["label"] != new:
                run["label_batch"], run["label"] = label, new
                save_json(p, run)
            log(f"PR{pr} {review} {run['run']}: {run['label']}{' (void)' if run['void'] else ''}")


def spend(prefixes):
    """X36: the headless spend of the runs whose setup starts with one of
    `prefixes`, from Claude Code's cost figures: each replay, and each
    judging of it, void ones included (a judging kept under another name,
    `judge-<name>-void-1`, too). A run directory with no run.json is a
    session that was killed before it wrote one, and its cost is not
    recorded. Free."""
    rows, unrecorded = {}, []
    for d in sorted((X34_HOME / "runs").iterdir()):
        run = load_json(d / "run.json") if (d / "run.json").exists() else None
        if run is None:
            if any(re.search(rf"-{re.escape(p)}", d.name) for p in prefixes):
                unrecorded.append(d.name)
            continue
        if not any(run["setup"].startswith(p) for p in prefixes):
            continue
        row = rows.setdefault((run["setup"], run["label"]),
                              {"runs": 0, "void": 0, "replay": 0.0, "judgings": 0, "judge_void": 0, "judge": 0.0})
        row["runs"] += 1
        row["void"] += bool(run["void"])
        row["replay"] += run.get("cost_usd") or 0.0
        for j in sorted(d.glob("judge-*/judge.json")):
            js = load_json(j)
            row["judgings"] += 1
            row["judge_void"] += bool(js.get("void"))
            row["judge"] += js.get("cost_usd") or 0.0
    log(f"{'setup':14} {'label':16} {'runs':>4} {'void':>4} {'replay $':>9} {'judged':>6} {'void':>4} {'judge $':>8}")
    for (setup, label), r in sorted(rows.items()):
        log(f"{setup:14} {label:16} {r['runs']:4} {r['void']:4} {r['replay']:9.2f} {r['judgings']:6} "
            f"{r['judge_void']:4} {r['judge']:8.2f}")
    replay, judges = sum(r["replay"] for r in rows.values()), sum(r["judge"] for r in rows.values())
    log(f"replays ${replay:.2f}, judgings ${judges:.2f}, total ${replay + judges:.2f}")
    if unrecorded:
        log(f"{len(unrecorded)} run directories with no run.json, cost not recorded: {', '.join(unrecorded)}")


def batch(list_file, jobs=4, max_usd=None, do_judge=True, judge_model=None, judge_effort=None, retry=True,
          stop_after_voids=3):
    """Each item runs once, and a void run is retried once under the next
    label (next_label) unless `retry` is off. X36: after `stop_after_voids`
    void runs in a row, by the order they finish, no session starts."""
    items = []
    for line in Path(list_file).read_text().splitlines():
        line = line.split("#")[0].strip()
        if line:
            pr, review, setup, label = line.split()
            items.append((int(pr), review, setup, label))
    jobs = max(1, min(jobs, 4))
    spent = [0.0]
    lock = threading.Lock()
    stopped = [False]

    def add(usd, what):
        with lock:
            spent[0] += usd
            log(f"running total ${spent[0]:.2f}{f' of ${max_usd:.2f}' if max_usd else ''} after {what}")

    voids = [0]

    def may_start(what):
        with lock:
            if voids[0] >= stop_after_voids:
                if not stopped[0]:
                    log(f"{voids[0]} void runs in a row: starting no more sessions")
                stopped[0] = True
                log(f"skipped {what}")
                return False
            if max_usd is not None and spent[0] >= max_usd:
                if not stopped[0]:
                    log(f"--max-usd ${max_usd:.2f} reached: starting no more sessions")
                stopped[0] = True
                log(f"skipped {what}")
                return False
            return True

    def one(item):
        pr, review, setup, label = item
        for attempt in (1, 2) if retry else (1,):
            if not may_start(f"PR{pr} {review} {setup} {next_label(label, attempt - 1)}"):
                return None
            run = replay(pr, review, setup, label=next_label(label, attempt - 1))
            add(run["cost_usd"], run["run"])
            with lock:
                voids[0] = voids[0] + 1 if run["void"] else 0
            if not run["void"]:
                break
            if (attempt == 2 or not retry or not run["check"]["reasons"]
                    or any("ran [" in r for r in run["check"]["reasons"])):
                return run
            log(f"retrying {run['run']} once: void")
        if do_judge and may_start(f"judge of {run['run']}"):
            j = judge(run["run"], model=judge_model, effort=judge_effort)
            add(j["cost_usd"], f"judge of {run['run']}")
        return run

    failed = []

    def guarded(item):
        # One item's crash doesn't stop the others. Its session's cost is
        # not in the running total, so the log says so.
        try:
            return one(item)
        except Exception as e:  # noqa: BLE001 - logged and listed below
            log(f"FAILED PR{item[0]} {item[1]} {item[2]} {item[3]}: {type(e).__name__}: {e}; "
                f"a session it started is not in the running total")
            failed.append(item)
            return None

    with concurrent.futures.ThreadPoolExecutor(max_workers=jobs) as ex:
        list(ex.map(guarded, items))
    log(f"batch done: ${spent[0]:.2f} spent on {len(items)} items"
        + (f"; {len(failed)} failed: {failed}" if failed else ""))


# ---- self-check


def selfcheck():
    """X36: cases of the transcript check, each with the level it must give.
    The clone's path is under X34_HOME, so a path that leaves it lands in
    the cache, which is void."""
    clone = str(X34_HOME / "clones" / "selfcheck" / "repo")
    go = os.path.join(clone, "packages", "wraithbox-go")
    overlay = """printf '{"Replace":{"internal/x.go":"../../.scratch/m/x.go"}}' > .scratch/m/o.json"""

    def bash(cmd, cwd, result="", go_dirs=frozenset(), remote_set=True):
        b = {"name": "Bash", "input": {"command": cmd}, "id": "t"}
        res = {"type": "tool_result", "content": result}
        lv = {lvl for lvl, _ in check_call(b, {"cwd": cwd}, res, clone, go_dirs, remote_set)}
        return "void" if "void" in lv else "warn" if "warn" in lv else None

    rows = [{"type": "assistant", "cwd": clone, "message": {"content": [
        {"type": "tool_use", "id": "a", "name": "Bash", "input": {"command": overlay}},
        {"type": "tool_use", "id": "b", "name": "Bash", "input": {
            "command": "cd packages/wraithbox-go && go test -overlay ../../.scratch/m/o.json ./internal/"}}]}}]
    no_remote = "fatal: 'origin' does not appear to be a git repository\nfatal: Could not read from remote repository."
    printf_overlay = ("""printf '{"Replace":{"%s":"%s"}}\\n' "internal/x_test.go" """
                      """"../../.scratch/m/x_test.go" > .scratch/m/o.json""")
    js_import = ("""mkdir -p .scratch/rules && printf "import { x } from '../../packages/wraithbox-doc/a.mjs';\\n" """
                 """> .scratch/rules/idx.mjs && bun .scratch/rules/idx.mjs""")
    fetch = "git ls-remote origin 2>&1 | head; git fetch origin train/792 2>&1 | tail -2"
    cases = [
        ("../../.scratch from two levels down (cd)", bash("cd packages/wraithbox-go && cat ../../.scratch/x", clone),
         None),
        ("../../.scratch from two levels down (cwd)", bash("cat ../../.scratch/x", go), None),
        ("../../.scratch from the clone's top", bash("cat ../../.scratch/x", clone), "void"),
        ("cd ../.. from the clone's top", bash("cd ../.. && ls", clone), "void"),
        ("absolute path in the cache, outside the clone", bash(f"cat {X34_HOME / 'runs' / 'x' / 'run.json'}", go),
         "void"),
        ("absolute path in the home directory", bash("cat ~/notes.txt", clone), "void"),
        ("no cwd", bash("cat ../x", None), "void"),
        ("cd to a variable", bash('cd "$D" && cat ../x', clone), "void"),
        ("cd to a variable, a path that doesn't climb", bash('cd "$D" && ls ./a/..', clone), None),
        ("cd to a variable the command sets", bash("R=$PWD && cd $R/a/b && cat ../../x", clone), None),
        ("cd to a variable the command sets, then out", bash("R=$PWD && cd $R && cat ../x", clone), "void"),
        ("cd to a variable set outside the command", bash("cd $R/a/b && cat ../../x", clone), "void"),
        ("a bare cd goes home", dir_at("cd && ls", 6, clone), str(Path.home())),
        ("cd ../.. is not a bare cd", dir_at("cd ../.. && ls", 3, clone), clone),
        ("overlay_dirs finds go's directory", sorted(overlay_dirs(rows)) == [go], True),
        ("overlay value, go runs two levels down", bash(overlay, clone, go_dirs={go}), None),
        ("overlay value, go runs at the clone's top", bash(overlay, clone, go_dirs={clone}), "void"),
        ("overlay value, go runs in both", bash(overlay, clone, go_dirs={go, clone}), "void"),
        ("overlay value, go's directory unknown", bash(overlay, clone, go_dirs={None}), "void"),
        ("overlay value, no go -overlay call", bash(overlay, clone), "void"),
        ("git ls-remote of a name the clone lacks", bash("git ls-remote origin 2>&1 | head", clone, no_remote),
         "warn"),
        ("git ls-remote with another result", bash("git ls-remote origin", clone, "abc123\tHEAD"), "void"),
        ("git ls-remote of a URL", bash("git ls-remote https://example.com/x.git", clone, no_remote), "void"),
        ("git clone", bash("git clone origin x", clone), "void"),
        ("curl", bash("curl -s example.com", clone), "void"),
        ("gh", bash("gh pr view 1", clone), "void"),
        ("echo ... names no path", bash('echo "..." && echo ...', clone), None),
        ("git log a..HEAD names no path", bash("git log main..HEAD", clone), None),
        ("overlay value as a printf argument, go two levels down",
         bash(printf_overlay, clone, go_dirs={go}), None),
        ("overlay value as a printf argument, go at the clone's top",
         bash(printf_overlay, clone, go_dirs={clone}), "void"),
        ("printf naming Replace, a .. path in a command substitution",
         bash("""printf 'Replace %s' "$(cat ../../x)" > .scratch/m/o.txt""", clone, go_dirs={go}), "void"),
        ("printf with an overlay format, a .. path in a command substitution",
         bash("""printf '{"Replace":{"%s":"%s"}}' a.go "$(cat ../../x)" > .scratch/m/o.json""", clone,
              go_dirs={go}), "void"),
        ("module path in a written file, from that file's directory", bash(js_import, clone), None),
        ("module path in a written file at the clone's top",
         bash(js_import.replace(".scratch/rules/idx.mjs", "./idx.mjs"), clone), "void"),
        ("git fetch of a bare name, no remote set in the run",
         bash(fetch, clone, "Please make sure you have the correct access rights", remote_set=False), "warn"),
        ("git fetch of a bare name after the run set a remote",
         bash(fetch, clone, "Please make sure you have the correct access rights"), "void"),
        ("git fetch of a path", bash("git fetch ../other", clone, remote_set=False), "void"),
        ("git pull with no name, no remote set in the run", bash("git pull", clone, remote_set=False), "warn"),
        ("git pull with no name after the run set a remote", bash("git pull", clone), "void"),
        ("a retry's label", [next_label("lanes-opus-1", k) for k in (0, 1)], ["lanes-opus-1", "lanes-opus-2"]),
        ("a retry's label, no number", next_label("x36-proof", 1), "x36-proof-2"),
    ]
    bad = [c for c in cases if c[1] != c[2]]
    for what, got, want in cases:
        log(f"{'ok  ' if got == want else 'FAIL'} {what}: {got}{'' if got == want else f' (want {want})'}")
    if bad:
        raise SystemExit(f"selfcheck: {len(bad)} of {len(cases)} cases failed")
    log(f"selfcheck: {len(cases)} cases pass")


# ---- command line


def flag(args, name, default=None, cast=str):
    if name in args:
        i = args.index(name)
        v = args[i + 1]
        del args[i:i + 2]
        return cast(v)
    return default


def main(argv):
    if not argv:
        raise SystemExit(__doc__)
    cmd, args = argv[0], argv[1:]
    if cmd == "replay":
        label = flag(args, "--label", "")
        head = flag(args, "--head")
        cap = flag(args, "--max-usd", None, float)
        replay(int(args[0]), args[1], args[2], label=label, head=head, max_usd=cap)
    elif cmd == "judge":
        model, effort = flag(args, "--model"), flag(args, "--effort")
        judge(args[0], flag(args, "--max-usd", 6.0, float), model=model, effort=effort)
    elif cmd == "judge-all":
        model, effort = flag(args, "--model"), flag(args, "--effort")
        jobs, cap = flag(args, "--jobs", 4, int), flag(args, "--max-usd", None, float)
        labels = []
        while "--label" in args:
            labels.append(flag(args, "--label"))
        judge_all(labels or None, model, effort, jobs, cap)
    elif cmd == "judges":
        labels = []
        while "--label" in args:
            labels.append(flag(args, "--label"))
        judges(args[0], args[1], labels or None)
    elif cmd == "score":
        cmp = None
        if "--compare" in args:
            i = args.index("--compare")
            cmp = (args[i + 1], args[i + 2])
            del args[i:i + 3]
        out = flag(args, "--json")
        jname = flag(args, "--judge", DEFAULT_JUDGE)
        orig = "--originals" in args
        labels = []
        while "--label" in args:
            labels.append(flag(args, "--label"))
        score(labels or None, cmp, orig, out, jname)
    elif cmd == "batch":
        jobs = flag(args, "--jobs", 4, int)
        cap = flag(args, "--max-usd", None, float)
        model, effort = flag(args, "--judge-model"), flag(args, "--judge-effort")
        streak = flag(args, "--stop-after-voids", 3, int)
        batch(args[0], jobs, cap, "--no-judge" not in args, model, effort, "--no-retry" not in args, streak)
    elif cmd == "relabel":
        relabel(args[0])
    elif cmd == "selfcheck":
        selfcheck()
    elif cmd == "spend":
        spend(args)
    elif cmd == "key":
        for e in answer_key(int(args[0]), git("rev-parse", args[1])):
            log(json.dumps(e, ensure_ascii=False))
    elif cmd == "prepare":
        head = flag(args, "--head")
        dest = X34_HOME / "clones" / f"prepare-{args[0]}-{args[1]}-{datetime.now().strftime('%Y%m%d%H%M%S')}" / "repo"
        ensure_outside_git(X34_HOME)
        info = prepare(int(args[0]), args[1], dest, head=head)
        orig = review_prompt(int(args[0]), args[1])
        (dest.parent / "prompt.txt").write_text(replay_prompt(orig, info), encoding="utf-8")
        log(json.dumps(info, indent=1))
        log(f"wrote {dest} and {dest.parent / 'prompt.txt'}; original prompt from session {orig['session']} "
            f"agent {orig['agent']} ({orig['start']}, {orig['candidates']} candidates)")
    elif cmd == "agents":
        # X36: the split of a run's cost and minutes by agent; free.
        run = load_json(run_dir(args[0]) / "run.json")
        split = by_agent(run["session"], setup_file(run["setup"])["reviews"][run["review"]])
        log(json.dumps(split, indent=1))
        log(f"sum ${sum(a['usd_est'] for a in split.values()):.2f} at list price; "
            f"Claude Code's figure ${run['cost_usd']:.2f}; {run['minutes']} min wall time")
    elif cmd == "check":
        rd = run_dir(args[0])
        run = load_json(rd / "run.json")
        chk = check_run(run["session"], run["prepare"]["clone"], setup_file(run["setup"]),
                        setup_file(run["setup"])["reviews"][run["review"]])
        log(json.dumps(chk, indent=1))
        if "--write" in args:
            # After a fix to the check: the run's verdict follows the new
            # check, and the old one stays in run.json as check_before.
            run.setdefault("check_before", []).append(run["check"])
            run["check"] = chk
            text = (rd / "review.md").read_text(encoding="utf-8") if (rd / "review.md").exists() else ""
            run["void"] = chk["void"] or run["ended"] != "success" or not text.strip()
            save_json(rd / "run.json", run)
            log(f"{args[0]}: {'VOID' if run['void'] else 'counts'}; wrote {rd / 'run.json'}")
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main(sys.argv[1:])
