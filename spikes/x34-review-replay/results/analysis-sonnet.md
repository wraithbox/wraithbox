# X34 analysis, judged by claude-sonnet-5-5-medium

34 valid runs. Labels: proof 2, proof-extra 1, today-1 18, today-1-extra 3, today-2 10

## Noise floor: replay against replay

Cells are `A/B/both of n`: reference entries found by run A, by run B, and by both, out of the n entries in that group. Every valid replicate of a pull request and reviewer is paired with every other.

| PR | Reviewer | Run A | Run B | All | security | correctness | test | docs | other | must-fix |
|---|---|---|---|---|---|---|---|---|---|---|
| PR734 | code | proof | today-1 | 0/0/0 of 1 | - | - | 0/0/0 of 1 | - | - | - |
| PR734 | code | proof | today-2 | 0/0/0 of 1 | - | - | 0/0/0 of 1 | - | - | - |
| PR734 | code | today-1 | today-2 | 0/0/0 of 1 | - | - | 0/0/0 of 1 | - | - | - |
| PR734 | security | proof | proof-extra | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR734 | security | proof | today-1 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR734 | security | proof | today-2 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR734 | security | proof-extra | today-1 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR734 | security | proof-extra | today-2 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR734 | security | today-1 | today-2 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | - | - | - |
| PR740 | code | today-1 | today-1-extra | 2/3/2 of 7 | 2/3/2 of 5 | 0/0/0 of 1 | 0/0/0 of 1 | - | - | 1/1/1 of 1 |
| PR740 | code | today-1 | today-2 | 2/2/2 of 7 | 2/2/2 of 5 | 0/0/0 of 1 | 0/0/0 of 1 | - | - | 1/1/1 of 1 |
| PR740 | code | today-1-extra | today-2 | 3/2/2 of 7 | 3/2/2 of 5 | 0/0/0 of 1 | 0/0/0 of 1 | - | - | 1/1/1 of 1 |
| PR740 | security | today-1 | today-2 | 4/5/4 of 7 | 3/4/3 of 5 | 0/0/0 of 1 | 1/1/1 of 1 | - | - | 1/1/1 of 1 |
| PR799 | code | today-1 | today-2 | 3/4/3 of 8 | 0/1/0 of 4 | 1/1/1 of 1 | 1/1/1 of 1 | 1/1/1 of 2 | - | 0/1/0 of 2 |
| PR799 | security | today-1 | today-2 | 5/7/5 of 8 | 2/3/2 of 4 | 1/1/1 of 1 | 0/1/0 of 1 | 2/2/2 of 2 | - | 1/2/1 of 2 |
| PR804 | code | today-1 | today-1-extra | 3/3/2 of 11 | 2/2/2 of 6 | 1/0/0 of 3 | 0/1/0 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 |
| PR804 | code | today-1 | today-2 | 3/3/2 of 11 | 2/2/2 of 6 | 1/0/0 of 3 | 0/1/0 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 |
| PR804 | code | today-1-extra | today-2 | 3/3/3 of 11 | 2/2/2 of 6 | 0/0/0 of 3 | 1/1/1 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 |
| PR804 | security | today-1 | today-2 | 5/6/5 of 11 | 3/4/3 of 6 | 1/1/1 of 3 | 1/1/1 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 |
| PR812 | code | today-1 | today-2 | 4/3/2 of 11 | 2/1/1 of 8 | 1/2/1 of 2 | - | 1/0/0 of 1 | - | 1/2/1 of 3 |
| PR812 | security | today-1 | today-2 | 3/5/2 of 11 | 1/4/1 of 8 | 2/1/1 of 2 | - | 0/0/0 of 1 | - | 2/2/1 of 3 |
| Total | code | today-1 | today-2 | 12/12/9 of 38 | 6/6/5 of 23 | 3/3/2 of 7 | 1/2/1 of 4 | 2/1/1 of 4 | - | 3/5/3 of 7 |
| Total | security | today-1 | today-2 | 18/24/17 of 38 | 9/15/9 of 23 | 4/3/3 of 7 | 3/4/3 of 4 | 2/2/2 of 4 | - | 5/6/4 of 7 |

### Both reviewers together (the union per pull request)

A replicate of the setup is one code run and one security run, and the key is the union of both reviewers' keys (PR734's two reviews ran at different heads, so its union key has two entries). The class columns compare the today-1 pair with the today-2 pair. The last two columns range over every pair of replicates that share no run, the extras included.

| PR | All, today-1 against today-2 | security | correctness | test | docs | other | must-fix | Disjoint pairs | A/B/both, range |
|---|---|---|---|---|---|---|---|---|---|
| PR734 | 1/1/1 of 2 | - | - | 1/1/1 of 2 | - | - | - | 36 | 1 to 1 / 1 to 1 / 1 to 1 of 2 |
| PR740 | 4/5/4 of 7 | 3/4/3 of 5 | 0/0/0 of 1 | 1/1/1 of 1 | - | - | 1/1/1 of 1 | 6 | 4 to 5 / 4 to 5 / 4 to 4 of 7 |
| PR799 | 6/7/6 of 8 | 2/3/2 of 4 | 1/1/1 of 1 | 1/1/1 of 1 | 2/2/2 of 2 | - | 1/2/1 of 2 | 2 | 6 to 7 / 6 to 7 / 6 to 6 of 8 |
| PR804 | 7/7/6 of 11 | 4/5/4 of 6 | 2/1/1 of 3 | 1/1/1 of 1 | 0/0/0 of 1 | - | 1/1/1 of 1 | 6 | 6 to 8 / 6 to 7 / 6 to 6 of 11 |
| PR812 | 5/6/4 of 11 | 2/4/2 of 8 | 2/2/2 of 2 | - | 1/0/0 of 1 | - | 2/3/2 of 3 | 2 | 5 to 6 / 3 to 6 / 2 to 4 of 11 |
| Total | 23/26/21 of 39 | 11/16/11 of 23 | 5/4/4 of 7 | 4/4/4 of 5 | 3/2/2 of 4 | - | 5/7/5 of 7 | | |

### Range of recall per pull request and reviewer, over every valid replicate

| PR | Reviewer | Runs | Found (reference) | Key |
|---|---|---|---|---|
| PR734 | code | 3 | 0, 0, 0 | 1 |
| PR734 | security | 4 | 1, 1, 1, 1 | 1 |
| PR734 | both | 3 x 4 | 1 to 1 | 2 |
| PR740 | code | 3 | 2, 2, 3 | 7 |
| PR740 | security | 2 | 4, 5 | 7 |
| PR740 | both | 3 x 2 | 4 to 5 | 7 |
| PR799 | code | 2 | 3, 4 | 8 |
| PR799 | security | 2 | 5, 7 | 8 |
| PR799 | both | 2 x 2 | 6 to 7 | 8 |
| PR804 | code | 3 | 3, 3, 3 | 11 |
| PR804 | security | 2 | 5, 6 | 11 |
| PR804 | both | 3 x 2 | 6 to 8 | 11 |
| PR812 | code | 2 | 3, 4 | 11 |
| PR812 | security | 2 | 3, 5 | 11 |
| PR812 | both | 2 x 2 | 3 to 6 | 11 |

### How large a difference is more than chance

The rate is pooled over the today-1 and today-2 runs of the five pull requests that ran twice. The cutoff is twice the standard deviation of the difference of two totals over the nine pull requests: two setups that are the same differ by more about 1 time in 20. The range comes from the exact 95% range of the disagreeing count. A real difference is seen 80% of the time when it is 2.84 standard deviations. Two runs per setup compare the means of two runs.

| Reviewer | Disagreeing entries | Rate | Rate, 95% range | Entries, nine PRs | Cutoff, one run | Range | Cutoff, two runs | Range | Seen 80% of the time, one run | Two runs |
|---|---|---|---|---|---|---|---|---|---|---|
| code | 6 of 38 | 16% | 6% to 31% | 57 | 6.0 | 3.7 to 8.4 | 4.2 | 2.6 to 6.0 | 8.5 | 6.0 |
| security | 8 of 38 | 21% | 10% to 37% | 57 | 6.9 | 4.7 to 9.2 | 4.9 | 3.3 to 6.5 | 9.8 | 7.0 |
| both reviewers | 7 of 39 | 18% | 8% to 34% | 58 | 6.5 | 4.2 to 8.8 | 4.6 | 3.0 to 6.2 | 9.2 | 6.5 |

On the five pull requests alone, the cutoff for one run is twice the square root of the disagreeing count:
- code: 6 disagreeing entries of 38, cutoff 4.9.
- security: 8 disagreeing entries of 38, cutoff 5.7.

## Replay against the original round 1 reviews

The answer key was built from the originals' own findings, so they score high on it by construction.

| PR | Reviewer | Original | today-1 | today-2 |
|---|---|---|---|---|
| PR722 | code | 2 of 4 | 2 of 4 |  |
| PR722 | security | 3 of 4 | 3 of 4 |  |
| PR734 | code | 1 of 1 | 0 of 1 | 0 of 1 |
| PR734 | security | 1 of 1 | 1 of 1 | 1 of 1 |
| PR740 | code | 4 of 7 | 2 of 7 | 2 of 7 |
| PR740 | security | 4 of 7 | 4 of 7 | 5 of 7 |
| PR746 | code | 5 of 6 | 4 of 6 |  |
| PR746 | security | 4 of 6 | 5 of 6 |  |
| PR798 | code | 2 of 4 | 1 of 4 |  |
| PR798 | security | 3 of 4 | 3 of 4 |  |
| PR799 | code | 5 of 8 | 3 of 8 | 4 of 8 |
| PR799 | security | 6 of 8 | 5 of 8 | 7 of 8 |
| PR804 | code | 5 of 11 | 3 of 11 | 3 of 11 |
| PR804 | security | 7 of 11 | 5 of 11 | 6 of 11 |
| PR808 | code | 4 of 5 | 4 of 5 |  |
| PR808 | security | 5 of 5 | 5 of 5 |  |
| PR812 | code | 6 of 11 | 4 of 11 | 3 of 11 |
| PR812 | security | 7 of 11 | 3 of 11 | 5 of 11 |

## Scorecard: today-1, judged by claude-sonnet-5-5-medium

| PR | Reviewer | Findings | Recall | security | correctness | test | docs | other | must-fix | fold | Valid share | False must-fix | Dups | Pool found | New valid | $ | Min | Tokens out |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| PR722 | code | 4 | 2 of 4 | 1 of 2 | 1 of 1 | 0 of 1 | - | - | 1 of 1 | 1 of 3 | 3 of 4 | 0 | 0 | 0 | 1 | 0.86 | 5.7 | 12899 |
| PR722 | security | 7 | 3 of 4 | 2 of 2 | 1 of 1 | 0 of 1 | - | - | 1 of 1 | 2 of 3 | 4 of 7 | 0 | 0 | 0 | 1 | 5.68 | 16.7 | 51132 |
| PR734 | code | 1 | 0 of 1 | - | - | 0 of 1 | - | - | - | 0 of 1 | 0 of 1 | 0 | 0 | 0 | 0 | 0.70 | 3.6 | 10153 |
| PR734 | security | 3 | 1 of 1 | - | - | 1 of 1 | - | - | - | 1 of 1 | 1 of 3 | 0 | 0 | 0 | 0 | 2.53 | 5.9 | 24491 |
| PR740 | code | 5 | 2 of 7 | 2 of 5 | 0 of 1 | 0 of 1 | - | - | 1 of 1 | 1 of 5 | 3 of 5 | 0 | 0 | 0 | 1 | 1.54 | 5.8 | 24956 |
| PR740 | security | 6 | 4 of 7 | 3 of 5 | 0 of 1 | 1 of 1 | - | - | 1 of 1 | 3 of 5 | 4 of 6 | 0 | 0 | 0 | 0 | 5.01 | 9.8 | 49242 |
| PR746 | code | 7 | 4 of 6 | 1 of 3 | 1 of 1 | 1 of 1 | 1 of 1 | - | 1 of 2 | 3 of 4 | 5 of 7 | 0 | 0 | 0 | 1 | 1.18 | 9.0 | 20758 |
| PR746 | security | 5 | 5 of 6 | 3 of 3 | 0 of 1 | 1 of 1 | 1 of 1 | - | 2 of 2 | 3 of 4 | 5 of 5 | 0 | 0 | 0 | 0 | 5.44 | 11.9 | 54511 |
| PR798 | code | 4 | 1 of 4 | 1 of 2 | - | 0 of 1 | 0 of 1 | - | 1 of 1 | 0 of 3 | 1 of 4 | 0 | 0 | 0 | 0 | 1.11 | 4.5 | 19031 |
| PR798 | security | 4 | 3 of 4 | 2 of 2 | - | 1 of 1 | 0 of 1 | - | 1 of 1 | 2 of 3 | 3 of 4 | 0 | 0 | 0 | 0 | 3.96 | 9.2 | 38791 |
| PR799 | code | 7 | 3 of 8 | 0 of 4 | 1 of 1 | 1 of 1 | 1 of 2 | - | 0 of 2 | 3 of 6 | 7 of 7 | 0 | 0 | 0 | 4 | 1.68 | 5.1 | 24090 |
| PR799 | security | 6 | 5 of 8 | 2 of 4 | 1 of 1 | 0 of 1 | 2 of 2 | - | 1 of 2 | 4 of 6 | 6 of 6 | 0 | 0 | 1 | 0 | 5.64 | 10.8 | 55305 |
| PR804 | code | 7 | 3 of 11 | 2 of 6 | 1 of 3 | 0 of 1 | 0 of 1 | - | 1 of 1 | 2 of 10 | 3 of 7 | 1 | 0 | 0 | 0 | 2.47 | 6.3 | 37270 |
| PR804 | security | 7 | 5 of 11 | 3 of 6 | 1 of 3 | 1 of 1 | 0 of 1 | - | 1 of 1 | 4 of 10 | 6 of 7 | 0 | 0 | 0 | 1 | 9.63 | 13.6 | 77702 |
| PR808 | code | 6 | 4 of 5 | 2 of 3 | 1 of 1 | - | 1 of 1 | - | 2 of 2 | 2 of 2 | 4 of 6 | 0 | 0 | 0 | 0 | 1.32 | 5.5 | 23475 |
| PR808 | security | 5 | 5 of 5 | 3 of 3 | 1 of 1 | - | 1 of 1 | - | 2 of 2 | 2 of 2 | 5 of 5 | 0 | 0 | 0 | 0 | 6.08 | 11.7 | 57927 |
| PR812 | code | 6 | 4 of 11 | 2 of 8 | 1 of 2 | - | 1 of 1 | - | 1 of 3 | 3 of 8 | 5 of 6 | 0 | 0 | 0 | 1 | 1.92 | 8.9 | 28660 |
| PR812 | security | 9 | 3 of 11 | 1 of 8 | 2 of 2 | - | 0 of 1 | - | 2 of 3 | 1 of 8 | 3 of 9 | 0 | 0 | 0 | 0 | 6.44 | 17.1 | 64908 |

### Per reviewer, over the nine pull requests

| Reviewer | Recall | security | correctness | test | docs | other | must-fix | Valid share | False must-fix | $ | Min |
|---|---|---|---|---|---|---|---|---|---|---|---|
| code | 23 of 57 | 11 of 33 | 6 of 10 | 2 of 7 | 4 of 7 | - | 8 of 13 | 31 of 47 | 1 | 12.78 | 54.4 |
| security | 34 of 57 | 19 of 33 | 6 of 10 | 5 of 7 | 4 of 7 | - | 11 of 13 | 37 of 52 | 0 | 50.42 | 106.7 |

### Both reviewers together, and their overlap

| PR | Key | Found by either | Found by both reviewers | must-fix found by either |
|---|---|---|---|---|
| PR722 | 4 | 3 | 2 | 1 of 1 |
| PR734 | 2 | 1 | 0 | 0 of 0 |
| PR740 | 7 | 4 | 2 | 1 of 1 |
| PR746 | 6 | 6 | 3 | 2 of 2 |
| PR798 | 4 | 3 | 1 | 1 of 1 |
| PR799 | 8 | 6 | 2 | 1 of 2 |
| PR804 | 11 | 7 | 1 | 1 of 1 |
| PR808 | 5 | 5 | 4 | 2 of 2 |
| PR812 | 11 | 5 | 2 | 2 of 3 |
| all | 58 | 40 | 17 | 11 of 13 |

Judging these 18 runs cost $1.27.

## Cost of one replay of one setup

| Label | Reviewer | Runs | $ total | $ per run, range | Minutes per run, range | Judge $ |
|---|---|---|---|---|---|---|
| today-1 | code | 9 | 12.78 | 0.70 to 2.47 | 3.6 to 9.0 | 0.61 |
| today-1 | security | 9 | 50.42 | 2.53 to 9.63 | 5.9 to 17.1 | 0.66 |
| today-2 | code | 5 | 7.65 | 0.58 to 2.68 | 2.7 to 6.5 | 0.37 |
| today-2 | security | 5 | 29.57 | 2.62 to 10.01 | 5.5 to 13.9 | 0.36 |

## The two judges: claude-sonnet-5-5-medium against claude-opus-5-5-medium

34 runs, 181 findings.

- Matching (drives recall): 105 findings match a reference entry by at least one judge. Both judges name the same entry for 103. Only claude-sonnet-5-5-medium matches 0, only claude-opus-5-5-medium matches 2, and they name different entries for 0. Both call 76 no reference match.
- Validity (drives the valid share and the pool): of 179 findings that neither judge calls a duplicate, they agree on valid or not for 162. Only claude-sonnet-5-5-medium calls 6 valid, only claude-opus-5-5-medium 11. Of the 74 that neither matches to a reference entry, they agree for 59. 2 findings are a duplicate for at least one judge.
