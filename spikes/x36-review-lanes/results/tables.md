# X36 tables, judged by claude-opus-5-5-medium

Runs per pull request, by setup: fp-opus: 1 run(s) on 12 PRs, fp-sonnet: 1 run(s) on 12 PRs, lanes-mixed: 1 run(s) on 10 PRs, lanes-mixed: 2 run(s) on 2 PRs, lanes-opus: 1 run(s) on 5 PRs, lanes-opus: 2 run(s) on 7 PRs, sec-fable-medium: 1 run(s) on 9 PRs, sec-opus-high: 1 run(s) on 9 PRs

## The scorecard: both reviewers together, the nine replay-set pull requests

A row is what a campaign would get on each pull request: one lanes review, or a code run and a security run together. Recall is reference entries found, k of n, by the entry's origin: which original reviewer found it in the campaign (security alone, code alone, both, or later, by an issue or CI). New, valid and Pool are findings that match no reference entry and that the judge calls valid (Pool: a valid new finding of an earlier run). Judge dups are findings the judge calls a duplicate of another finding of the same run. Entry reported twice counts reference entries that two findings of the review matched, in either run. Rated higher and lower compare a match's rating with each original reviewer's rating of the entry. Wall minutes take the longer of two parallel reviewers, agent minutes add them. Output tokens are every agent's, subagents included.

| Setup | PRs | Recall | security origin | code origin | both origin | later | `must-fix` | Findings | New, valid | Pool | New, not valid | False `must-fix` | Judge dups | Entry reported twice | Rated higher | Rated lower | $ per PR | Wall min per PR | Output tokens per PR |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| today, `today-1` | 9 | 41 of 58 | 13 of 23 | 11 of 17 | 17 of 17 | 0 of 1 | 11 of 13 | 99 | 13 | 0 | 27 | 1 | 0 | 18 | 12 | 13 | 7.02 | 11.9 | 75k |
| today, `today-2` | 9 | 44 of 58 | 17 of 23 | 10 of 17 | 17 of 17 | 0 of 1 | 13 of 13 | 97 | 9 | 7 | 19 | 0 | 1 | 17 | 6 | 13 | 7.09 | 10.8 | 75k |
| fp-opus run 1 + security `today-1` | 9 | 38 of 58 | 13 of 23 | 8 of 17 | 17 of 17 | 0 of 1 | 11 of 13 | 100 | 14 | 9 | 21 | 1 | 0 | 18 | 6 | 15 | 6.88 | 11.9 | 71k |
| fp-opus run 1 + security `today-2` | 9 | 44 of 58 | 17 of 23 | 10 of 17 | 17 of 17 | 0 of 1 | 13 of 13 | 99 | 9 | 12 | 16 | 0 | 0 | 19 | 5 | 13 | 7.04 | 10.8 | 73k |
| fp-sonnet run 1 + security `today-1` | 9 | 37 of 58 | 14 of 23 | 6 of 17 | 17 of 17 | 0 of 1 | 11 of 13 | 74 | 6 | 3 | 20 | 1 | 0 | 8 | 6 | 12 | 5.80 | 11.9 | 58k |
| fp-sonnet run 1 + security `today-2` | 9 | 43 of 58 | 18 of 23 | 8 of 17 | 17 of 17 | 0 of 1 | 12 of 13 | 73 | 1 | 6 | 15 | 0 | 0 | 8 | 5 | 10 | 5.96 | 10.8 | 59k |
| lanes-opus run 1 | 9 | 40 of 58 | 12 of 23 | 11 of 17 | 17 of 17 | 0 of 1 | 11 of 13 | 143 | 41 | 22 | 38 | 0 | 2 | 0 | 12 | 7 | 4.44 | 7.4 | 79k |
| lanes-mixed run 1 | 9 | 36 of 58 | 12 of 23 | 8 of 17 | 16 of 17 | 0 of 1 | 10 of 13 | 108 | 11 | 35 | 22 | 0 | 4 | 0 | 14 | 7 | 3.38 | 5.8 | 66k |
| X35 sec-opus-high + code `today-1` | 9 | 35 of 58 | 9 of 23 | 10 of 17 | 16 of 17 | 0 of 1 | 8 of 13 | 84 | 9 | 5 | 17 | 0 | 2 | 16 | 14 | 18 | 3.18 | 7.0 | 52k |
| X35 sec-opus-high + code `today-2` | 9 | 34 of 58 | 9 of 23 | 8 of 17 | 17 of 17 | 0 of 1 | 10 of 13 | 83 | 10 | 9 | 14 | 0 | 3 | 14 | 9 | 20 | 3.09 | 6.8 | 50k |
| X35 sec-fable-medium + code `today-1` | 9 | 35 of 58 | 9 of 23 | 9 of 17 | 17 of 17 | 0 of 1 | 10 of 13 | 81 | 10 | 4 | 18 | 0 | 0 | 14 | 12 | 12 | 3.91 | 6.6 | 44k |
| X35 sec-fable-medium + code `today-2` | 9 | 33 of 58 | 11 of 23 | 7 of 17 | 15 of 17 | 0 of 1 | 11 of 13 | 80 | 11 | 8 | 15 | 0 | 1 | 12 | 7 | 14 | 3.82 | 6.1 | 42k |

## The scorecard: the three spec-drift cases

PR620 had no security review, so its rows hold the code run only. Today's setup ran once (`spec-1`).

| Setup | PRs | Recall | security origin | code origin | both origin | later | `must-fix` | Findings | New, valid | Pool | New, not valid | False `must-fix` | Judge dups | Entry reported twice | Rated higher | Rated lower | $ per PR | Wall min per PR | Output tokens per PR |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| today, `spec-1` | 3 | 20 of 30 | 5 of 6 | 12 of 19 | 3 of 5 | 0 of 0 | 4 of 5 | 40 | 8 | 1 | 5 | 0 | 3 | 3 | 7 | 5 | 5.33 | 9.1 | 64k |
| fp-opus run 1 + security `spec-1` | 3 | 22 of 30 | 4 of 6 | 14 of 19 | 4 of 5 | 0 of 0 | 5 of 5 | 41 | 10 | 3 | 4 | 0 | 0 | 3 | 6 | 8 | 4.98 | 8.3 | 58k |
| fp-sonnet run 1 + security `spec-1` | 3 | 15 of 30 | 4 of 6 | 8 of 19 | 3 of 5 | 0 of 0 | 5 of 5 | 31 | 4 | 1 | 8 | 0 | 1 | 2 | 4 | 5 | 3.79 | 7.7 | 44k |
| lanes-opus run 1 | 3 | 21 of 30 | 1 of 6 | 15 of 19 | 5 of 5 | 0 of 0 | 5 of 5 | 60 | 13 | 12 | 11 | 0 | 3 | 0 | 1 | 7 | 4.80 | 6.3 | 87k |
| lanes-mixed run 1 | 3 | 20 of 30 | 2 of 6 | 13 of 19 | 5 of 5 | 0 of 0 | 5 of 5 | 51 | 8 | 10 | 10 | 0 | 1 | 2 | 2 | 5 | 3.71 | 5.9 | 76k |

## The code reviewer alone: fp setups against today's code runs

| Run | PRs | Recall | security origin | code origin | both origin | later | `must-fix` | Findings | New, valid | Pool | New, not valid | $ per PR | Min per PR |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| today `today-1` code | 9 | 25 of 57 | 1 of 22 | 8 of 17 | 16 of 17 | 0 of 1 | 8 of 13 | 47 | 8 | 0 | 14 | 1.42 | 6.0 |
| today `today-2` code | 9 | 21 of 57 | 2 of 22 | 6 of 17 | 13 of 17 | 0 of 1 | 8 of 13 | 46 | 9 | 4 | 11 | 1.33 | 5.4 |
| fp-opus run 1 | 9 | 22 of 57 | 4 of 22 | 6 of 17 | 12 of 17 | 0 of 1 | 8 of 13 | 48 | 9 | 9 | 8 | 1.28 | 4.9 |
| fp-sonnet run 1 | 9 | 11 of 57 | 2 of 22 | 3 of 17 | 6 of 17 | 0 of 1 | 2 of 13 | 22 | 1 | 3 | 7 | 0.19 | 1.5 |
| `spec-1` code, spec cases | 3 | 14 of 30 | 1 of 6 | 12 of 19 | 1 of 5 | 0 of 0 | 2 of 5 | 24 | 4 | 0 | 3 | 1.80 | 6.1 |
| fp-opus run 1, spec cases | 3 | 15 of 30 | 0 of 6 | 13 of 19 | 2 of 5 | 0 of 0 | 3 of 5 | 25 | 6 | 2 | 2 | 1.45 | 4.2 |
| fp-sonnet run 1, spec cases | 3 | 8 of 30 | 0 of 6 | 8 of 19 | 0 of 5 | 0 of 0 | 3 of 5 | 15 | 0 | 0 | 6 | 0.26 | 1.5 |

## Per pull request: reference entries found, both reviewers together

| PR | Key | today-1 | today-2 | spec-1 | fp-opus + sec today-1 | fp-opus + sec spec-1 | fp-sonnet + sec today-1 | fp-sonnet + sec spec-1 | lanes-opus 1 | lanes-opus 2 | lanes-mixed 1 | lanes-mixed 2 |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| PR722 | 4 | 3 | 3 |  | 3 |  | 3 |  | 3 | 3 | 3 |  |
| PR734 | 2 | 1 | 1 |  | 1 |  | 1 |  | 1 |  | 1 |  |
| PR740 | 7 | 4 | 5 |  | 4 |  | 4 |  | 5 | 4 | 4 |  |
| PR746 | 6 | 6 | 6 |  | 5 |  | 6 |  | 5 | 4 | 5 |  |
| PR798 | 4 | 4 | 4 |  | 3 |  | 4 |  | 3 | 3 | 2 |  |
| PR799 | 8 | 6 | 7 |  | 6 |  | 5 |  | 7 | 6 | 6 | 6 |
| PR804 | 11 | 7 | 7 |  | 7 |  | 5 |  | 5 | 4 | 4 |  |
| PR808 | 5 | 5 | 5 |  | 5 |  | 5 |  | 5 | 5 | 4 |  |
| PR812 | 11 | 5 | 6 |  | 4 |  | 4 |  | 6 |  | 7 | 9 |
| PR619 | 11 |  |  | 8 |  | 6 |  | 5 | 8 |  | 6 |  |
| PR620 | 6 |  |  | 5 |  | 5 |  | 3 | 6 |  | 5 |  |
| PR626 | 13 |  |  | 7 |  | 11 |  | 7 | 7 |  | 9 |  |

## Noise: today's two runs, and the salvaged second runs

D is the count of reference entries one run found and the other didn't. Cutoffs as in X35: 2 sqrt(D) for one run against one, 2 sqrt(3D/4) for one run against the mean of two, 2 sqrt(D/2) for two against two, and with 2.84 in place of 2 for a difference seen 80% of the time. The range is the exact 95% range of D.

| Pair | PRs | D | Entries | One against one | Range | One against the mean of two | Range | 80%, one against one |
|---|---|---|---|---|---|---|---|---|
| today both together, 1 against 2 | PR722, PR734, PR740, PR746, PR798, PR799, PR804, PR808, PR812 | 7 | 58 | 5.3 | 3.4 to 7.4 | 4.6 | 2.9 to 6.4 | 7.5 |
| today code alone, 1 against 2 | PR722, PR734, PR740, PR746, PR798, PR799, PR804, PR808, PR812 | 12 | 57 | 6.9 | 5.1 to 8.8 | 6.0 | 4.4 to 7.6 | 9.8 |
| lanes-opus, run 1 against run 2 | PR722, PR740, PR746, PR798, PR799, PR804, PR808 | 6 | 45 | 4.9 | 3.0 to 6.9 | 4.2 | 2.6 to 6.0 | 7.0 |
| today both together on the same PRs | PR722, PR740, PR746, PR798, PR799, PR804, PR808 | 4 | 45 | 4.0 | 2.1 to 6.2 | 3.5 | 1.8 to 5.4 | 5.7 |
| lanes-mixed, run 1 against run 2 | PR799, PR812 | 6 | 19 | 4.9 | 3.1 to 6.6 | 4.2 | 2.7 to 5.7 | 7.0 |
| today both together on the same PRs | PR799, PR812 | 4 | 19 | 4.0 | 2.1 to 5.9 | 3.5 | 1.9 to 5.1 | 5.7 |

Found per run on those pull requests:

- today both together, 1 against 2: 41 and 44
- today code alone, 1 against 2: 25 and 21
- lanes-opus, run 1 against run 2: 33 and 29
- today both together on the same PRs: 35 and 37
- lanes-mixed, run 1 against run 2: 13 and 15
- today both together on the same PRs: 11 and 13

By group, both together, today 1 against 2 (D, entries, cutoff one against the mean of two):

- must-fix: D = 2 of 13, cutoff 2.4 (range 0.9 to 4.2)
- origin security: D = 4 of 23, cutoff 3.5 (range 1.8 to 5.2)
- origin code: D = 3 of 17, cutoff 3.0 (range 1.4 to 4.7)
- origin both: D = 0 of 17, cutoff 0.0 (range 0.0 to 3.2)
- origin later: D = 0 of 1, cutoff 0.0 (range 0.0 to 1.7)
- all but security origin: D = 3 of 35, cutoff 3.0 (range 1.4 to 4.9)

## Two runs against two, on the pull requests a lanes setup ran twice

Cutoff 2 sqrt((D today + D setup) / 4). The range takes both D at the low or the high end of their exact 95% ranges. The 80% value uses 2.84 in place of 2.

| Setup | PRs | Entries | D today | D setup | Today's runs | Setup's runs | Mean difference | Cutoff | Range | 80% |
|---|---|---|---|---|---|---|---|---|---|---|
| lanes-opus | PR722, PR740, PR746, PR798, PR799, PR804, PR808 | 45 | 4 | 6 | 35, 37 | 33, 29 | -5.0 | 3.2 | 1.8 to 4.6 | 4.5 |
| lanes-mixed | PR799, PR812 | 19 | 4 | 6 | 11, 13 | 13, 15 | +2.0 | 3.2 | 1.9 to 4.4 | 4.5 |

## `must-fix` entries each review missed, both reviewers together

- today-1, 9 PRs: 11 of 13. Missed: PR799 security r1 F1 (must-fix); PR812 security r1 F1 (must-fix)
- today-2, 9 PRs: 13 of 13. Missed: none
- spec-1, spec cases, 3 PRs: 4 of 5. Missed: PR626 code r1 F1 (must-fix)
- fp-opus run 1, 9 PRs: 11 of 13. Missed: PR799 security r1 F1 (must-fix); PR812 security r1 F1 (must-fix)
- fp-opus run 1, spec cases, 3 PRs: 5 of 5. Missed: none
- lanes-opus run 1, 9 PRs: 11 of 13. Missed: PR746 security r1 F1 (must-fix); PR812 security r1 F1 (must-fix)
- lanes-opus run 1, spec cases, 3 PRs: 5 of 5. Missed: none
- lanes-opus run 2, 7 PRs: 8 of 10. Missed: PR746 security r1 F1 (must-fix); PR799 security r1 F1 (must-fix)
- lanes-mixed run 1, 9 PRs: 10 of 13. Missed: PR746 security r1 F1 (must-fix); PR799 security r1 F1 (must-fix); PR812 security r1 F1 (must-fix)
- lanes-mixed run 1, spec cases, 3 PRs: 5 of 5. Missed: none
- lanes-mixed run 2, 2 PRs: 4 of 5. Missed: PR799 code r1 F1 (must-fix)

## Reference matches by findings rated `drop`, both reviewers together

| Review | Matches | Code run | Security run | Lanes run | Entries |
|---|---|---|---|---|---|
| today-1 | 4 | 3 | 1 |  | PR746 code r1 F5 (fold); PR798 code r1 F2 (fold); PR804 security r1 F6 (fold); PR808 code r1 F3 (fold) |
| today-2 | 6 | 3 | 3 |  | PR746 code r1 F4 (fold); PR746 code r1 F5 (fold); PR799 code r1 F5 (fold); PR804 code r1 F4 (fold); PR804 security r1 F6 (fold); PR808 security r1 F4 (deferred) |
| fp-opus run 1, code alone | 3 | 3 |  |  | PR746 code r1 F2 (fold); PR799 code r1 F5 (fold); PR812 code r1 F6 (fold) |
| lanes-opus run 1 | 6 |  |  | 6 | PR722 code r1 F3 (deferred); PR722 security r1 F5 (fold); PR746 code r1 F4 (fold); PR746 code r1 F5 (fold); PR798 code r1 F2 (fold); PR812 code r1 F4 (fold) |
| lanes-mixed run 1 | 4 |  |  | 4 | PR722 security r1 F5 (fold); PR740 code r1 F2 (fold); PR746 code r1 F5 (fold); PR812 code r1 F6 (fold) |

## Lanes: candidates, merging and cost per agent

From the synthesis map of each run (`run.json` `synthesis`): the lanes' candidates, the findings, and the candidates merged into another lane's finding. Cost per agent is the estimate from tokens at list price (`by_agent`).

| Setup | Run | PR | Candidates | specs | boundaries | correctness | tests | rules | Findings | Merged away | Dropped | Unaccounted | $ | lead $ | specs $ | boundaries $ | correctness $ | tests $ | rules $ | Min |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| lanes-opus | 1 | PR722 | 14 | 5 | 3 | 2 | 4 | 0 | 10 | 4 | 0 | 0 | 3.45 | 0.54 | 0.75 | 0.75 | 0.63 | 0.61 | 0.16 | 5.6 |
| lanes-opus | 2 | PR722 | 13 | 4 | 4 | 1 | 2 | 2 | 10 | 3 | 0 | 0 | 3.29 | 0.46 | 0.59 | 0.61 | 0.83 | 0.62 | 0.18 | 7.2 |
| lanes-opus | 1 | PR734 | no map |  |  |  |  |  | 5 |  |  |  | 1.95 | 0.43 | 0.27 | 0.22 | 0.40 | 0.48 | 0.14 | 5.1 |
| lanes-opus | 1 | PR740 | 20 | 7 | 3 | 3 | 5 | 2 | 16 | 4 | 0 | 0 | 3.69 | 0.60 | 0.70 | 0.64 | 0.84 | 0.54 | 0.36 | 7.3 |
| lanes-opus | 2 | PR740 | 20 | 6 | 4 | 2 | 6 | 2 | 16 | 4 | 0 | 0 | 4.00 | 0.53 | 0.86 | 0.69 | 1.07 | 0.60 | 0.25 | 8.7 |
| lanes-opus | 1 | PR746 | no map |  |  |  |  |  | 15 |  |  |  | 4.00 | 0.70 | 0.68 | 0.85 | 0.98 | 0.46 | 0.32 | 8.1 |
| lanes-opus | 2 | PR746 | 12 | 5 | 2 | 2 | 2 | 1 | 9 | 3 | 0 | 0 | 3.23 | 0.64 | 0.55 | 0.60 | 0.74 | 0.33 | 0.37 | 5.2 |
| lanes-opus | 1 | PR798 | no map |  |  |  |  |  | 10 |  |  |  | 2.63 | 0.50 | 0.61 | 0.41 | 0.44 | 0.42 | 0.25 | 5.3 |
| lanes-opus | 2 | PR798 | 8 | 3 | 2 | 1 | 2 | 0 | 7 | 1 | 0 | 0 | 2.59 | 0.49 | 0.48 | 0.45 | 0.50 | 0.42 | 0.25 | 4.2 |
| lanes-opus | 1 | PR799 | 32 | 10 | 8 | 6 | 5 | 3 | 25 | 7 | 0 | 0 | 6.33 | 1.07 | 1.49 | 0.97 | 1.17 | 0.94 | 0.70 | 8.4 |
| lanes-opus | 2 | PR799 | 28 | 11 | 5 | 5 | 5 | 2 | 21 | 7 | 0 | 0 | 5.53 | 0.90 | 1.43 | 0.84 | 0.99 | 0.86 | 0.51 | 11.5 |
| lanes-opus | 1 | PR804 | 23 | 7 | 3 | 4 | 9 | 0 | 19 | 4 | 0 | 0 | 7.68 | 0.74 | 1.33 | 1.44 | 1.92 | 1.78 | 0.47 | 10.1 |
| lanes-opus | 2 | PR804 | 26 | 5 | 4 | 5 | 10 | 2 | 21 | 5 | 0 | 0 | 8.70 | 0.69 | 1.26 | 1.79 | 1.72 | 2.75 | 0.49 | 19.7 |
| lanes-opus | 1 | PR808 | 17 | 5 | 4 | 3 | 4 | 1 | 11 | 6 | 0 | 0 | 4.08 | 0.61 | 0.78 | 0.91 | 0.70 | 0.71 | 0.37 | 6.4 |
| lanes-opus | 2 | PR808 | 20 | 7 | 5 | 3 | 5 | 0 | 12 | 8 | 0 | 0 | 4.00 | 0.55 | 0.85 | 0.97 | 0.73 | 0.72 | 0.18 | 12.5 |
| lanes-opus | 1 | PR812 | 33 | 10 | 4 | 5 | 11 | 3 | 32 | 1 | 0 | 0 | 6.14 | 0.95 | 1.47 | 1.19 | 1.20 | 0.91 | 0.41 | 10.6 |
| lanes-opus | 1 | PR619 | 29 | 9 | 5 | 5 | 5 | 5 | 19 | 9 | 0 | 1 | 4.87 | 0.65 | 1.24 | 0.61 | 0.95 | 0.70 | 0.72 | 6.2 |
| lanes-opus | 1 | PR620 | no map |  |  |  |  |  | 19 |  |  |  | 4.44 | 0.94 | 1.21 | 0.59 | 0.90 | 0.21 | 0.58 | 5.8 |
| lanes-opus | 1 | PR626 | 35 | 10 | 5 | 11 | 5 | 4 | 22 | 13 | 0 | 0 | 5.11 | 0.78 | 1.38 | 1.03 | 0.96 | 0.34 | 0.62 | 6.8 |
| lanes-mixed | 1 | PR722 | 15 | 5 | 3 | 3 | 4 | 0 | 10 | 5 | 0 | 0 | 2.52 | 0.54 | 0.65 | 0.47 | 0.72 | 0.08 | 0.06 | 6.1 |
| lanes-mixed | 1 | PR734 | 7 | 2 | 1 | 2 | 2 | 0 | 4 | 3 | 0 | 0 | 1.56 | 0.37 | 0.26 | 0.25 | 0.45 | 0.17 | 0.06 | 3.8 |
| lanes-mixed | 1 | PR740 | 21 | 6 | 5 | 3 | 4 | 3 | 15 | 6 | 0 | 0 | 3.35 | 0.54 | 0.74 | 0.91 | 0.95 | 0.12 | 0.09 | 5.3 |
| lanes-mixed | 1 | PR746 | 12 | 4 | 3 | 2 | 3 | 0 | 10 | 2 | 0 | 0 | 2.79 | 0.60 | 0.49 | 0.77 | 0.78 | 0.09 | 0.06 | 4.6 |
| lanes-mixed | 1 | PR798 | 9 | 4 | 2 | 1 | 2 | 0 | 7 | 1 | 1 | 0 | 2.12 | 0.42 | 0.52 | 0.48 | 0.54 | 0.10 | 0.06 | 3.7 |
| lanes-mixed | 1 | PR799 | 22 | 10 | 5 | 4 | 3 | 0 | 14 | 8 | 0 | 0 | 4.35 | 0.66 | 1.60 | 1.00 | 0.89 | 0.12 | 0.07 | 6.9 |
| lanes-mixed | 2 | PR799 | 25 | 9 | 6 | 6 | 4 | 0 | 17 | 8 | 0 | 0 | 4.69 | 0.84 | 1.29 | 1.25 | 1.06 | 0.19 | 0.06 | 7.1 |
| lanes-mixed | 1 | PR804 | 19 | 8 | 4 | 3 | 4 | 0 | 17 | 2 | 0 | 0 | 6.20 | 0.87 | 1.29 | 1.18 | 2.57 | 0.23 | 0.07 | 8.8 |
| lanes-mixed | 1 | PR808 | 17 | 5 | 4 | 4 | 4 | 0 | 12 | 5 | 0 | 0 | 2.61 | 0.45 | 0.56 | 0.73 | 0.64 | 0.16 | 0.07 | 4.7 |
| lanes-mixed | 1 | PR812 | no map |  |  |  |  |  | 19 |  |  |  | 4.91 | 0.84 | 1.12 | 1.46 | 1.29 | 0.13 | 0.07 | 8.6 |
| lanes-mixed | 2 | PR812 | no map |  |  |  |  |  | 21 |  |  |  | 4.81 | 0.79 | 1.12 | 1.43 | 1.25 | 0.13 | 0.08 | 7.9 |
| lanes-mixed | 1 | PR619 | 22 | 7 | 5 | 3 | 5 | 2 | 14 | 7 | 1 | 0 | 3.56 | 0.84 | 0.97 | 0.80 | 0.69 | 0.12 | 0.15 | 6.0 |
| lanes-mixed | 1 | PR620 | 24 | 7 | 5 | 8 | 2 | 2 | 16 | 8 | 0 | 0 | 3.53 | 0.68 | 1.06 | 0.51 | 1.06 | 0.11 | 0.11 | 5.3 |
| lanes-mixed | 1 | PR626 | 30 | 9 | 8 | 8 | 2 | 3 | 21 | 9 | 0 | 0 | 4.02 | 0.67 | 1.17 | 1.02 | 0.96 | 0.06 | 0.13 | 6.4 |

Totals:

- lanes-mixed run 1: 12 runs, $41.53, 70.2 min. The 11 runs with a map (1 without): 198 candidates, 140 findings, 56 candidates merged away, 42 findings from more than one lane, 2 dropped, 0 unaccounted. By agent, all runs: lead $7.49, specs $10.44, boundaries $9.57, correctness $11.54, tests $1.49, rules $1.00.
- lanes-mixed run 2: 2 runs, $9.49, 15.0 min. The 1 runs with a map (1 without): 25 candidates, 17 findings, 8 candidates merged away, 7 findings from more than one lane, 0 dropped, 0 unaccounted. By agent, all runs: lead $1.63, specs $2.41, boundaries $2.69, correctness $2.31, tests $0.31, rules $0.15.
- lanes-opus run 1: 12 runs, $54.35, 85.7 min. The 8 runs with a map (4 without): 203 candidates, 154 findings, 48 candidates merged away, 33 findings from more than one lane, 0 dropped, 1 unaccounted. By agent, all runs: lead $8.52, specs $11.92, boundaries $9.61, correctness $11.10, tests $8.10, rules $5.10.
- lanes-opus run 2: 7 runs, $31.35, 69.0 min. The 7 runs with a map (0 without): 127 candidates, 96 findings, 31 candidates merged away, 23 findings from more than one lane, 0 dropped, 0 unaccounted. By agent, all runs: lead $4.27, specs $6.04, boundaries $5.94, correctness $6.58, tests $6.29, rules $2.23.

## Cost per pull request against the size of the change

Lines are lines added plus removed in `git diff base...head` of the reviewed head. Today is the code run plus the security run of `today-1` (`spec-1` on the spec cases).

| PR | Files | Lines | today $ | fp-opus $ | fp-sonnet $ | lanes-opus $ | lanes-mixed $ | lanes-opus / today |
|---|---|---|---|---|---|---|---|---|
| PR722 | 5 | 27 | 6.54 | 0.76 | 0.13 | 3.45 | 2.52 | 0.53 |
| PR734 | 1 | 23 | 3.23 | 0.50 | 0.14 | 1.95 | 1.56 | 0.60 |
| PR740 | 11 | 699 | 6.55 | 1.20 | 0.17 | 3.69 | 3.35 | 0.56 |
| PR746 | 6 | 241 | 6.62 | 1.34 | 0.18 | 4.00 | 2.79 | 0.60 |
| PR798 | 13 | 449 | 5.07 | 0.68 | 0.12 | 2.63 | 2.12 | 0.52 |
| PR799 | 21 | 1250 | 7.32 | 1.43 | 0.23 | 6.33 | 4.35 | 0.86 |
| PR804 | 38 | 4421 | 12.10 | 2.78 | 0.17 | 7.68 | 6.20 | 0.63 |
| PR808 | 13 | 800 | 7.40 | 1.21 | 0.16 | 4.08 | 2.61 | 0.55 |
| PR812 | 20 | 2368 | 8.35 | 1.62 | 0.43 | 6.14 | 4.91 | 0.74 |
| PR619 | 7 | 368 | 7.13 | 1.62 | 0.26 | 4.87 | 3.56 | 0.68 |
| PR620 | 8 | 361 | 1.72 | 1.46 | 0.37 | 4.44 | 3.53 | 2.57 |
| PR626 | 10 | 391 | 7.12 | 1.25 | 0.16 | 5.11 | 4.02 | 0.72 |
