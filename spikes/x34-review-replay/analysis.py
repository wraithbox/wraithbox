"""X34's tables for the result page, from the runs and judgings in X34_HOME.

    python3 -I analysis.py [<judge name>] > results/analysis-<judge>.md

Reads only: no session, no network. The judge name defaults to Opus 5.5
at medium. Every table counts reference entries (the reference list and
the deferred findings), not the pool of new findings, unless it says so.
"""

import itertools
import math
import sys
from collections import Counter
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import x34  # noqa: E402

JNAME = sys.argv[1] if len(sys.argv) > 1 else x34.DEFAULT_JUDGE
OTHER = "claude-sonnet-5-5-medium" if JNAME == x34.DEFAULT_JUDGE else x34.DEFAULT_JUDGE
NOISE_PRS = (734, 740, 799, 804, 812)
GROUPS = x34.COARSE + ("must-fix",)


def out(s=""):
    print(s)


def runs_scored():
    rs = [r for r in x34.all_runs(JNAME) if not r["void"]]
    return [(r, x34.score_run(r)) for r in rs]


def key_of(r):
    return {e["id"]: e for e in r["judge"]["key"] if e["source"] != "pool"}


def in_group(e, g):
    return e["rating"] == "must-fix" if g == "must-fix" else e["coarse"] == g


def ab_counts(key, fa, fb):
    """Found by A, by B and by both, and the entries, per group."""
    counts = {}
    for g in ("all",) + GROUPS:
        ids = {i for i, e in key.items() if g == "all" or in_group(e, g)}
        a, b = fa & ids, fb & ids
        counts[g] = (len(a), len(b), len(a & b), len(ids))
    return counts


def cells_of(counts):
    """`a/b/both of n` per group, `-` for an empty group."""
    return [f"{a}/{b}/{both} of {n}" if n else "-" for a, b, both, n in counts.values()]


def add_counts(total, counts):
    for g, c in counts.items():
        total[g] = tuple(x + y for x, y in zip(total.get(g, (0, 0, 0, 0)), c))


def ab_row(key, fa, fb):
    """Found by A, by B and by both, per group, as `a/b/both of n`."""
    return cells_of(ab_counts(key, fa, fb))


def noise(scored):
    out("## Noise floor: replay against replay\n")
    out("Cells are `A/B/both of n`: reference entries found by run A, by run B, and by both, "
        "out of the n entries in that group. Every valid replicate of a pull request and reviewer is "
        "paired with every other.\n")
    hdr = "| PR | Reviewer | Run A | Run B | All | " + " | ".join(GROUPS) + " |"
    out(hdr)
    out("|" + "---|" * (hdr.count("|") - 1))
    sym = []  # (pr, reviewer, entries found by one run only, key size), today-1 against today-2
    totals = {"code": {}, "security": {}}
    for pr in NOISE_PRS:
        for review in ("code", "security"):
            reps = sorted([(r, s) for r, s in scored if r["pr"] == pr and r["review"] == review],
                          key=lambda x: x[0]["started"])
            for (ra, sa), (rb, sb) in itertools.combinations(reps, 2):
                key = key_of(ra)
                fa, fb = set(sa["found"]), set(sb["found"])
                out(f"| PR{pr} | {review} | {ra['label']} | {rb['label']} | " + " | ".join(ab_row(key, fa, fb)) + " |")
                if (ra["label"], rb["label"]) == ("today-1", "today-2"):
                    sym.append((pr, review, len(fa ^ fb), len(key)))
                    add_counts(totals[review], ab_counts(key, fa, fb))
    for review, total in totals.items():
        out(f"| Total | {review} | today-1 | today-2 | " + " | ".join(cells_of(total)) + " |")
    out("\n### Both reviewers together (the union per pull request)\n")
    out("A replicate of the setup is one code run and one security run, and the key is the union of both "
        "reviewers' keys (PR734's two reviews ran at different heads, so its union key has two entries). "
        "The class columns compare the today-1 pair with the today-2 pair. The last two columns range over "
        "every pair of replicates that share no run, the extras included.\n")
    out("| PR | All, today-1 against today-2 | " + " | ".join(GROUPS) +
        " | Disjoint pairs | A/B/both, range |")
    out("|" + "---|" * (len(GROUPS) + 4))
    usym = []  # (pr, entries found by one replicate only, key size), today-1 against today-2
    utotal = {}
    for pr in NOISE_PRS:
        code = [(r, s) for r, s in scored if r["pr"] == pr and r["review"] == "code"]
        sec = [(r, s) for r, s in scored if r["pr"] == pr and r["review"] == "security"]
        key = key_of(code[0][0]) | key_of(sec[0][0])

        def found(c, s):
            return set(c[1]["found"]) | set(s[1]["found"])

        by_label = {}
        for c, s in itertools.product(code, sec):
            if c[0]["label"] == s[0]["label"]:
                by_label[c[0]["label"]] = found(c, s)
        canon_counts = ab_counts(key, by_label["today-1"], by_label["today-2"])
        add_counts(utotal, canon_counts)
        canon = cells_of(canon_counts)
        pairs = []
        for (ca, sa), (cb, sb) in itertools.combinations(list(itertools.product(code, sec)), 2):
            if ca[0]["run"] != cb[0]["run"] and sa[0]["run"] != sb[0]["run"]:
                fa, fb = found(ca, sa), found(cb, sb)
                pairs.append((len(fa), len(fb), len(fa & fb), len(fa ^ fb)))
        rng = [f"{min(p[i] for p in pairs)} to {max(p[i] for p in pairs)}" for i in range(3)]
        out(f"| PR{pr} | " + " | ".join(canon) + f" | {len(pairs)} | {rng[0]} / {rng[1]} / {rng[2]} of {len(key)} |")
        usym.append((pr, len(by_label["today-1"] ^ by_label["today-2"]), len(key)))
    out("| Total | " + " | ".join(cells_of(utotal)) + " | | |")
    return sym, usym


def ranges(scored):
    out("\n### Range of recall per pull request and reviewer, over every valid replicate\n")
    out("| PR | Reviewer | Runs | Found (reference) | Key |\n|---|---|---|---|---|")
    for pr in NOISE_PRS:
        for review in ("code", "security", "union"):
            if review == "union":
                code = [s for r, s in scored if r["pr"] == pr and r["review"] == "code"]
                sec = [s for r, s in scored if r["pr"] == pr and r["review"] == "security"]
                vals = [len(set(c["found"]) | set(s["found"])) for c in code for s in sec]
                rc = next(r for r, s in scored if r["pr"] == pr and r["review"] == "code")
                rs = next(r for r, s in scored if r["pr"] == pr and r["review"] == "security")
                n = len(key_of(rc) | key_of(rs))
                out(f"| PR{pr} | both | {len(code)} x {len(sec)} | {min(vals)} to {max(vals)} | {n} |")
                continue
            ss = [s for r, s in scored if r["pr"] == pr and r["review"] == review]
            vals = sorted(len(s["found"]) for s in ss)
            out(f"| PR{pr} | {review} | {len(ss)} | {', '.join(map(str, vals))} | {ss[0]['key']} |")


def binom_cdf(k, n, p):
    return sum(math.comb(n, i) * p ** i * (1 - p) ** (n - i) for i in range(k + 1))


def rate_range(d, n, level=0.95):
    """The exact (Clopper-Pearson) range of a rate seen as d of n, by bisection."""
    tail = (1 - level) / 2

    def solve(f):
        lo, hi = 0.0, 1.0
        for _ in range(60):
            mid = (lo + hi) / 2
            lo, hi = (mid, hi) if f(mid) else (lo, mid)
        return (lo + hi) / 2

    low = 0.0 if d == 0 else solve(lambda p: 1 - binom_cdf(d - 1, n, p) < tail)
    high = 1.0 if d == n else solve(lambda p: binom_cdf(d, n, p) > tail)
    return low, high


Z_CUT = 2.0  # the cutoff: about 1 in 20 identical setups differ by more, both ways together
Z_POWER = 0.8416  # added to Z_CUT, a real difference of that size is seen 80% of the time


def threshold(sym, usym, scored):
    """How far apart two setups' totals over the nine pull requests can be
    by chance alone. Two runs of one setup differ, entry by entry, in the
    entries only one of them found: for an entry found with chance p, a run
    pair disagrees on it with chance 2p(1-p), which is also the variance of
    the difference. So, with entries independent of each other and the same
    rate for both setups, the variance of the difference of two totals is
    the expected count of entries found by one run only. The rate is pooled
    over the today-1 and today-2 runs of the five pull requests that ran
    twice: disagreeing entries over entries."""
    out("\n### How large a difference is more than chance\n")
    out("The rate is pooled over the today-1 and today-2 runs of the five pull requests that ran twice. "
        "The cutoff is twice the standard deviation of the difference of two totals over the nine pull "
        "requests: two setups that are the same differ by more about 1 time in 20. The range comes from the "
        "exact 95% range of the disagreeing count. A real difference is seen 80% of the time when it is "
        f"{Z_CUT + Z_POWER:.2f} standard deviations. Two runs per setup compare the means of two runs.\n")
    out("| Reviewer | Disagreeing entries | Rate | Rate, 95% range | Entries, nine PRs | Cutoff, one run "
        "| Range | Cutoff, two runs | Range | Seen 80% of the time, one run | Two runs |")
    out("|" + "---|" * 11)
    t1 = [r for r, s in scored if r["label"] == "today-1"]
    n9s = {review: sum(len(key_of(r)) for r in t1 if r["review"] == review) for review in ("code", "security")}
    n9s["both reviewers"] = sum(len(key_of(next(r for r in t1 if r["pr"] == pr and r["review"] == "code"))
                                    | key_of(next(r for r in t1 if r["pr"] == pr and r["review"] == "security")))
                                for pr in {r["pr"] for r in t1})
    for name, rows in (("code", [(d, n) for _, rv, d, n in sym if rv == "code"]),
                       ("security", [(d, n) for _, rv, d, n in sym if rv == "security"]),
                       ("both reviewers", [(d, n) for _, d, n in usym])):
        d, n = sum(x[0] for x in rows), sum(x[1] for x in rows)
        n9 = n9s[name]
        rate = d / n
        lo, hi = rate_range(d, n)

        def cut(r, z=Z_CUT, runs=1):
            return z * math.sqrt(r * n9 / runs)

        out(f"| {name} | {d} of {n} | {rate:.0%} | {lo:.0%} to {hi:.0%} | {n9} | {cut(rate):.1f} | "
            f"{cut(lo):.1f} to {cut(hi):.1f} | {cut(rate, runs=2):.1f} | {cut(lo, runs=2):.1f} to "
            f"{cut(hi, runs=2):.1f} | {cut(rate, Z_CUT + Z_POWER):.1f} | {cut(rate, Z_CUT + Z_POWER, 2):.1f} |")
    out("\nOn the five pull requests alone, the cutoff for one run is twice the square root of the "
        "disagreeing count:")
    for name, rows in (("code", [x for x in sym if x[1] == "code"]),
                       ("security", [x for x in sym if x[1] == "security"])):
        d, n = sum(x[2] for x in rows), sum(x[3] for x in rows)
        out(f"- {name}: {d} disagreeing entries of {n}, cutoff {2 * math.sqrt(d):.1f}.")


def scorecard(scored, label="today-1"):
    out(f"\n## Scorecard: {label}, judged by {JNAME}\n")
    rows = [(r, s) for r, s in scored if r["label"] == label]
    out("| PR | Reviewer | Findings | Recall | " + " | ".join(GROUPS) + " | fold | Valid share | False must-fix | "
        "Dups | Pool found | New valid | $ | Min | Tokens out |")
    out("|" + "---|" * 18)
    tot = Counter()
    for r, s in sorted(rows, key=lambda x: (x[0]["pr"], x[0]["review"])):
        c = s["by_class"]
        out(f"| PR{r['pr']} | {r['review']} | {s['findings']} | {len(s['found'])} of {s['key']} | "
            + " | ".join(x34.kn(c[g]) for g in GROUPS) + f" | {x34.kn(c['fold'])} | {x34.kn(s['valid_share'])} | "
            f"{s['false_must_fix']} | {s['duplicates']} | {len(s['pool_found'])} | {len(s['new_valid'])} | "
            f"{s['cost_usd']:.2f} | {s['minutes']} | {s['tokens']['output']} |")
        for g in GROUPS + ("fold",):
            tot[g + "k"] += c[g][0]
            tot[g + "n"] += c[g][1]
        tot["findings"] += s["findings"]
        tot["vs_k"] += s["valid_share"][0]
        tot["vs_n"] += s["valid_share"][1]
        tot["fmf"] += s["false_must_fix"]
        tot["dups"] += s["duplicates"]
        tot["usd_" + r["review"]] += s["cost_usd"]
        tot["min_" + r["review"]] += s["minutes"]
        tot["jusd"] += s["judge_usd"]
    out("\n### Per reviewer, over the nine pull requests\n")
    out("| Reviewer | Recall | " + " | ".join(GROUPS) + " | Valid share | False must-fix | $ | Min |")
    out("|" + "---|" * (len(GROUPS) + 6))
    for review in ("code", "security"):
        rr = [s for r, s in rows if r["review"] == review]
        cells = [x34.kn((sum(s["by_class"][g][0] for s in rr), sum(s["by_class"][g][1] for s in rr)))
                 for g in GROUPS]
        rec = (sum(len(s["found"]) for s in rr), sum(s["key"] for s in rr))
        vs = (sum(s["valid_share"][0] for s in rr), sum(s["valid_share"][1] for s in rr))
        out(f"| {review} | {x34.kn(rec)} | " + " | ".join(cells) + f" | {x34.kn(vs)} | "
            f"{sum(s['false_must_fix'] for s in rr)} | {sum(s['cost_usd'] for s in rr):.2f} | "
            f"{sum(s['minutes'] for s in rr):.1f} |")
    union(rows)
    out(f"\nJudging these {len(rows)} runs cost ${tot['jusd']:.2f}.")
    return rows


def union(rows):
    out("\n### Both reviewers together, and their overlap\n")
    out("| PR | Key | Found by either | Found by both reviewers | must-fix found by either |\n|---|---|---|---|---|")
    tk = tf = tb = mk = mf = 0
    for pr in sorted({r["pr"] for r, _ in rows}):
        c = [s for r, s in rows if r["pr"] == pr and r["review"] == "code"]
        se = [s for r, s in rows if r["pr"] == pr and r["review"] == "security"]
        key = {}
        for r, _ in rows:
            if r["pr"] == pr:
                key |= key_of(r)
        fc = set(c[0]["found"]) | set(c[0]["pool_found"]) if c else set()
        fs = set(se[0]["found"]) | set(se[0]["pool_found"]) if se else set()
        ref_either = {i for i in fc | fs if i in key}
        both = fc & fs
        musts = {i for i, e in key.items() if e["rating"] == "must-fix"}
        out(f"| PR{pr} | {len(key)} | {len(ref_either)} | {len(both)} | {len(ref_either & musts)} of {len(musts)} |")
        tk, tf, tb = tk + len(key), tf + len(ref_either), tb + len(both)
        mk, mf = mk + len(musts), mf + len(ref_either & musts)
    out(f"| all | {tk} | {tf} | {tb} | {mf} of {mk} |")


def costs(scored):
    out("\n## Cost of one replay of one setup\n")
    out("| Label | Reviewer | Runs | $ total | $ per run, range | Minutes per run, range | Judge $ |")
    out("|---|---|---|---|---|---|---|")
    for label in ("today-1", "today-2"):
        for review in ("code", "security"):
            ss = [s for r, s in scored if r["label"] == label and r["review"] == review]
            if not ss:
                continue
            cs = [s["cost_usd"] for s in ss]
            ms = [s["minutes"] for s in ss]
            out(f"| {label} | {review} | {len(ss)} | {sum(cs):.2f} | {min(cs):.2f} to {max(cs):.2f} | "
                f"{min(ms)} to {max(ms)} | {sum(s['judge_usd'] for s in ss):.2f} |")


def originals(scored):
    out("\n## Replay against the original round 1 reviews\n")
    out("The answer key was built from the originals' own findings, so they score high on it by construction.\n")
    out("| PR | Reviewer | Original | today-1 | today-2 |\n|---|---|---|---|---|")
    for pr, review, head in sorted({(r["pr"], r["review"], r["head"]) for r, _ in scored}):
        o = x34.originals(pr, review, head)
        t = {r["label"]: s for r, s in scored if r["pr"] == pr and r["review"] == review}
        cell = {lab: (f"{len(t[lab]['found'])} of {t[lab]['key']}" if lab in t else "") for lab in ("today-1", "today-2")}
        out(f"| PR{pr} | {review} | {len(o['found'])} of {o['key']} | {cell['today-1']} | {cell['today-2']} |")


def ref_match(v, judging):
    """The reference entry a verdict matches, or None: a pool match is a valid new finding."""
    if v is None or v["verdict"] != "match" or not v.get("key_id"):
        return None
    e = next((e for e in judging["key"] if e["id"] == v["key_id"]), None)
    return v["key_id"] if e and e["source"] != "pool" else None


def valid(v):
    if v is None or v["verdict"] == "duplicate":
        return None
    return v["verdict"] in ("match", "new-valid")


def judge_split():
    """The two judges compared, split into what drives recall and what
    drives the valid share and the pool."""
    out(f"\n## The two judges: {JNAME} against {OTHER}\n")
    c = Counter()
    for run in x34.load_runs():
        rd = x34.run_dir(run["run"])
        ja = x34.load_judging(rd / f"judge-{JNAME}" / "judge.json")
        jb = x34.load_judging(rd / f"judge-{OTHER}" / "judge.json")
        if not ja or not jb or ja["void"] or jb["void"]:
            continue
        c["runs"] += 1
        va = {v["f"]: v for v in ja["verdicts"]}
        vb = {v["f"]: v for v in jb["verdicts"]}
        for f in run["findings"]:
            a, b = va.get(f["f"]), vb.get(f["f"])
            c["findings"] += 1
            ma, mb = ref_match(a, ja), ref_match(b, jb)
            if ma or mb:
                c["match_any"] += 1
                c["match_same"] += ma == mb
                c["match_a_only"] += bool(ma) and not mb
                c["match_b_only"] += bool(mb) and not ma
                c["match_other_entry"] += bool(ma) and bool(mb) and ma != mb
            else:
                c["match_none_both"] += 1
            wa, wb = valid(a), valid(b)
            if wa is None or wb is None:
                c["dup_either"] += 1
                continue
            c["valid_judged"] += 1
            c["valid_same"] += wa == wb
            c["valid_a_only"] += wa and not wb
            c["valid_b_only"] += wb and not wa
            if not ma and not mb:
                c["new_both"] += 1
                c["new_same"] += wa == wb
    out(f"{c['runs']} runs, {c['findings']} findings.\n")
    out(f"- Matching (drives recall): {c['match_any']} findings match a reference entry by at least one judge. "
        f"Both judges name the same entry for {c['match_same']}. Only {JNAME} matches {c['match_a_only']}, "
        f"only {OTHER} matches {c['match_b_only']}, and they name different entries for "
        f"{c['match_other_entry']}. Both call {c['match_none_both']} no reference match.")
    out(f"- Validity (drives the valid share and the pool): of {c['valid_judged']} findings that neither judge "
        f"calls a duplicate, they agree on valid or not for {c['valid_same']}. Only {JNAME} calls "
        f"{c['valid_a_only']} valid, only {OTHER} {c['valid_b_only']}. Of the {c['new_both']} that neither "
        f"matches to a reference entry, they agree for {c['new_same']}. {c['dup_either']} findings are a "
        f"duplicate for at least one judge.")


def main():
    scored = runs_scored()
    out(f"# X34 analysis, judged by {JNAME}\n")
    out(f"{len(scored)} valid runs. Labels: " + ", ".join(f"{k} {v}" for k, v in
                                                       sorted(Counter(r['label'] for r, _ in scored).items())) + "\n")
    sym, usym = noise(scored)
    ranges(scored)
    threshold(sym, usym, scored)
    originals(scored)
    scorecard(scored)
    costs(scored)
    judge_split()


if __name__ == "__main__":
    main()
