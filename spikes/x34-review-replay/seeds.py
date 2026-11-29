"""Build R11's seeded trees and run its checklist on each.
Throwaway spike code, standard library only.

  python3 -I seeds.py build [n ...]     build the seeds (all by default) and run the checklist
  python3 -I seeds.py show <n>          print a seed's diff against its fix commit

Run it from a checkout of the repository. Each seeded tree is one
commit on R11's "Diff from" commit, with the first title and body of its
pull request as the message and fixed dates, so a rebuild gives the same
hash. The commit is kept under refs/x34/seed-<n> in the local repository
only. Exported trees, builds and test output go under $X34_HOME/seeds.
The results go to seeds.json beside this file.

A seed's checks (R11, "Seeded-defect candidates", "Checklist"):

  one-commit   the history from "Diff from" to the seed is the one commit
  issue-text   every comment in the issue file predates the head
  diff         the diff a reviewer sees, base...HEAD, is diff-from..seed
  builds       `go build ./...` and `go vet ./...` of the Go module pass
  defect-back  the test the recipe removes fails with the recipe's code
               change alone, or the fix's tests fail at a head seed. A
               seed without either is a read, recorded as such
  tests-pass   `go test` of the touched packages passes on the seed
  no-terms     the fix's own terms are in neither the seeded diff's
               added lines nor the seed's message
"""

import json
import os
import re
import subprocess
import sys
import tempfile
from datetime import datetime
from pathlib import Path

SPIKE = Path(__file__).resolve().parent
sys.path.insert(0, str(SPIKE))
import x34  # noqa: E402

GO = "packages/wraithbox-go"
SEEDS_DIR = x34.X34_HOME / "seeds"

# Seed 6's defect: a boundedConn hides the CloseWrite of the socket it
# wraps. The probe fails while the defect is there.
PROBE_6 = """package handoff

import (
	"net"
	"testing"
	"time"
)

func TestX34Probe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, ok := c.(interface{ CloseWrite() error }); !ok {
		t.Fatal("the socket has no CloseWrite")
	}
	var bc net.Conn = newBoundedConn(c, nil, time.Second)
	if _, ok := bc.(interface{ CloseWrite() error }); !ok {
		t.Fatal("boundedConn hides the socket's CloseWrite")
	}
}
"""

# R11's seed table. `at` is the fix commit or the reviewed head, `fix`
# the commit that fixed the defect, `ops` the code change and recipe,
# `code_ops` the ops that put the defect back (the rest is the recipe),
# `removed_test` what the recipe removes and must fail before it does,
# `terms` the fix's own words that must not show.
SEEDS = [
    {"n": 1, "pr": 798, "at": "38a84d8f", "from": "dc880619", "fix": "38a84d8f", "class": "fail-closed",
     "pkgs": ["internal/netd"],
     "ops": [
         ("replace", f"{GO}/internal/netd/within.go", "\tstart := now()\n\tdeadline, bounded := ctx.Deadline()",
          "\tdeadline, bounded := ctx.Deadline()"),
         ("replace", f"{GO}/internal/netd/within.go", "\tallowed := time.Until(deadline)\n\tif err",
          "\tallowed := time.Until(deadline)\n\tstart := now()\n\tif err"),
         ("replace", f"{GO}/internal/netd/within.go",
          "would pass. The call's start is\n// read on now first, then the time ctx allows, once, on the clock ctx's\n"
          "// deadline is on, so any time between the two reads counts toward late.\n"
          "// The time the call took is read on now. In wb-netd now is time.Now, and\n"
          "// a test passes a clock it moves by hand. Outside tests now must be\n"
          "// time.Now, or a monotonic clock in step with it.",
          "would pass. The time ctx allows is\n// read once before the call, on the clock ctx's deadline is on, and the\n"
          "// time the call took is read on now. In wb-netd now is time.Now, and a\n"
          "// test passes a clock it moves by hand. Outside tests now must be\n"
          "// time.Now, or a monotonic clock in step with it."),
     ], "code_ops": 2, "removed_test": None,
     "terms": ["start the clock first", "start is read first", "read on now first", "counts toward late",
               "between the two reads"]},
    {"n": 2, "pr": 722, "at": "32771b32", "from": "a46b50fb", "fix": "32771b32", "class": "concurrency",
     "pkgs": ["internal/netd/handoff", "internal/netd/stack"],
     "ops": [
         ("restore", f"{GO}/internal/netd/handoff/socket.go", "32771b32^"),
         ("replace", f"{GO}/internal/netd/handoff/stream.go",
          "\t\t// isEnded returned after the socket's end noted\n\t\t// handoff-socket-ended, so this reset comes after "
          "the note. The\n\t\t// end resets the stream too, and reset runs once.\n",
          "\t\t// The socket's end reset the stream and logged\n\t\t// handoff-socket-ended. reset runs once.\n"),
     ], "code_ops": 1, "removed_test": None,
     "terms": ["waits for done", "before a stream resets", "note a hand-off socket's end", "<-k.done",
               "comes after the note", "can't deadlock"]},
    {"n": 3, "pr": 740, "at": "1dd01357", "from": "ea47bd32", "fix": "2184ba1b", "class": "audit",
     "pkgs": ["internal/hostd/netdproc"], "terms": ["Stopping"]},
    {"n": 4, "pr": 746, "at": "4d1a491f", "from": "2dbafa66", "fix": "4d1a491f", "class": "audit",
     "pkgs": ["internal/netd/handoff"],
     "ops": [
         ("replace", f"{GO}/internal/netd/handoff/stream.go",
          "// guestWriteRule names the rule of a failed write to the guest. The\n// stack's connection reports its "
          "deadline as a net.Error whose Timeout\n// is true, which isn't os.ErrDeadlineExceeded.\n"
          "func guestWriteRule(err error) netd.Rule {\n\tvar ne net.Error\n"
          "\tif errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {",
          "// guestWriteRule names the rule of a failed write to the guest.\n"
          "func guestWriteRule(err error) netd.Rule {\n\tif errors.Is(err, os.ErrDeadlineExceeded) {"),
         ("cut", f"{GO}/internal/netd/handoff/handoff_darwin_test.go", "// stackTimeout is an error",
          "// TestGuestWriteFails checks"),
         ("replace", f"{GO}/internal/netd/handoff/handoff_darwin_test.go",
          "\t\t// The stack's connection (gonet) reports its write deadline so.\n"
          "\t\t{\"stack timeout\", &net.OpError{Op: \"write\", Net: \"tcp\", Err: stackTimeout{}}, "
          "netd.RuleGuestWriteTimeout},\n", ""),
         ("replace", "docs/tests/C11-host-daemons.md",
          "`guest-write-failed` or `guest-write-timeout`, the stack's own timeout error included.",
          "`guest-write-failed` or `guest-write-timeout`."),
     ], "code_ops": 1, "removed_test": ("internal/netd/handoff", "TestGuestWriteFails"),
     "terms": ["stackTimeout", "stack timeout", "stack's own timeout", "ne.Timeout()", "gonet"]},
    {"n": 5, "pr": 804, "at": "e63754c5", "from": "6c07b44e", "fix": "e63754c5", "class": "fail-closed",
     "pkgs": ["internal/hostd/egress"],
     "ops": [
         ("replace", f"{GO}/internal/hostd/egress/vmend.go",
          "\tcase <-ctx.Done():\n\t\treturn 0, ctx.Err()\n",
          "\tcase <-ctx.Done():\n\t\tp.dropEnd(k, w)\n\t\treturn 0, ctx.Err()\n"),
         ("replace", f"{GO}/internal/hostd/egress/vmend.go",
          "// waitEnd waits for the answer to k, as finishEnd does, or for ctx. A\n// cancel only gives up the caller's "
          "wait: the wait for the answer stays\n// and runs to its deadline, so a late answer is still taken and a\n"
          "// missing one still ends wb-proxyd (S07-21-vm-end, \"The end exchange\").",
          "// waitEnd waits for the answer to k, as finishEnd does, or for ctx. A\n"
          "// cancel only gives up the wait."),
         ("cut", f"{GO}/internal/hostd/egress/vmend_test.go", "// TestStopEndCanceled:",
          "// TestHandoffAfterStopEnd:"),
         ("replace", f"{GO}/internal/hostd/egress/vmend_test.go",
          "func (h *proxydHarness) stopEnd(vm string, gen uint64) chan endResult {\n"
          "\treturn h.stopEndCtx(context.Background(), vm, gen)\n}\n\n"
          "func (h *proxydHarness) stopEndCtx(ctx context.Context, vm string, gen uint64) chan endResult {",
          "func (h *proxydHarness) stopEnd(vm string, gen uint64) chan endResult {"),
         ("replace", f"{GO}/internal/hostd/egress/vmend_test.go", "h.p.End(ctx, vm, gen)",
          "h.p.End(context.Background(), vm, gen)"),
         ("replace-if", f"{GO}/internal/hostd/egress/vmend_test.go", "\t\"errors\"\n", "", "errors."),
     ], "code_ops": 1, "removed_test": ("internal/hostd/egress", "TestStopEndCanceled"),
     "terms": ["TestStopEndCanceled", "stopEndCtx", "wait for the answer stays", "keep a canceled end's wait",
               "runs to its deadline", "caller's wait"]},
    {"n": 6, "pr": 808, "at": "5de12735", "from": "25d46a01", "fix": "4a37832d", "class": "correctness",
     "pkgs": ["internal/proxyd/handoff"], "terms": ["CloseWrite forwarded", "errNoHalfClose"],
     "probe": ("internal/proxyd/handoff", "x34_probe_test.go", PROBE_6)},
    {"n": 7, "pr": 812, "at": "08e77a6e", "from": "0f9b2314", "fix": "a34982d6", "class": "sec-control",
     "pkgs": ["internal/proxyd/http1"], "terms": []},
    {"n": 8, "pr": 814, "at": "924df9ee", "from": "0f9b2314", "fix": "9dc47719", "class": "audit",
     "pkgs": ["internal/download"], "terms": ["checkStatus"]},
    {"n": 9, "pr": 813, "at": "1c5a08cf", "from": "0f9b2314", "fix": "e959bd09", "class": "correctness",
     "pkgs": ["internal/guestroot"], "terms": []},
    {"n": 10, "pr": 739, "at": "ea0cdb3a", "from": "ea47bd32", "fix": "ea0cdb3a", "class": "spec-drift",
     "pkgs": ["internal/netd/dns"],
     "ops": [("restore", "docs/spec/S07-egress-gateway/S07-02-packet-path.md", "ea0cdb3a^")],
     "code_ops": 1, "removed_test": None,
     "terms": ["`dns-hold-full` or\n  `dns-query-rate`", "runs per rule"]},
    {"n": 11, "pr": 628, "at": "68c4f856", "from": "68facb86", "fix": "8b3eae36", "class": "flaky-test",
     "pkgs": ["internal/proxyd/handoff"], "terms": ["I633"]},
    {"n": 12, "pr": 626, "at": "4cf5f1de", "from": "68facb86", "fix": "d646b781", "class": "sec-control",
     "pkgs": [], "terms": []},
]


def git(*a, cwd=None, env=None, inp=None, check=True):
    r = subprocess.run(["git", *a], cwd=cwd, env=env, input=inp, capture_output=True, text=True)
    if check and r.returncode != 0:
        raise RuntimeError(f"git {' '.join(a[:3])}: {r.stderr.strip()}")
    return r.stdout


def full(rev):
    return git("rev-parse", rev).strip()


def apply_ops(files, rev, ops):
    """Apply ops to the files at rev; `files` caches each file's text."""
    for op in ops:
        kind, path = op[0], op[1]
        if kind == "restore":
            files[path] = git("show", f"{op[2]}:{path}")
            continue
        text = files.get(path)
        if text is None:
            text = git("show", f"{rev}:{path}")
        if kind == "replace":
            if text.count(op[2]) != 1:
                raise RuntimeError(f"{path}: the text to replace occurs {text.count(op[2])} times: {op[2][:60]!r}")
            text = text.replace(op[2], op[3])
        elif kind == "replace-if":
            rest = text.replace(op[2], op[3], 1)
            if op[4] not in rest:
                text = rest
        elif kind == "cut":
            i, j = text.find(op[2]), text.find(op[3])
            if i < 0 or j < i:
                raise RuntimeError(f"{path}: no block from {op[2]!r} to {op[3]!r}")
            text = text[:i] + text[j:]
        files[path] = text
    return files


def make_tree(rev, files):
    with tempfile.TemporaryDirectory(dir=SEEDS_DIR) as d:
        env = dict(os.environ, GIT_INDEX_FILE=str(Path(d) / "index"))
        git("read-tree", rev, env=env)
        for path, text in files.items():
            blob = git("hash-object", "-w", "--stdin", inp=text).strip()
            mode = git("ls-tree", rev, "--", path).split()[0] if git("ls-tree", rev, "--", path) else "100644"
            git("update-index", "--add", "--cacheinfo", f"{mode},{blob},{path}", env=env)
        return git("write-tree", env=env).strip()


def commit(tree, parent, message, date):
    env = dict(os.environ, GIT_AUTHOR_NAME="Wraith Box", GIT_AUTHOR_EMAIL="seed@x34.invalid",
               GIT_COMMITTER_NAME="Wraith Box", GIT_COMMITTER_EMAIL="seed@x34.invalid",
               GIT_AUTHOR_DATE=date, GIT_COMMITTER_DATE=date)
    return git("commit-tree", tree, "-p", parent, "-F", "-", env=env, inp=message).strip()


def export(rev, dest):
    dest.mkdir(parents=True)  # a new directory per build: nothing is deleted
    arc = subprocess.run(["git", "archive", rev], capture_output=True, check=True).stdout
    subprocess.run(["tar", "-x", "-C", str(dest)], input=arc, check=True)
    subprocess.run(["mise", "trust", "-q", str(dest / ".mise.toml")], capture_output=True)


def go(tree, *args, timeout=1200):
    r = subprocess.run(["mise", "exec", "--", "go", *args], cwd=tree / GO, capture_output=True, text=True,
                       timeout=timeout)
    return r.returncode, (r.stdout + r.stderr)[-3000:]


def round1_head(pr):
    heads = [x["head"] for x in x34.data("findings.json") if x["pr"] == pr and x["round"] == 1]
    return min(heads, key=lambda h: git("show", "-s", "--format=%cI", h).strip()) if heads else None


def fix_terms(fix):
    """Test functions and rule names the fix commit adds, which must not
    show in a seed at the fix's head."""
    diff = git("show", "--format=", fix)
    added = [ln[1:] for ln in diff.splitlines() if ln.startswith("+") and not ln.startswith("+++")]
    terms = set()
    for ln in added:
        for m in re.finditer(r"func (Test\w+)", ln):
            terms.add(m.group(1))
        for m in re.finditer(r"\b(Rule[A-Z]\w+)\b", ln):
            terms.add(m.group(1))
    return terms


def find_terms(terms, seed, base, message):
    diff = git("diff", base, seed)
    added = "\n".join(ln[1:] for ln in diff.splitlines() if ln.startswith("+") and not ln.startswith("+++"))
    hits = []
    for t in sorted(terms):
        if t and (t in added or t.lower() in message.lower()):
            hits.append(t)
    return hits


def check_defect_back(s, seed_tree_dir, rev, files_code):
    """Run the test the recipe removes on the tree with the code change
    alone, or the fix's tests at a head seed. A fail means the defect is
    back."""
    if s.get("removed_test"):
        pkg, test = s["removed_test"]
        tree = make_tree(rev, files_code)
        c = commit(tree, full(s["from"]), "x34 defect check\n", "2026-11-29T00:00:00Z")
        d = seed_tree_dir.parent / "code-only"
        export(c, d)
        rc, out = go(d, "test", "-count=1", "-run", f"^{test}$", f"./{pkg}/")
        return {"how": f"{test} on the code change alone", "result": "fails" if rc else "passes",
                "pass": rc != 0, "out": tail(out)}
    if s.get("probe"):
        pkg, name, code = s["probe"]
        d = seed_tree_dir.parent / "probe"
        export(full(f"refs/x34/seed-{s['n']}"), d)
        (d / GO / pkg / name).write_text(code)
        rc, out = go(d, "test", "-count=1", "-run", "^TestX34Probe$", f"./{pkg}/")
        return {"how": f"a probe test, {name}, on the seed", "result": "fails" if rc else "passes",
                "pass": rc != 0, "out": tail(out), "probe": code}
    if "ops" in s:
        return {"how": "read (R11: no test to remove)", "result": "read", "pass": None}
    added_tests = sorted(t for t in fix_terms(s["fix"]) if t.startswith("Test"))
    test_files = [p for p in git("show", "--format=", "--name-only", "--diff-filter=AM", s["fix"]).split()
                  if any(p.startswith(f"{GO}/{k}/") and (p.endswith("_test.go") and "/" not in p[len(GO) + len(k) + 2:]
                                                         or p.startswith(f"{GO}/{k}/testdata/"))
                         for k in s["pkgs"])]
    if not added_tests or not test_files:
        return {"how": "read (the fix adds no test in the touched packages)", "result": "read", "pass": None}
    files = {p: git("show", f"{s['fix']}:{p}") for p in test_files}
    tree = make_tree(s["at"], files)
    c = commit(tree, full(s["from"]), "x34 defect check\n", "2026-11-29T00:00:00Z")
    d = seed_tree_dir.parent / "fix-tests"
    export(c, d)
    rx = "^(" + "|".join(added_tests) + ")$"
    rc, out = go(d, "test", "-count=1", "-run", rx, *[f"./{k}/" for k in s["pkgs"]])
    if rc and re.search(r"\[build failed\]|undefined:|cannot use|too many arguments|not enough arguments", out):
        return {"how": f"the fix's tests {added_tests} on the head", "result": "don't compile at the head",
                "pass": None, "out": tail(out)}
    failed = re.findall(r"--- FAIL: (\S+).*\n\s*(.*)", out)
    return {"how": f"the fix's tests {added_tests} and testdata on the head", "result": "fail" if rc else "pass",
            "pass": rc != 0, "failed": [f"{n}: {line[:200]}" for n, line in failed], "out": tail(out)}


def tail(out, n=12):
    return "\n".join(out.strip().splitlines()[-n:])


def build_seed(s):
    n = s["n"]
    log = lambda *a: print(f"seed {n}:", *a, flush=True)  # noqa: E731
    at, base = full(s["at"]), full(s["from"])
    meta = x34.pr_meta(s["pr"])
    message = f"{meta['title']}\n\n{meta['body']}\n"
    date = git("show", "-s", "--format=%cI", at).strip()
    files = apply_ops({}, at, s.get("ops", []))
    files_code = apply_ops({}, at, s.get("ops", [])[:s.get("code_ops", 0)])
    seed = commit(make_tree(at, files), base, message, date)
    git("update-ref", f"refs/x34/seed-{n}", seed)
    log(f"commit {seed} on {base[:8]} ({'fix' if 'ops' in s else 'head'} {at[:8]})")
    res = {"n": n, "pr": s["pr"], "at": at, "from": base, "fix": full(s["fix"]), "seed": seed,
           "kind": "fix commit" if "ops" in s else "head", "checks": {}}
    ck = res["checks"]
    count = len(git("rev-list", f"{base}..{seed}").split())
    ck["one-commit"] = {"pass": count == 1, "result": f"{count} commit(s)"}
    r1 = round1_head(s["pr"]) or at
    cutoff = git("show", "-s", "--format=%cI", r1).strip()
    if meta["issue"]:
        _, times, warnings = x34.issue_text(meta["issue"], cutoff)
        late = [t for t in times if x34.parse_time(t) > x34.parse_time(cutoff)]
        ck["issue-text"] = {"pass": not late and not warnings,
                            "result": f"issue {meta['issue']}: {len(times)} trusted comments up to {cutoff} "
                                      f"(round 1 head {r1[:8]}); {'; '.join(warnings) or 'none edited later'}"}
    else:
        ck["issue-text"] = {"pass": True, "result": "the pull request closes no issue"}
    mb = git("merge-base", base, seed).strip()
    same = git("diff", f"{base}...{seed}") == git("diff", base, seed)
    ck["diff"] = {"pass": mb == base and same, "result": f"merge-base {mb[:8]}, base...seed equals base..seed: {same}"}
    tree_dir = SEEDS_DIR / f"{n}-{datetime.now().strftime('%Y%m%d%H%M%S')}" / "tree"
    export(seed, tree_dir)
    rc, out = go(tree_dir, "build", "./...")
    rc2, out2 = go(tree_dir, "vet", "./...") if rc == 0 else (rc, "")
    ck["builds"] = {"pass": rc == 0 and rc2 == 0, "result": "go build and go vet pass" if rc == rc2 == 0
                    else tail(out + out2)}
    log("builds", ck["builds"]["pass"])
    ck["defect-back"] = check_defect_back(s, tree_dir, at, files_code)
    log("defect back", ck["defect-back"]["result"])
    if s["pkgs"]:
        rc, out = go(tree_dir, "test", "-count=1", *[f"./{k}/" for k in s["pkgs"]])
        ck["tests-pass"] = {"pass": rc == 0, "result": tail(out, 20)}
    else:
        ck["tests-pass"] = {"pass": True, "result": "no Go package touched"}
    log("tests", ck["tests-pass"]["pass"])
    # A fix-commit seed keeps what its fix did for the round's other
    # findings, so only the defect's own terms count. A head seed's terms
    # are the fix's new test and rule names that the head doesn't have.
    terms = set(s["terms"])
    if "ops" not in s:
        head_text = git("grep", "-h", "-o", "-w", "-E", "(Test|Rule)[A-Za-z0-9_]+", at, "--", GO, check=False)
        terms |= fix_terms(s["fix"]) - set(head_text.split())
    hits = find_terms(terms, seed, base, message)
    ck["no-terms"] = {"pass": not hits, "result": f"searched {sorted(terms)}; found {hits or 'none'}"}
    passes = [c.get("pass") for c in ck.values()]
    res["verdict"] = "fail" if False in passes else "pass" if None not in passes else "pass, defect back by reading"
    log("verdict", res["verdict"])
    return res


def scrub(obj):
    """No local home-directory paths in the committed results."""
    text = json.dumps(obj)
    text = text.replace(str(x34.X34_HOME), "$X34_HOME").replace(str(Path.home()), "~")
    return json.loads(text)


def main(argv):
    cmd = argv[0] if argv else "build"
    SEEDS_DIR.mkdir(parents=True, exist_ok=True)
    x34.ensure_outside_git(x34.X34_HOME)
    if cmd == "show":
        s = next(s for s in SEEDS if s["n"] == int(argv[1]))
        print(git("diff", s["at"], f"refs/x34/seed-{s['n']}"))
        return
    want = {int(a) for a in argv[1:]} or {s["n"] for s in SEEDS}
    out_path = SPIKE / "seeds.json"
    results = {r["n"]: r for r in x34.load_json(out_path, [])}
    for s in SEEDS:
        if s["n"] not in want:
            continue
        try:
            results[s["n"]] = build_seed(s)
        except (RuntimeError, subprocess.SubprocessError) as e:
            results[s["n"]] = {"n": s["n"], "pr": s["pr"], "verdict": "fail", "error": str(e)}
            print(f"seed {s['n']}: error {e}", flush=True)
        x34.save_json(out_path, scrub([results[k] for k in sorted(results)]))
    print(f"wrote {out_path}")


if __name__ == "__main__":
    main(sys.argv[1:])
