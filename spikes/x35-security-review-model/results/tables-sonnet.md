# X35 tables, judged by claude-sonnet-5-5-medium

Judged runs: fable-medium-1 security 9, opus-high-1 security 9, today-1 code 9, today-1 security 9, today-2 code 5, today-2 security 5

## Scorecard of the security reviewer alone, judged by claude-sonnet-5-5-medium

Recall counts reference entries as k of n over the nine pull requests. Valid share is a match or a valid new finding, over the findings that aren't a duplicate within their run. False must-fix is a `must-fix` finding the judge calls not valid. Pool found is a match to a valid new finding of an earlier run.

| Label | Findings | Recall | security | correctness | test | docs | must-fix | fold | Valid share | Not valid | False must-fix | New valid | Pool found | Dups | Rated higher | Rated lower | $ | Minutes | Output tokens | Cache reads | Judge $ |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| today-1 (9 runs) | 52 | 34 of 57 | 19 of 33 | 6 of 10 | 5 of 7 | 4 of 7 | 11 of 13 | 22 of 42 | 37 of 52 | 15 | 0 | 2 | 1 | 0 | 4 | 8 | 50.42 | 106.7 | 474,009 | 33.1 M | 0.66 |
| today-2 (5 runs) | 31 | 24 of 38 | 15 of 23 | 3 of 7 | 4 of 4 | 2 of 4 | 6 of 7 | 18 of 30 | 25 of 31 | 6 | 0 | 0 | 1 | 0 | 2 | 2 | 29.57 | 53.4 | 270,672 | 21.2 M | 0.36 |
| opus-high-1 (9 runs) | 37 | 25 of 57 | 14 of 33 | 4 of 10 | 3 of 7 | 4 of 7 | 8 of 13 | 16 of 42 | 29 of 37 | 6 | 0 | 0 | 4 | 0 | 7 | 11 | 15.86 | 58.2 | 265,887 | 19.1 M | 0.63 |
| fable-medium-1 (9 runs) | 34 | 24 of 57 | 16 of 33 | 4 of 10 | 2 of 7 | 2 of 7 | 10 of 13 | 13 of 42 | 29 of 34 | 5 | 0 | 5 | 0 | 0 | 4 | 7 | 22.44 | 46.0 | 197,382 | 9.5 M | 0.60 |

### Rating differences, by direction and original reviewer

A replay finding that matches a reference entry is compared with each original reviewer's rating of that entry. A difference is a difference in either direction, not an error of either side.

- today-1: higher 4, lower 8. None where security said drop 1, drop where code said fold 1, fold where code said must-fix 6, fold where security said must-fix 1, higher than original code 2, higher than original security 2, lower than original code 7, lower than original security 1, must-fix where code said fold 2, must-fix where security said fold 2, no rating 1.
- today-2: higher 2, lower 2. drop where security said fold 1, fold where code said must-fix 1, higher than original security 2, lower than original code 1, lower than original security 1, must-fix where security said fold 2.
- opus-high-1: higher 7, lower 11. None where code said fold 1, drop where code said fold 3, drop where security said fold 2, fold where code said must-fix 5, fold where security said must-fix 1, higher than original code 2, higher than original security 5, lower than original code 8, lower than original security 3, must-fix where code said fold 2, must-fix where security said fold 5, no rating 1.
- fable-medium-1: higher 4, lower 7. None where security said drop 1, drop where security said fold 1, fold where code said must-fix 5, fold where security said must-fix 1, higher than original code 1, higher than original security 3, lower than original code 5, lower than original security 2, must-fix where code said fold 1, must-fix where security said fold 3, no rating 1.

### Findings by the rating the reviewer gave

| Label | must-fix | fold | drop | none |
|---|---|---|---|---|
| today-1 | 8 | 35 | 8 | 1 |
| today-2 | 9 | 35 | 7 | 0 |
| opus-high-1 | 7 | 18 | 10 | 2 |
| fable-medium-1 | 7 | 19 | 7 | 1 |

### Per pull request: recall, findings, dollars and minutes

| PR | Key | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|---|
| PR722 | 4 | 3 found, 7 findings, $5.68, 16.7 min |  | 2 found, 3 findings, $1.61, 5.3 min | 2 found, 3 findings, $2.25, 5.4 min |
| PR734 | 1 | 1 found, 3 findings, $2.53, 5.9 min | 1 found, 3 findings, $2.62, 5.5 min | 1 found, 1 findings, $0.61, 2.5 min | 1 found, 1 findings, $0.79, 2.0 min |
| PR740 | 7 | 4 found, 6 findings, $5.01, 9.8 min | 5 found, 6 findings, $5.64, 11.3 min | 3 found, 5 findings, $2.42, 8.8 min | 3 found, 4 findings, $2.82, 5.7 min |
| PR746 | 6 | 5 found, 5 findings, $5.44, 11.9 min |  | 3 found, 4 findings, $1.56, 6.3 min | 2 found, 3 findings, $1.99, 4.2 min |
| PR798 | 4 | 3 found, 4 findings, $3.96, 9.2 min |  | 1 found, 2 findings, $0.77, 4.3 min | 2 found, 2 findings, $1.25, 1.9 min |
| PR799 | 8 | 5 found, 6 findings, $5.64, 10.8 min | 7 found, 7 findings, $4.86, 9.4 min | 4 found, 5 findings, $1.63, 6.2 min | 5 found, 6 findings, $3.21, 6.9 min |
| PR804 | 11 | 5 found, 7 findings, $9.63, 13.6 min | 6 found, 7 findings, $10.01, 13.9 min | 3 found, 5 findings, $3.17, 8.1 min | 4 found, 6 findings, $5.03, 9.8 min |
| PR808 | 5 | 5 found, 5 findings, $6.08, 11.7 min |  | 5 found, 5 findings, $1.55, 5.9 min | 3 found, 4 findings, $2.25, 3.9 min |
| PR812 | 11 | 3 found, 9 findings, $6.44, 17.1 min | 5 found, 8 findings, $6.44, 13.3 min | 3 found, 7 findings, $2.55, 10.8 min | 2 found, 5 findings, $2.85, 6.2 min |

## What each setup writes: findings by verdict

| Label | Findings | Match a reference entry | Match the pool | New, valid | New, not valid | Duplicate |
|---|---|---|---|---|---|---|
| today-1 | 52 | 34 | 1 | 2 | 15 | 0 |
| today-2 | 31 | 24 | 1 | 0 | 6 | 0 |
| opus-high-1 | 37 | 27 | 4 | 0 | 6 | 0 |
| fable-medium-1 | 34 | 24 | 0 | 5 | 5 | 0 |

## Noise floor: today-1 against today-2 over all nine pull requests

The method of `analysis.py` in X34-review-replay: for an entry found with chance p, two runs disagree on it with chance 2p(1-p), which is also the variance of the difference of the two totals. So D, the count of entries one run found and the other didn't, estimates the variance of the difference between two setups' totals when nothing differs. Now that both runs cover all nine pull requests, D is counted over the same entries the totals are, so no scaling is needed.

- One run against one run: cutoff 2 sqrt(D).
- One run of a candidate against the mean of today's two runs: the candidate's total has variance D/2 and the mean of two runs D/4, so the cutoff is 2 sqrt(3D/4). This assumes the candidate varies as much as today's setup.
- Means of two runs each: 2 sqrt(D/2).
- Seen 80% of the time: the same with 2.84 in place of 2.

The range comes from the exact 95% range of D as a count of n entries.

| Reviewer | D | Entries | Cutoff, one against one | Range | One against the mean of two | Range | Two against two | Seen 80% of the time, one against one | One against the mean of two |
|---|---|---|---|---|---|---|---|---|---|
| security alone | 8 | 38 | 5.7 | 3.8 to 7.5 | 4.9 | 3.3 to 6.5 | 4.0 | 8.0 | 7.0 |
| code alone | 6 | 38 | 4.9 | 3.0 to 6.9 | 4.2 | 2.6 to 6.0 | 3.5 | 7.0 | 6.0 |
| both together | 7 | 39 | 5.3 | 3.4 to 7.2 | 4.6 | 3.0 to 6.3 | 3.7 | 7.5 | 6.5 |

### Where the runs disagree, per pull request

| PR | security alone | code alone | both together |
|---|---|---|---|
| PR722 |  |  |  |
| PR734 | 1 / 1, 0 one-sided of 1 | 0 / 0, 0 one-sided of 1 | 1 / 1, 0 one-sided of 2 |
| PR740 | 4 / 5, 1 one-sided of 7 | 2 / 2, 0 one-sided of 7 | 4 / 5, 1 one-sided of 7 |
| PR746 |  |  |  |
| PR798 |  |  |  |
| PR799 | 5 / 7, 2 one-sided of 8 | 3 / 4, 1 one-sided of 8 | 6 / 7, 1 one-sided of 8 |
| PR804 | 5 / 6, 1 one-sided of 11 | 3 / 3, 2 one-sided of 11 | 7 / 7, 2 one-sided of 11 |
| PR808 |  |  |  |
| PR812 | 3 / 5, 4 one-sided of 11 | 4 / 3, 3 one-sided of 11 | 5 / 6, 3 one-sided of 11 |

### Per group, security alone

| Group | D | Entries | Cutoff, one against one |
|---|---|---|---|
| security | 6 | 23 | 4.9 |
| correctness | 1 | 7 | 2.0 |
| test | 1 | 4 | 2.0 |
| docs | 0 | 4 | 0.0 |
| must-fix | 3 | 7 | 3.5 |
| fold | 5 | 30 | 4.5 |

## Each security setup against today's two runs

Totals of reference entries found, and the difference from each of today's runs and from their mean.

| Label | Found | Minus today-1 | Minus today-2 | Minus today's mean |
|---|---|---|---|---|
| today-1 | 34 of 57 | +0 | +10 | +5.0 |
| today-2 | 24 of 38 | -10 | +0 | -5.0 |
| opus-high-1 | 25 of 57 | -9 | +1 | -4.0 |
| fable-medium-1 | 24 of 57 | -10 | +0 | -5.0 |

### Per group, security alone

| Group | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|
| security | 19 of 33 | 15 of 23 | 14 of 33 | 16 of 33 |
| correctness | 6 of 10 | 3 of 7 | 4 of 10 | 4 of 10 |
| test | 5 of 7 | 4 of 4 | 3 of 7 | 2 of 7 |
| docs | 4 of 7 | 2 of 4 | 4 of 7 | 2 of 7 |
| must-fix | 11 of 13 | 6 of 7 | 8 of 13 | 10 of 13 |
| fold | 22 of 42 | 18 of 30 | 16 of 42 | 13 of 42 |

## The view a campaign gets: each security setup with today's code reviewer

The union per pull request of one code run and one security run, against the union of both reviewers' keys (58 entries). Today's code reviewer ran twice, so each security setup gets two pairings.

| Security run | With code today-1 | With code today-2 | must-fix, with code today-1 | with code today-2 |
|---|---|---|---|---|
| today-1 | 40 of 58 | 20 of 39 | 11 of 13 | 5 of 7 |
| today-2 | 27 of 39 | 26 of 39 | 6 of 7 | 7 of 7 |
| opus-high-1 | 33 of 58 | 20 of 39 | 8 of 13 | 5 of 7 |
| fable-medium-1 | 34 of 58 | 20 of 39 | 10 of 13 | 6 of 7 |

Today's code reviewer alone: 23 of 57 (today-1) and 12 of 38 (today-2).

## Recall by where a reference entry came from

The original reviewer that reported the entry in the campaign: the security reviewer alone (Fable 5.2 at high), the code reviewer alone, both, or neither (found later, by an issue or CI). Deferred findings count for the reviewer that wrote them.

| Origin | Entries | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|---|
| security | 23 | 13 | 12 | 8 | 9 |
| both | 17 | 17 | 8 | 14 | 13 |
| code | 16 | 4 | 4 | 3 | 2 |
| later | 1 | 0 | 0 | 0 | 0 |

Today's two runs disagree, by origin (D, and the cutoff 2 sqrt(3D/4) for one run against the mean of two):

- security: D = 4, cutoff 3.5
- both: D = 0, cutoff 0.0
- code: D = 4, cutoff 3.5
- later: D = 0, cutoff 0.0
- all but security: D = 4, cutoff 3.5

The must-fix entries alone:

| Origin | Entries | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|---|
| security | 3 | 1 | 2 | 0 | 1 |
| both | 9 | 9 | 4 | 8 | 9 |
| code | 1 | 1 | 0 | 0 | 0 |
| later | 0 | 0 | 0 | 0 | 0 |
