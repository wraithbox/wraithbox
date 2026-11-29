"""X36's tables for the result page, from the runs and judgings in X34_HOME.

    python3 -I x36.py > results/tables.md

Reads only: no session, no network, no write to X34_HOME. It uses the
scorer of X34-review-replay unchanged (`../x34-review-replay/x34.py`), the
Opus 5.5 judge at medium, and the noise method of X35-security-review-model
(`x35.py` on `spike/x35-security-review-model`), over the nine pull
requests of the replay set. The three spec-drift cases (PR619, PR620,
PR626) have one run of today's setup (`spec-1`), so they get a table and
no noise.

A setup's run 1 on a pull request is its first valid run by start time,
whatever its batch label, and run 2 the next. A run whose transcript
check is void doesn't count.
"""

import math
import subprocess
import sys
from collections import Counter
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "x34-review-replay"))
import x34  # noqa: E402

REPLAY = (722, 734, 740, 746, 798, 799, 804, 808, 812)
SPEC = (619, 620, 626)
SETUPS = {  # setup: review kind
    "fp-opus": "code", "fp-sonnet": "code", "lanes-opus": "both", "lanes-mixed": "both",
    "sec-opus-high": "security", "sec-fable-medium": "security",
}
BATCH_LABELS = {"fp-opus-1", "fp-sonnet-1", "lanes-opus-1", "lanes-opus-2", "lanes-mixed-1", "lanes-mixed-2",
                "opus-high-1", "fable-medium-1"}
ORIGINS = ("security", "code", "both", "later")
ORDER = {"drop": 0, "fold": 1, "must-fix": 2}
Z_CUT, Z_POWER = 2.0, 0.8416


def out(s=""):
    print(s)


# ---- loading


def load():
    """(today, setups): today[(label, pr, review)] = run, for today-1,
    today-2 and spec-1. setups[setup][pr] = [run 1, run 2, ...]. Each run
    carries its score as run["s"]."""
    today, setups = {}, {}
    for r in x34.all_runs():
        if r["void"] or not r["judge"]:
            continue
        r["s"] = x34.score_run(r)
        if r["setup"] == "today" and r["label"] in ("today-1", "today-2", "spec-1"):
            today[(r["label"], r["pr"], r["review"])] = r
        elif r["setup"] in SETUPS and r["label_given"] in BATCH_LABELS:
            setups.setdefault(r["setup"], {}).setdefault(r["pr"], []).append(r)
    for prs in setups.values():
        for runs in prs.values():
            runs.sort(key=lambda r: (r["started"], r["run"]))
    return today, setups


def unjudged():
    """Valid runs of the X36 setups that have no valid judging."""
    return [r["run"] for r in x34.all_runs() if not r["void"] and not r["judge"] and r["setup"] in SETUPS
            and r["label_given"] in BATCH_LABELS]


def ref_key(r):
    return {e["id"]: e for e in r["judge"]["key"] if e["source"] != "pool"}


REFERENCE = {x34.ref_id(e): e for e in x34.data("reference.json")}


def origin(e):
    """Who first found a reference entry, as in X35: the security reviewer
    alone, the code reviewer alone, both, or neither (later)."""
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


# ---- one "review" = one or two runs that stand for both reviewers


class Review:
    """What a campaign gets on one pull request: one run of kind `both`, or
    a code run and a security run together."""

    def __init__(self, *runs):
        self.runs = [r for r in runs if r]

    def found(self):
        return set().union(*(set(r["s"]["found"]) for r in self.runs))

    def key(self):
        k = {}
        for r in self.runs:
            k |= ref_key(r)
        return k

    def sum(self, f):
        return sum(f(r) for r in self.runs)

    def minutes(self):
        """Wall time: the two reviewers of today run in parallel
        (docs/agents/orchestration.md), so the longer one."""
        return max(r["minutes"] for r in self.runs)

    def overlap(self):
        """Reference entries that more than one finding of the review
        matched: in two runs, the same entry reported by both reviewers;
        in one run, the same entry reported twice."""
        hits = Counter()
        for r in self.runs:
            for v in r["judge"]["verdicts"]:
                if v["verdict"] == "match" and v.get("key_id"):
                    hits[v["key_id"]] += 1
        return sum(1 for n in hits.values() if n > 1)


def pair_reviews(today, label_code, label_sec, prs):
    return {pr: Review(today.get((label_code, pr, "code")), today.get((label_sec, pr, "security")))
            for pr in prs if (label_code, pr, "code") in today}


def setup_reviews(today, setups, setup, k, sec_label=None, code_label=None, prs=REPLAY):
    """Run k (0-based) of a setup on each pull request, as a review: a
    `both` run alone, a code setup with today's security run `sec_label`,
    a security setup with today's code run `code_label`."""
    res = {}
    for pr in prs:
        runs = setups.get(setup, {}).get(pr, [])
        if len(runs) <= k:
            continue
        kind = SETUPS[setup]
        if kind == "both":
            res[pr] = Review(runs[k])
        elif kind == "code":
            res[pr] = Review(runs[k], today.get((sec_label, pr, "security")))
        else:
            res[pr] = Review(today.get((code_label, pr, "code")), runs[k])
    return res


def rating_dirs(r):
    c = Counter()
    for d in r["s"]["rating_diff"]:
        if "(replay)" in d:  # a pool match compares with another replay, not an original reviewer
            continue
        _, rest = d.split(": replay ", 1)
        mine, theirs = rest.split(", ")
        _, orig = theirs.split(" ")
        if mine in ORDER and orig in ORDER:
            c["higher" if ORDER[mine] > ORDER[orig] else "lower"] += 1
        else:
            c["no rating"] += 1
    return c


def totals(revs):
    t = Counter()
    for pr, rv in revs.items():
        f, key = rv.found(), rv.key()
        t["k"] += len(f)
        t["n"] += len(key)
        for o in ORIGINS:
            ids = {i for i, e in key.items() if origin(e) == o}
            t[o + "k"] += len(f & ids)
            t[o + "n"] += len(ids)
        mf = {i for i, e in key.items() if e["rating"] == "must-fix"}
        t["mfk"] += len(f & mf)
        t["mfn"] += len(mf)
        t["findings"] += rv.sum(lambda r: r["s"]["findings"])
        t["nv"] += rv.sum(lambda r: len(r["s"]["new_valid"]))
        t["pool"] += rv.sum(lambda r: len(r["s"]["pool_found"]))
        t["inv"] += rv.sum(lambda r: len(r["s"]["new_invalid"]))
        t["fmf"] += rv.sum(lambda r: r["s"]["false_must_fix"])
        t["dup"] += rv.sum(lambda r: r["s"]["duplicates"])
        t["overlap"] += rv.overlap()
        t["usd"] += rv.sum(lambda r: r["cost_usd"])
        t["min"] += rv.minutes()
        t["out"] += rv.sum(lambda r: output_tokens(r))
        for r in rv.runs:
            t.update(rating_dirs(r))
        t["prs"] += 1
    return t


_OUT = {}


def output_tokens(r):
    """Output tokens of every agent of the session, subagents included."""
    if r["run"] not in _OUT:
        # The main agent's name is only a label in by_agent's keys.
        split = r.get("by_agent") or x34.by_agent(r["session"], "reviewer")
        _OUT[r["run"]] = sum(a["output_tokens"] for a in split.values())
    return _OUT[r["run"]]


# ---- tables


def scorecard_row(name, t):
    prs = t["prs"] or 1
    return (f"| {name} | {t['prs']} | {t['k']} of {t['n']} | " + " | ".join(f"{t[o + 'k']} of {t[o + 'n']}" for o in ORIGINS)
            + f" | {t['mfk']} of {t['mfn']} | {t['findings']} | {t['nv']} | {t['pool']} | {t['inv']} | {t['fmf']} | "
            f"{t['dup']} | {t['overlap']} | {t['higher']} | {t['lower']} | {t['usd'] / prs:.2f} | {t['min'] / prs:.1f} | "
            f"{t['out'] / prs / 1000:.0f}k |")


HDR = ("| Setup | PRs | Recall | security origin | code origin | both origin | later | `must-fix` | Findings | "
       "New, valid | Pool | New, not valid | False `must-fix` | Judge dups | Entry reported twice | Rated higher | "
       "Rated lower | $ per PR | Wall min per PR | Output tokens per PR |")


def rows_for(today, setups, prs, base_labels):
    rows = []
    for lab in base_labels:
        rows.append((f"today, `{lab}`", pair_reviews(today, lab, lab, prs)))
    for setup in ("fp-opus", "fp-sonnet"):
        for lab in base_labels:
            rows.append((f"{setup} run 1 + security `{lab}`", setup_reviews(today, setups, setup, 0, sec_label=lab,
                                                                              prs=prs)))
    for setup in ("lanes-opus", "lanes-mixed"):
        rows.append((f"{setup} run 1", setup_reviews(today, setups, setup, 0, prs=prs)))
    return rows


def scorecard(today, setups):
    out("## The scorecard: both reviewers together, the nine replay-set pull requests\n")
    out("A row is what a campaign would get on each pull request: one lanes review, or a code run and a security "
        "run together. Recall is reference entries found, k of n, by the entry's origin: which original "
        "reviewer found it in the campaign (security alone, code alone, both, or later, by an issue or CI). "
        "New, valid and Pool are findings that match no reference entry and that the judge calls valid "
        "(Pool: a valid new finding of an earlier run). Judge dups are findings the judge calls a duplicate "
        "of another finding of the same run. Entry reported twice counts reference entries that two findings "
        "of the review matched, in either run. Rated higher and lower compare a match's rating with each "
        "original reviewer's rating of the entry. Wall minutes take the longer of two parallel reviewers, "
        "agent minutes add them. Output tokens are every agent's, subagents included.\n")
    out(HDR)
    out("|" + "---|" * (HDR.count("|") - 1))
    for name, revs in rows_for(today, setups, REPLAY, ("today-1", "today-2")):
        out(scorecard_row(name, totals(revs)))
    for setup, code in (("sec-opus-high", "today-1"), ("sec-opus-high", "today-2"), ("sec-fable-medium", "today-1"),
                        ("sec-fable-medium", "today-2")):
        out(scorecard_row(f"X35 {setup} + code `{code}`",
                          totals(setup_reviews(today, setups, setup, 0, code_label=code))))
    out("\n## The scorecard: the three spec-drift cases\n")
    out("PR620 had no security review, so its rows hold the code run only. Today's setup ran once (`spec-1`).\n")
    out(HDR)
    out("|" + "---|" * (HDR.count("|") - 1))
    for name, revs in rows_for(today, setups, SPEC, ("spec-1",)):
        out(scorecard_row(name, totals(revs)))


def code_alone(today, setups):
    out("\n## The code reviewer alone: fp setups against today's code runs\n")
    out("| Run | PRs | Recall | security origin | code origin | both origin | later | `must-fix` | Findings | "
        "New, valid | Pool | New, not valid | $ per PR | Min per PR |")
    out("|" + "---|" * 14)
    rows = [(f"today `{lab}` code", {pr: Review(today.get((lab, pr, "code"))) for pr in REPLAY
                                     if (lab, pr, "code") in today}) for lab in ("today-1", "today-2")]
    rows += [(f"{s} run 1", {pr: Review(setups[s][pr][0]) for pr in REPLAY if pr in setups.get(s, {})})
             for s in ("fp-opus", "fp-sonnet")]
    rows += [(f"`spec-1` code, spec cases", {pr: Review(today.get(("spec-1", pr, "code"))) for pr in SPEC})]
    rows += [(f"{s} run 1, spec cases", {pr: Review(setups[s][pr][0]) for pr in SPEC if pr in setups.get(s, {})})
             for s in ("fp-opus", "fp-sonnet")]
    for name, revs in rows:
        t = totals(revs)
        prs = t["prs"] or 1
        out(f"| {name} | {t['prs']} | {t['k']} of {t['n']} | " + " | ".join(f"{t[o + 'k']} of {t[o + 'n']}"
                                                                           for o in ORIGINS)
            + f" | {t['mfk']} of {t['mfn']} | {t['findings']} | {t['nv']} | {t['pool']} | {t['inv']} | "
            f"{t['usd'] / prs:.2f} | {t['min'] / prs:.1f} |")


def per_pr(today, setups):
    out("\n## Per pull request: reference entries found, both reviewers together\n")
    cols = [("today-1", pair_reviews(today, "today-1", "today-1", REPLAY + SPEC)),
            ("today-2", pair_reviews(today, "today-2", "today-2", REPLAY)),
            ("spec-1", pair_reviews(today, "spec-1", "spec-1", SPEC))]
    for s in ("fp-opus", "fp-sonnet"):
        cols.append((f"{s} + sec today-1", setup_reviews(today, setups, s, 0, sec_label="today-1")))
        cols.append((f"{s} + sec spec-1", setup_reviews(today, setups, s, 0, sec_label="spec-1", prs=SPEC)))
    for s in ("lanes-opus", "lanes-mixed"):
        cols.append((f"{s} 1", setup_reviews(today, setups, s, 0, prs=REPLAY + SPEC)))
        cols.append((f"{s} 2", setup_reviews(today, setups, s, 1, prs=REPLAY + SPEC)))
    out("| PR | Key | " + " | ".join(c for c, _ in cols) + " |\n|---|---|" + "---|" * len(cols))
    for pr in REPLAY + SPEC:
        key = next((rv[pr].key() for _, rv in cols if pr in rv), {})
        out(f"| PR{pr} | {len(key)} | " + " | ".join(str(len(rv[pr].found())) if pr in rv else "" for _, rv in cols)
            + " |")


# ---- noise


def disagree(fa, fb, keep=lambda e: True):
    d = n = 0
    for pr in fa:
        if pr not in fb:
            continue
        key = fa[pr].key()
        ids = {i for i, e in key.items() if keep(e)}
        d += len((fa[pr].found() ^ fb[pr].found()) & ids)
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


def cut(d, f=1.0, z=Z_CUT):
    return z * math.sqrt(d * f)


def noise(today, setups):
    out("\n## Noise: today's two runs, and the salvaged second runs\n")
    out("D is the count of reference entries one run found and the other didn't. Cutoffs as in X35: 2 sqrt(D) "
        "for one run against one, 2 sqrt(3D/4) for one run against the mean of two, 2 sqrt(D/2) for two "
        "against two, and with 2.84 in place of 2 for a difference seen 80% of the time. The range is the "
        "exact 95% range of D.\n")
    out("| Pair | PRs | D | Entries | One against one | Range | One against the mean of two | Range | "
        "80%, one against one |")
    out("|" + "---|" * 9)
    t1, t2 = pair_reviews(today, "today-1", "today-1", REPLAY), pair_reviews(today, "today-2", "today-2", REPLAY)
    code1 = {pr: Review(today.get(("today-1", pr, "code"))) for pr in REPLAY}
    code2 = {pr: Review(today.get(("today-2", pr, "code"))) for pr in REPLAY}
    pairs = [("today both together, 1 against 2", t1, t2), ("today code alone, 1 against 2", code1, code2)]
    lo1, lo2 = setup_reviews(today, setups, "lanes-opus", 0), setup_reviews(today, setups, "lanes-opus", 1)
    lm1, lm2 = setup_reviews(today, setups, "lanes-mixed", 0), setup_reviews(today, setups, "lanes-mixed", 1)
    seven = {pr: t1[pr] for pr in lo2}
    pairs += [("lanes-opus, run 1 against run 2", {pr: lo1[pr] for pr in lo2}, lo2),
              ("today both together on the same PRs", seven, {pr: t2[pr] for pr in lo2}),
              ("lanes-mixed, run 1 against run 2", {pr: lm1[pr] for pr in lm2}, lm2),
              ("today both together on the same PRs", {pr: t1[pr] for pr in lm2}, {pr: t2[pr] for pr in lm2})]
    for name, fa, fb in pairs:
        d, n = disagree(fa, fb)
        lo, hi = rate_range(d, n) if n else (0, 0)
        out(f"| {name} | {', '.join(f'PR{p}' for p in sorted(set(fa) & set(fb)))} | {d} | {n} | {cut(d):.1f} | "
            f"{cut(lo):.1f} to {cut(hi):.1f} | {cut(d, 0.75):.1f} | {cut(lo, 0.75):.1f} to {cut(hi, 0.75):.1f} | "
            f"{cut(d, z=Z_CUT + Z_POWER):.1f} |")
    out("\nFound per run on those pull requests:\n")
    for name, fa, fb in pairs:
        a = sum(len(fa[p].found()) for p in fa if p in fb)
        b = sum(len(fb[p].found()) for p in fb if p in fa)
        out(f"- {name}: {a} and {b}")
    out("\nBy group, both together, today 1 against 2 (D, entries, cutoff one against the mean of two):\n")
    for name, keep in [("must-fix", lambda e: e["rating"] == "must-fix")] + [
            (f"origin {o}", lambda e, o=o: origin(e) == o) for o in ORIGINS] + [
            ("all but security origin", lambda e: origin(e) != "security")]:
        d, n = disagree(t1, t2, keep)
        lo, hi = rate_range(d, n) if n else (0, 0)
        out(f"- {name}: D = {d} of {n}, cutoff {cut(d, 0.75):.1f} (range {cut(lo, 0.75):.1f} to "
            f"{cut(hi, 0.75):.1f})")


def two_against_two(today, setups):
    """X36 round 1 (F6): the two-against-two cutoff on the pull requests a
    lanes setup ran twice, from both setups' D, with its range and 80% value."""
    out("\n## Two runs against two, on the pull requests a lanes setup ran twice\n")
    out("Cutoff 2 sqrt((D today + D setup) / 4). The range takes both D at the low or the high end of their exact "
        "95% ranges. The 80% value uses 2.84 in place of 2.\n")
    out("| Setup | PRs | Entries | D today | D setup | Today's runs | Setup's runs | Mean difference | Cutoff | Range | "
        "80% |")
    out("|" + "---|" * 11)
    t1, t2 = pair_reviews(today, "today-1", "today-1", REPLAY), pair_reviews(today, "today-2", "today-2", REPLAY)
    for s in ("lanes-opus", "lanes-mixed"):
        a, b = setup_reviews(today, setups, s, 0), setup_reviews(today, setups, s, 1)
        prs = sorted(b)
        d_t, n = disagree({p: t1[p] for p in prs}, {p: t2[p] for p in prs})
        d_s, _ = disagree({p: a[p] for p in prs}, b)
        f = [sum(len(x[p].found()) for p in prs) for x in (t1, t2, a, b)]
        lo_t, hi_t = rate_range(d_t, n)
        lo_s, hi_s = rate_range(d_s, n)
        out(f"| {s} | {', '.join(f'PR{p}' for p in prs)} | {n} | {d_t} | {d_s} | {f[0]}, {f[1]} | {f[2]}, {f[3]} | "
            f"{(f[2] + f[3] - f[0] - f[1]) / 2:+.1f} | {cut(d_t + d_s, 0.25):.1f} | "
            f"{cut(lo_t + lo_s, 0.25):.1f} to {cut(hi_t + hi_s, 0.25):.1f} | "
            f"{cut(d_t + d_s, 0.25, z=Z_CUT + Z_POWER):.1f} |")


def must_fix_misses(today, setups):
    """X36 round 1 (F1): the `must-fix` entries each review missed, every run."""
    out("\n## `must-fix` entries each review missed, both reviewers together\n")
    rows = [(lab, pair_reviews(today, lab, lab, REPLAY)) for lab in ("today-1", "today-2")]
    rows += [("spec-1, spec cases", pair_reviews(today, "spec-1", "spec-1", SPEC))]
    for s in ("fp-opus", "lanes-opus", "lanes-mixed"):
        for k in (0, 1):
            for prs, where in ((REPLAY, ""), (SPEC, ", spec cases")):
                revs = setup_reviews(today, setups, s, k, sec_label="spec-1" if where else "today-1", prs=prs)
                if revs:
                    rows.append((f"{s} run {k + 1}{where}", revs))
    for name, revs in rows:
        found = n = 0
        missed = []
        for rv in revs.values():
            mf = {i for i, e in rv.key().items() if e["rating"] == "must-fix"}
            found += len(mf & rv.found())
            n += len(mf)
            missed += sorted(mf - rv.found())
        out(f"- {name}, {len(revs)} PRs: {found} of {n}. Missed: {'; '.join(missed) or 'none'}")


def drop_matches(today, setups):
    """X36 round 1 (F9): reference entries matched by a finding the review
    itself rated `drop`, both reviewers together on the replay set. Pool
    matches aren't counted."""
    out("\n## Reference matches by findings rated `drop`, both reviewers together\n")
    out("| Review | Matches | Code run | Security run | Lanes run | Entries |")
    out("|---|---|---|---|---|---|")
    rows = [(lab, pair_reviews(today, lab, lab, REPLAY)) for lab in ("today-1", "today-2")]
    rows += [("fp-opus run 1, code alone", {pr: Review(setups["fp-opus"][pr][0]) for pr in REPLAY
                                            if pr in setups.get("fp-opus", {})})]
    rows += [(f"{s} run 1", setup_reviews(today, setups, s, 0)) for s in ("lanes-opus", "lanes-mixed")]
    for name, revs in rows:
        by, ids = Counter(), []
        for rv in revs.values():
            ref = set(rv.key())
            for r in rv.runs:
                rating = {f["f"]: f["rating"] for f in r["findings"]}
                for v in r["judge"]["verdicts"]:
                    if v["verdict"] == "match" and v.get("key_id") in ref and rating.get(v["f"]) == "drop":
                        by[r["review"]] += 1
                        ids.append(v["key_id"])
        out(f"| {name} | {sum(by.values())} | {by['code'] or ''} | {by['security'] or ''} | {by['both'] or ''} | "
            + "; ".join(sorted(ids)) + " |")


# ---- lanes: duplication and cost


def lanes_detail(setups):
    out("\n## Lanes: candidates, merging and cost per agent\n")
    out("From the synthesis map of each run (`run.json` `synthesis`): the lanes' candidates, the findings, "
        "and the candidates merged into another lane's finding. Cost per agent is the estimate from tokens "
        "at list price (`by_agent`).\n")
    out("| Setup | Run | PR | Candidates | specs | boundaries | correctness | tests | rules | Findings | "
        "Merged away | Dropped | Unaccounted | $ | lead $ | specs $ | boundaries $ | correctness $ | tests $ | "
        "rules $ | Min |")
    out("|" + "---|" * 21)
    tot = {}
    for setup in ("lanes-opus", "lanes-mixed"):
        for pr in REPLAY + SPEC:
            for k, r in enumerate(setups.get(setup, {}).get(pr, [])):
                syn = r.get("synthesis") or {}
                cand = syn.get("candidates") or {}
                split = r.get("by_agent") or {}
                usd = Counter()
                for name, a in split.items():
                    lane = name.split()[0].replace("x36-lane-", "").replace("x36-lanes-", "")
                    usd[lane] += a["usd_est"]
                t = tot.setdefault((setup, k), Counter())
                t["runs"] += 1
                t["min"] += r["minutes"]
                t["usd"] += r["cost_usd"]
                for lane, v in usd.items():
                    t[lane] += v
                if not cand:
                    # The lead wrote no map the parser reads: no merge counts for this run.
                    t["nomap"] += 1
                    out(f"| {setup} | {k + 1} | PR{pr} | no map |  |  |  |  |  | {len(r['findings'])} |  |  |  | "
                        f"{r['cost_usd']:.2f} | "
                        + " | ".join(f"{usd[x]:.2f}" for x in ("lead", "specs", "boundaries", "correctness", "tests",
                                                                "rules"))
                        + f" | {r['minutes']} |")
                    continue
                t["mapped"] += 1
                t["cand"] += sum(cand.values())
                t["find"] += len(r["findings"])
                t["merged"] += syn.get("merged_away") or 0
                t["several"] += syn.get("findings_from_several_lanes") or 0
                t["dropped"] += len(syn.get("dropped") or [])
                t["unacc"] += syn.get("unaccounted") or 0
                out(f"| {setup} | {k + 1} | PR{pr} | {sum(cand.values())} | "
                    + " | ".join(str(cand.get(x, "")) for x in ("specs", "boundaries", "correctness", "tests", "rules"))
                    + f" | {len(r['findings'])} | {syn.get('merged_away', '')} | {len(syn.get('dropped') or [])} | "
                    f"{syn.get('unaccounted', '')} | {r['cost_usd']:.2f} | "
                    + " | ".join(f"{usd[x]:.2f}" for x in ("lead", "specs", "boundaries", "correctness", "tests", "rules"))
                    + f" | {r['minutes']} |")
    out("\nTotals:\n")
    for (setup, k), t in sorted(tot.items()):
        lanes = ", ".join(f"{x} ${t[x]:.2f}" for x in ("lead", "specs", "boundaries", "correctness", "tests", "rules"))
        out(f"- {setup} run {k + 1}: {t['runs']} runs, ${t['usd']:.2f}, {t['min']:.1f} min. "
            f"The {t['mapped']} runs with a map ({t['nomap']} without): {t['cand']} candidates, {t['find']} findings, "
            f"{t['merged']} candidates merged away, {t['several']} findings from more than one lane, "
            f"{t['dropped']} dropped, {t['unacc']} unaccounted. By agent, all runs: {lanes}.")


def diff_size(r):
    st = subprocess.run(["git", "diff", "--shortstat", f"{r['base']}...{r['head']}"], capture_output=True, text=True,
                        cwd=Path(__file__).resolve().parent).stdout
    files = int((st.split(" file") or ["0"])[0].strip() or 0)
    lines = sum(int(x.split()[0]) for x in st.split(",")[1:] if x.strip())
    return files, lines


def cost_by_size(today, setups):
    out("\n## Cost per pull request against the size of the change\n")
    out("Lines are lines added plus removed in `git diff base...head` of the reviewed head. Today is the code "
        "run plus the security run of `today-1` (`spec-1` on the spec cases).\n")
    out("| PR | Files | Lines | today $ | fp-opus $ | fp-sonnet $ | lanes-opus $ | lanes-mixed $ | "
        "lanes-opus / today |")
    out("|" + "---|" * 9)
    for pr in REPLAY + SPEC:
        lab = "spec-1" if pr in SPEC else "today-1"
        rv = Review(today.get((lab, pr, "code")), today.get((lab, pr, "security")))
        head = setups["lanes-opus"][pr][0]
        files, lines = diff_size(head)
        tusd = rv.sum(lambda r: r["cost_usd"])
        cells = [f"{setups[s][pr][0]['cost_usd']:.2f}" if pr in setups.get(s, {}) else ""
                 for s in ("fp-opus", "fp-sonnet", "lanes-opus", "lanes-mixed")]
        lo = setups["lanes-opus"][pr][0]["cost_usd"]
        out(f"| PR{pr} | {files} | {lines} | {tusd:.2f} | " + " | ".join(cells) + f" | {lo / tusd:.2f} |")


def main():
    missing = unjudged()
    today, setups = load()
    out("# X36 tables, judged by claude-opus-5-5-medium\n")
    if missing:
        out(f"Valid runs with no valid judging, left out: {', '.join(missing)}\n")
    c = Counter((s, len(runs)) for s, prs in setups.items() for runs in prs.values())
    out("Runs per pull request, by setup: " + ", ".join(f"{s}: {n} run(s) on {m} PRs" for (s, n), m in sorted(c.items()))
        + "\n")
    scorecard(today, setups)
    code_alone(today, setups)
    per_pr(today, setups)
    noise(today, setups)
    two_against_two(today, setups)
    must_fix_misses(today, setups)
    drop_matches(today, setups)
    lanes_detail(setups)
    cost_by_size(today, setups)


if __name__ == "__main__":
    main()
