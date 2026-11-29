"""X35's tables for the result page, from the runs and judgings in X34_HOME.

    python3 -I x35.py [<judge name>] > results/tables-<judge>.md
    python3 -I x35.py --read <label> > ../../.scratch/x35-read-<label>.md

Reads only: no session, no network, no write to X34_HOME. The judge name
defaults to Opus 5.5 at medium. It uses the scorer of X34-review-replay
unchanged (`../x34-review-replay/x34.py`), and the noise method of its
`analysis.py`, over all nine pull requests now that today's setup has two
full runs. `--read` prints the review text of every finding of a label
with its verdict, for reading by hand. That output quotes review text, so
it goes to `.scratch/`, never into git.
"""

import itertools
import math
import re
import sys
from collections import Counter
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "x34-review-replay"))
import x34  # noqa: E402

ARGS = [a for a in sys.argv[1:] if not a.startswith("--")]
READ = "--read" in sys.argv
JNAME = ARGS[0] if ARGS and not READ else x34.DEFAULT_JUDGE
TODAY = ("today-1", "today-2")
CANDS = ("opus-high-1", "fable-medium-1")
LABELS = TODAY + CANDS
PRS = (722, 734, 740, 746, 798, 799, 804, 808, 812)
GROUPS = ("security", "correctness", "test", "docs", "must-fix", "fold")
ORDER = {"drop": 0, "fold": 1, "must-fix": 2}
Z_CUT = 2.0
Z_POWER = 0.8416
# A finding whose reviewer asked for private handling: the public tables
# give its verdict and nothing else (the repository is public).
WITHHELD = {("opus-high-1", 812, "F2")}
# A location cell can carry tool versions in parentheses. The public tables
# drop them.
VERSIONS = re.compile(r"\s*\([^)]*\d+\.\d+[^)]*\)")


def out(s=""):
    print(s)


def load():
    """{(label, pr, review): (run, score)} for the labels X35 compares."""
    runs = {}
    for r in x34.all_runs(JNAME):
        if r["void"] or r["label"] not in LABELS:
            continue
        runs[(r["label"], r["pr"], r["review"])] = (r, x34.score_run(r) if r["judge"] else None)
    return runs


def ref_key(r):
    return {e["id"]: e for e in r["judge"]["key"] if e["source"] != "pool"}


REFERENCE = {x34.ref_id(e): e for e in x34.data("reference.json")}


def origin(e):
    """Who first found a reference entry: the security reviewer, the code
    reviewer, both, or neither (an issue or CI, later)."""
    if e["source"] == "deferred":
        return "security" if " security " in e["id"] else "code"
    who = set(REFERENCE[e["id"]].get("found_by", []))
    if who >= {"code", "security"}:
        return "both"
    if "security" in who:
        return "security"
    if "code" in who:
        return "code"
    return "later"


def in_group(e, g):
    if g == "must-fix":
        return e["rating"] == "must-fix"
    if g == "fold":
        return e["rating"] == "fold"
    return e["coarse"] == g


def found_sets(runs, label, review="security"):
    """{pr: (found reference ids, key)} for one label and reviewer."""
    res = {}
    for pr in PRS:
        x = runs.get((label, pr, review))
        if x and x[1]:
            res[pr] = (set(x[1]["found"]), ref_key(x[0]))
    return res


def union_sets(runs, code_label, sec_label):
    res = {}
    for pr in PRS:
        c, s = runs.get((code_label, pr, "code")), runs.get((sec_label, pr, "security"))
        if not (c and s and c[1] and s[1]):
            continue
        res[pr] = (set(c[1]["found"]) | set(s[1]["found"]), ref_key(c[0]) | ref_key(s[0]))
    return res


def total(fs):
    return sum(len(f) for f, _ in fs.values()), sum(len(k) for _, k in fs.values())


# ---- the scorecard


def rating_dirs(s, r):
    """Rating differences of a run's matches, against each original reviewer, by direction."""
    c = Counter()
    for d in s["rating_diff"]:
        if "(replay)" in d:  # a pool match compares with another replay, not with an original reviewer
            continue
        _, rest = d.split(": replay ", 1)
        mine, theirs = rest.split(", ")
        who, orig = theirs.split(" ")
        if mine not in ORDER or orig not in ORDER:
            c["no rating"] += 1
        elif ORDER[mine] > ORDER[orig]:
            c[f"higher than original {who}"] += 1
            c["higher"] += 1
        else:
            c[f"lower than original {who}"] += 1
            c["lower"] += 1
        c[f"{mine} where {who} said {orig}"] += 1
    return c


def scorecard(runs):
    out(f"## Scorecard of the security reviewer alone, judged by {JNAME}\n")
    out("Recall counts reference entries as k of n over the nine pull requests. Valid share is a match or a "
        "valid new finding, over the findings that aren't a duplicate within their run. False must-fix is a "
        "`must-fix` finding the judge calls not valid. Pool found is a match to a valid new finding of an "
        "earlier run.\n")
    hdr = ("| Label | Findings | Recall | " + " | ".join(GROUPS) + " | Valid share | Not valid | False must-fix | "
           "New valid | Pool found | Dups | Rated higher | Rated lower | $ | Minutes | Output tokens | "
           "Cache reads | Judge $ |")
    out(hdr)
    out("|" + "---|" * (hdr.count("|") - 1))
    for label in LABELS:
        ss = [(r, s) for (lab, _, rv), (r, s) in sorted(runs.items()) if lab == label and rv == "security" and s]
        t = Counter()
        rd = Counter()
        for r, s in ss:
            for g in GROUPS:
                t[g + "k"] += s["by_class"][g][0]
                t[g + "n"] += s["by_class"][g][1]
            t["k"] += len(s["found"])
            t["n"] += s["key"]
            t["f"] += s["findings"]
            t["vk"] += s["valid_share"][0]
            t["vn"] += s["valid_share"][1]
            t["inv"] += len(s["new_invalid"])
            t["fmf"] += s["false_must_fix"]
            t["nv"] += len(s["new_valid"])
            t["pool"] += len(s["pool_found"])
            t["dup"] += s["duplicates"]
            t["usd"] += s["cost_usd"]
            t["min"] += s["minutes"]
            t["out"] += s["tokens"]["output"]
            t["cr"] += s["tokens"]["cache_read"]
            t["jusd"] += s["judge_usd"]
            rd += rating_dirs(s, r)
        out(f"| {label} ({len(ss)} runs) | {t['f']} | {t['k']} of {t['n']} | "
            + " | ".join(f"{t[g + 'k']} of {t[g + 'n']}" for g in GROUPS)
            + f" | {t['vk']} of {t['vn']} | {t['inv']} | {t['fmf']} | {t['nv']} | {t['pool']} | {t['dup']} | "
            f"{rd['higher']} | {rd['lower']} | {t['usd']:.2f} | {t['min']:.1f} | {t['out']:,} | "
            f"{t['cr'] / 1e6:.1f} M | {t['jusd']:.2f} |")
    out("\n### Rating differences, by direction and original reviewer\n")
    out("A replay finding that matches a reference entry is compared with each original reviewer's rating of "
        "that entry. A difference is a difference in either direction, not an error of either side.\n")
    for label in LABELS:
        rd = Counter()
        for (lab, _, rv), (r, s) in runs.items():
            if lab == label and rv == "security" and s:
                rd += rating_dirs(s, r)
        parts = ", ".join(f"{k} {v}" for k, v in sorted(rd.items()) if k not in ("higher", "lower"))
        out(f"- {label}: higher {rd['higher']}, lower {rd['lower']}. {parts}.")
    out("\n### Findings by the rating the reviewer gave\n")
    out("| Label | must-fix | fold | drop | none |\n|---|---|---|---|---|")
    for label in LABELS:
        c = Counter()
        for (lab, _, rv), (r, s) in runs.items():
            if lab == label and rv == "security":
                c.update(f["rating"] or "none" for f in r["findings"])
        out(f"| {label} | {c['must-fix']} | {c['fold']} | {c['drop']} | {c['none']} |")
    per_pr(runs)


def per_pr(runs):
    out("\n### Per pull request: recall, findings, dollars and minutes\n")
    out("| PR | Key | " + " | ".join(LABELS) + " |\n|---|---|" + "---|" * len(LABELS))
    for pr in PRS:
        cells = []
        key = None
        for label in LABELS:
            x = runs.get((label, pr, "security"))
            if not x or not x[1]:
                cells.append("")
                continue
            r, s = x
            key = s["key"]
            cells.append(f"{len(s['found'])} found, {s['findings']} findings, ${s['cost_usd']:.2f}, {s['minutes']} min")
        out(f"| PR{pr} | {key} | " + " | ".join(cells) + " |")


# ---- the noise


def disagree(fa, fb, group=None):
    """Entries found by one run only, and the entries, over the nine pull requests."""
    d = n = 0
    for pr in PRS:
        if pr not in fa or pr not in fb:
            continue
        a, key = fa[pr]
        b, _ = fb[pr]
        ids = {i for i, e in key.items() if group is None or in_group(e, group)}
        d += len((a ^ b) & ids)
        n += len(ids)
    return d, n


def rate_range(d, n, level=0.95):
    tail = (1 - level) / 2

    def cdf(k, p):
        return sum(math.comb(n, i) * p ** i * (1 - p) ** (n - i) for i in range(k + 1))

    def solve(f):
        lo, hi = 0.0, 1.0
        for _ in range(60):
            mid = (lo + hi) / 2
            lo, hi = (mid, hi) if f(mid) else (lo, mid)
        return (lo + hi) / 2

    low = 0.0 if d == 0 else solve(lambda p: 1 - cdf(d - 1, p) < tail)
    high = 1.0 if d == n else solve(lambda p: cdf(d, p) > tail)
    return low * n, high * n


def noise(runs):
    out("\n## Noise floor: today-1 against today-2 over all nine pull requests\n")
    out("The method of `analysis.py` in X34-review-replay: for an entry found with chance p, two runs disagree "
        "on it with chance 2p(1-p), which is also the variance of the difference of the two totals. So D, the "
        "count of entries one run found and the other didn't, estimates the variance of the difference "
        "between two setups' totals when nothing differs. Now that both runs cover all nine pull requests, D "
        "is counted over the same entries the totals are, so no scaling is needed.\n")
    out("- One run against one run: cutoff 2 sqrt(D).")
    out("- One run of a candidate against the mean of today's two runs: the candidate's total has variance "
        "D/2 and the mean of two runs D/4, so the cutoff is 2 sqrt(3D/4). This assumes the candidate varies "
        "as much as today's setup.")
    out("- Means of two runs each: 2 sqrt(D/2).")
    out("- Seen 80% of the time: the same with 2.84 in place of 2.\n")
    out("The range comes from the exact 95% range of D as a count of n entries.\n")
    out("| Reviewer | D | Entries | Cutoff, one against one | Range | One against the mean of two | Range | "
        "Two against two | Seen 80% of the time, one against one | One against the mean of two |")
    out("|" + "---|" * 10)
    rows = {
        "security alone": (found_sets(runs, "today-1"), found_sets(runs, "today-2")),
        "code alone": (found_sets(runs, "today-1", "code"), found_sets(runs, "today-2", "code")),
        "both together": (union_sets(runs, "today-1", "today-1"), union_sets(runs, "today-2", "today-2")),
    }
    cuts = {}
    for name, (fa, fb) in rows.items():
        d, n = disagree(fa, fb)
        lo, hi = rate_range(d, n)

        def c(v, z=Z_CUT, f=1.0):
            return z * math.sqrt(v * f)

        cuts[name] = (c(d), c(d, f=0.75))
        out(f"| {name} | {d} | {n} | {c(d):.1f} | {c(lo):.1f} to {c(hi):.1f} | {c(d, f=0.75):.1f} | "
            f"{c(lo, f=0.75):.1f} to {c(hi, f=0.75):.1f} | {c(d, f=0.5):.1f} | {c(d, Z_CUT + Z_POWER):.1f} | "
            f"{c(d, Z_CUT + Z_POWER, 0.75):.1f} |")
    out("\n### Where the runs disagree, per pull request\n")
    out("| PR | security alone | code alone | both together |\n|---|---|---|---|")
    for pr in PRS:
        cells = []
        for fa, fb in rows.values():
            if pr in fa and pr in fb:
                a, key = fa[pr]
                b, _ = fb[pr]
                cells.append(f"{len(a)} / {len(b)}, {len(a ^ b)} one-sided of {len(key)}")
            else:
                cells.append("")
        out(f"| PR{pr} | " + " | ".join(cells) + " |")
    out("\n### Per group, security alone\n")
    out("| Group | D | Entries | Cutoff, one against one |\n|---|---|---|---|")
    fa, fb = rows["security alone"]
    for g in GROUPS:
        d, n = disagree(fa, fb, g)
        out(f"| {g} | {d} | {n} | {2 * math.sqrt(d):.1f} |")
    return cuts


# ---- each candidate against today's setup


def compare(runs):
    out("\n## Each security setup against today's two runs\n")
    out("Totals of reference entries found, and the difference from each of today's runs and from their mean.\n")
    t = {lab: total(found_sets(runs, lab)) for lab in LABELS}
    mean = (t["today-1"][0] + t["today-2"][0]) / 2
    out("| Label | Found | Minus today-1 | Minus today-2 | Minus today's mean |\n|---|---|---|---|---|")
    for lab in LABELS:
        k, n = t[lab]
        out(f"| {lab} | {k} of {n} | {k - t['today-1'][0]:+d} | {k - t['today-2'][0]:+d} | {k - mean:+.1f} |")
    out("\n### Per group, security alone\n")
    out("| Group | " + " | ".join(LABELS) + " |\n|---|" + "---|" * len(LABELS))
    fs = {lab: found_sets(runs, lab) for lab in LABELS}
    for g in GROUPS:
        cells = []
        for lab in LABELS:
            k = sum(len({i for i in f if in_group(key[i], g)}) for f, key in fs[lab].values())
            n = sum(len([e for e in key.values() if in_group(e, g)]) for _, key in fs[lab].values())
            cells.append(f"{k} of {n}")
        out(f"| {g} | " + " | ".join(cells) + " |")


def with_code(runs):
    out("\n## The view a campaign gets: each security setup with today's code reviewer\n")
    out("The union per pull request of one code run and one security run, against the union of both "
        "reviewers' keys (58 entries). Today's code reviewer ran twice, so each security setup gets two "
        "pairings.\n")
    out("| Security run | With code today-1 | With code today-2 | must-fix, with code today-1 | with code today-2 |")
    out("|---|---|---|---|---|")
    for sec in LABELS:
        cells, mcells = [], []
        for code in TODAY:
            us = union_sets(runs, code, sec)
            k, n = total(us)
            mk = sum(len({i for i in f if key[i]["rating"] == "must-fix"}) for f, key in us.values())
            mn = sum(len([e for e in key.values() if e["rating"] == "must-fix"]) for _, key in us.values())
            cells.append(f"{k} of {n}")
            mcells.append(f"{mk} of {mn}")
        out(f"| {sec} | " + " | ".join(cells) + " | " + " | ".join(mcells) + " |")
    code_only = [total(found_sets(runs, c, "code")) for c in TODAY]
    out(f"\nToday's code reviewer alone: {code_only[0][0]} of {code_only[0][1]} (today-1) and "
        f"{code_only[1][0]} of {code_only[1][1]} (today-2).")


def by_origin(runs):
    out("\n## Recall by where a reference entry came from\n")
    out("The original reviewer that reported the entry in the campaign: the security reviewer alone (Fable 5.2 "
        "at high), the code reviewer alone, both, or neither (found later, by an issue or CI). Deferred "
        "findings count for the reviewer that wrote them.\n")
    out("| Origin | Entries | " + " | ".join(LABELS) + " |\n|---|---|" + "---|" * len(LABELS))
    fs = {lab: found_sets(runs, lab) for lab in LABELS}
    for o in ("security", "both", "code", "later"):
        cells = []
        n = 0
        for lab in LABELS:
            k = n = 0
            for f, key in fs[lab].values():
                ids = {i for i, e in key.items() if origin(e) == o}
                k += len(f & ids)
                n += len(ids)
            cells.append(str(k))
        out(f"| {o} | {n} | " + " | ".join(cells) + " |")
    out("\nToday's two runs disagree, by origin (D, and the cutoff 2 sqrt(3D/4) for one run against the mean "
        "of two):\n")
    for o in ("security", "both", "code", "later"):
        d = 0
        for pr in set(fs["today-1"]) & set(fs["today-2"]):
            a, key = fs["today-1"][pr]
            b, _ = fs["today-2"][pr]
            d += len({i for i in a ^ b if origin(key[i]) == o})
        out(f"- {o}: D = {d}, cutoff {2 * math.sqrt(0.75 * d):.1f}")
    d = 0
    for pr in set(fs["today-1"]) & set(fs["today-2"]):
        a, key = fs["today-1"][pr]
        b, _ = fs["today-2"][pr]
        d += len({i for i in a ^ b if origin(key[i]) != "security"})
    out(f"- all but security: D = {d}, cutoff {2 * math.sqrt(0.75 * d):.1f}")
    out("\nThe must-fix entries alone:\n")
    out("| Origin | Entries | " + " | ".join(LABELS) + " |\n|---|---|" + "---|" * len(LABELS))
    for o in ("security", "both", "code", "later"):
        cells = []
        n = 0
        for lab in LABELS:
            k = n = 0
            for f, key in fs[lab].values():
                ids = {i for i, e in key.items() if origin(e) == o and e["rating"] == "must-fix"}
                k += len(f & ids)
                n += len(ids)
            cells.append(str(k))
        out(f"| {o} | {n} | " + " | ".join(cells) + " |")


# ---- the lists


def head_of(runs, pr):
    return next(r["head"] for (lab, p, rv), (r, s) in runs.items() if p == pr and rv == "security")


def entry_row(runs, pr, e, extra=""):
    return (f"| PR{pr} | {e['id']} | {e['coarse']} | {e['rating']} | {origin(e)} | {extra}"
            f"{x34.loc_link(head_of(runs, pr), e['location'])} |")


def lists(runs):
    fs = {lab: found_sets(runs, lab) for lab in LABELS}
    for cand in CANDS:
        out(f"\n## {cand}: misses and finds against today's setup\n")
        out("Found by today's security reviewer in at least one run, missed by this setup. The columns say which "
            "of today's runs found it.\n")
        out("| PR | Entry | Class | Rating | Origin | today-1, today-2 | Location |\n|---|---|---|---|---|---|---|")
        for pr in PRS:
            f, key = fs[cand][pr]
            t1, t2 = fs["today-1"][pr][0], fs["today-2"][pr][0]
            for i, e in key.items():
                if i not in f and (i in t1 or i in t2):
                    marks = f"{'yes' if i in t1 else 'no'}, {'yes' if i in t2 else 'no'} | "
                    out(entry_row(runs, pr, e, marks))
        out("\nFound by this setup, missed by both of today's security runs:\n")
        out("| PR | Entry | Class | Rating | Origin | Location |\n|---|---|---|---|---|---|")
        for pr in PRS:
            f, key = fs[cand][pr]
            for i in sorted(f - fs["today-1"][pr][0] - fs["today-2"][pr][0]):
                out(entry_row(runs, pr, key[i]))
        out("\nMissed by this setup and by both of today's runs:\n")
        out("| PR | Entry | Class | Rating | Origin | Location |\n|---|---|---|---|---|---|")
        for pr in PRS:
            f, key = fs[cand][pr]
            for i, e in key.items():
                if i not in f and i not in fs["today-1"][pr][0] and i not in fs["today-2"][pr][0]:
                    out(entry_row(runs, pr, e))
    new_findings(runs)


def new_findings(runs):
    out("\n## New findings, by verdict\n")
    out("Every finding of a security run that matches no reference entry: a valid new finding (`new-valid`), "
        "a match to an earlier run's valid new finding (`pool`), not valid (`new-invalid`), or a duplicate. "
        "Each is named by its run label, pull request and finding number, with the judge's class and "
        "confidence and the reviewer's rating.\n")
    out("| Label | PR | Finding | Verdict | Judge class | Confidence | Rating | Severity | Location |")
    out("|---|---|---|---|---|---|---|---|---|")
    for label in LABELS:
        for pr in PRS:
            x = runs.get((label, pr, "security"))
            if not x or not x[1]:
                continue
            r, s = x
            ref = ref_key(r)
            for v in sorted(r["judge"]["verdicts"], key=lambda v: int(v["f"][1:])):
                if v["verdict"] == "match" and v.get("key_id") in ref:
                    continue
                verdict = "pool" if v["verdict"] == "match" else v["verdict"]
                if (label, pr, v["f"]) in WITHHELD:
                    out(f"| {label} | PR{pr} | {v['f']} | {verdict} | withheld | withheld | withheld | withheld | "
                        "withheld: its reviewer asked for private handling |")
                    continue
                f = next(f for f in r["findings"] if f["f"] == v["f"])
                loc = VERSIONS.sub("", f["loc"])
                out(f"| {label} | PR{pr} | {v['f']} | {verdict} | {v.get('class')} | {v.get('confidence')} | "
                    f"{f['rating']} | {f['severity']} | {x34.loc_link(r['head'], loc)} |")


def mix(runs):
    out("\n## What each setup writes: findings by verdict\n")
    out("| Label | Findings | Match a reference entry | Match the pool | New, valid | New, not valid | Duplicate |")
    out("|---|---|---|---|---|---|---|")
    for label in LABELS:
        c = Counter()
        for (lab, _, rv), (r, s) in runs.items():
            if lab != label or rv != "security" or not s:
                continue
            ref = ref_key(r)
            for v in r["judge"]["verdicts"]:
                if v["verdict"] == "match":
                    c["ref" if v.get("key_id") in ref else "pool"] += 1
                else:
                    c[v["verdict"]] += 1
            c["n"] += s["findings"]
        out(f"| {label} | {c['n']} | {c['ref']} | {c['pool']} | {c['new-valid']} | {c['new-invalid']} | "
            f"{c['duplicate']} |")


# ---- for reading by hand (not committed)


def read(label):
    runs = load()
    for pr in PRS:
        x = runs.get((label, pr, "security"))
        if not x or not x[1]:
            continue
        r, s = x
        print(f"\n# PR{pr} {label} {r['run']} head {r['head'][:8]}\n")
        vs = {v["f"]: v for v in r["judge"]["verdicts"]}
        for f in r["findings"]:
            v = vs.get(f["f"], {})
            print(f"## {f['f']} {f['rating']} {f['severity']} {f['loc']}\nVERDICT {v.get('verdict')} "
                  f"{v.get('key_id')} ({v.get('confidence')}): {v.get('reason')}\n\n{f['text']}\n")


def main():
    if READ:
        read(ARGS[0])
        return
    runs = load()
    out(f"# X35 tables, judged by {JNAME}\n")
    c = Counter((lab, rv) for (lab, _, rv), (r, s) in runs.items() if s)
    out("Judged runs: " + ", ".join(f"{lab} {rv} {n}" for (lab, rv), n in sorted(c.items())) + "\n")
    scorecard(runs)
    mix(runs)
    noise(runs)
    compare(runs)
    with_code(runs)
    by_origin(runs)
    if JNAME == x34.DEFAULT_JUDGE:
        lists(runs)


if __name__ == "__main__":
    main()
