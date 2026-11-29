# X35 tables, judged by claude-opus-5-5-medium

Judged runs: fable-medium-1 security 9, opus-high-1 security 9, today-1 code 9, today-1 security 9, today-2 code 9, today-2 security 9

## Scorecard of the security reviewer alone, judged by claude-opus-5-5-medium

Recall counts reference entries as k of n over the nine pull requests. Valid share is a match or a valid new finding, over the findings that aren't a duplicate within their run. False must-fix is a `must-fix` finding the judge calls not valid. Pool found is a match to a valid new finding of an earlier run.

| Label | Findings | Recall | security | correctness | test | docs | must-fix | fold | Valid share | Not valid | False must-fix | New valid | Pool found | Dups | Rated higher | Rated lower | $ | Minutes | Output tokens | Cache reads | Judge $ |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| today-1 (9 runs) | 52 | 34 of 57 | 19 of 33 | 6 of 10 | 5 of 7 | 4 of 7 | 11 of 13 | 22 of 42 | 39 of 52 | 13 | 1 | 5 | 0 | 0 | 4 | 8 | 50.42 | 106.7 | 474,009 | 33.1 M | 1.66 |
| today-2 (9 runs) | 51 | 40 of 57 | 25 of 33 | 5 of 10 | 6 of 7 | 4 of 7 | 12 of 13 | 27 of 42 | 43 of 51 | 8 | 0 | 0 | 3 | 0 | 3 | 6 | 51.89 | 97.2 | 487,317 | 34.8 M | 1.39 |
| opus-high-1 (9 runs) | 37 | 26 of 57 | 15 of 33 | 4 of 10 | 3 of 7 | 4 of 7 | 8 of 13 | 17 of 42 | 32 of 35 | 3 | 0 | 1 | 5 | 2 | 6 | 13 | 15.86 | 58.2 | 265,887 | 19.1 M | 1.41 |
| fable-medium-1 (9 runs) | 34 | 24 of 57 | 16 of 33 | 4 of 10 | 2 of 7 | 2 of 7 | 10 of 13 | 13 of 42 | 30 of 34 | 4 | 0 | 2 | 4 | 0 | 4 | 7 | 22.44 | 46.0 | 197,382 | 9.5 M | 1.41 |

### Rating differences, by direction and original reviewer

A replay finding that matches a reference entry is compared with each original reviewer's rating of that entry. A difference is a difference in either direction, not an error of either side.

- today-1: higher 4, lower 8. None where security said drop 1, drop where code said fold 1, fold where code said must-fix 6, fold where security said must-fix 1, higher than original code 2, higher than original security 2, lower than original code 7, lower than original security 1, must-fix where code said fold 2, must-fix where security said fold 2, no rating 1.
- today-2: higher 3, lower 6. drop where code said fold 1, drop where security said fold 1, fold where code said must-fix 4, higher than original code 1, higher than original security 2, lower than original code 5, lower than original security 1, must-fix where code said fold 1, must-fix where security said fold 2.
- opus-high-1: higher 6, lower 13. None where code said fold 1, drop where code said fold 4, drop where security said fold 3, fold where code said must-fix 5, fold where security said must-fix 1, higher than original code 2, higher than original security 4, lower than original code 9, lower than original security 4, must-fix where code said fold 2, must-fix where security said fold 4, no rating 1.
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
| PR722 | 4 | 3 found, 7 findings, $5.68, 16.7 min | 3 found, 6 findings, $6.15, 11.3 min | 2 found, 3 findings, $1.61, 5.3 min | 2 found, 3 findings, $2.25, 5.4 min |
| PR734 | 1 | 1 found, 3 findings, $2.53, 5.9 min | 1 found, 3 findings, $2.62, 5.5 min | 1 found, 1 findings, $0.61, 2.5 min | 1 found, 1 findings, $0.79, 2.0 min |
| PR740 | 7 | 4 found, 6 findings, $5.01, 9.8 min | 5 found, 6 findings, $5.64, 11.3 min | 3 found, 5 findings, $2.42, 8.8 min | 3 found, 4 findings, $2.82, 5.7 min |
| PR746 | 6 | 5 found, 5 findings, $5.44, 11.9 min | 5 found, 6 findings, $5.48, 11.6 min | 3 found, 4 findings, $1.56, 6.3 min | 2 found, 3 findings, $1.99, 4.2 min |
| PR798 | 4 | 3 found, 4 findings, $3.96, 9.2 min | 3 found, 3 findings, $4.47, 8.6 min | 1 found, 2 findings, $0.77, 4.3 min | 2 found, 2 findings, $1.25, 1.9 min |
| PR799 | 8 | 5 found, 6 findings, $5.64, 10.8 min | 7 found, 7 findings, $4.86, 9.4 min | 4 found, 5 findings, $1.63, 6.2 min | 5 found, 6 findings, $3.21, 6.9 min |
| PR804 | 11 | 5 found, 7 findings, $9.63, 13.6 min | 6 found, 7 findings, $10.01, 13.9 min | 3 found, 5 findings, $3.17, 8.1 min | 4 found, 6 findings, $5.03, 9.8 min |
| PR808 | 5 | 5 found, 5 findings, $6.08, 11.7 min | 5 found, 5 findings, $6.21, 12.3 min | 5 found, 5 findings, $1.55, 5.9 min | 3 found, 4 findings, $2.25, 3.9 min |
| PR812 | 11 | 3 found, 9 findings, $6.44, 17.1 min | 5 found, 8 findings, $6.44, 13.3 min | 4 found, 7 findings, $2.55, 10.8 min | 2 found, 5 findings, $2.85, 6.2 min |

## What each setup writes: findings by verdict

| Label | Findings | Match a reference entry | Match the pool | New, valid | New, not valid | Duplicate |
|---|---|---|---|---|---|---|
| today-1 | 52 | 34 | 0 | 5 | 13 | 0 |
| today-2 | 51 | 40 | 3 | 0 | 8 | 0 |
| opus-high-1 | 37 | 26 | 5 | 1 | 3 | 2 |
| fable-medium-1 | 34 | 24 | 4 | 2 | 4 | 0 |

## Noise floor: today-1 against today-2 over all nine pull requests

The method of `analysis.py` in X34-review-replay: for an entry found with chance p, two runs disagree on it with chance 2p(1-p), which is also the variance of the difference of the two totals. So D, the count of entries one run found and the other didn't, estimates the variance of the difference between two setups' totals when nothing differs. Now that both runs cover all nine pull requests, D is counted over the same entries the totals are, so no scaling is needed.

- One run against one run: cutoff 2 sqrt(D).
- One run of a candidate against the mean of today's two runs: the candidate's total has variance D/2 and the mean of two runs D/4, so the cutoff is 2 sqrt(3D/4). This assumes the candidate varies as much as today's setup.
- Means of two runs each: 2 sqrt(D/2).
- Seen 80% of the time: the same with 2.84 in place of 2.

The range comes from the exact 95% range of D as a count of n entries.

| Reviewer | D | Entries | Cutoff, one against one | Range | One against the mean of two | Range | Two against two | Seen 80% of the time, one against one | One against the mean of two |
|---|---|---|---|---|---|---|---|---|---|
| security alone | 8 | 57 | 5.7 | 3.8 to 7.7 | 4.9 | 3.3 to 6.6 | 4.0 | 8.0 | 7.0 |
| code alone | 12 | 57 | 6.9 | 5.1 to 8.8 | 6.0 | 4.4 to 7.6 | 4.9 | 9.8 | 8.5 |
| both together | 7 | 58 | 5.3 | 3.4 to 7.4 | 4.6 | 2.9 to 6.4 | 3.7 | 7.5 | 6.5 |

### Where the runs disagree, per pull request

| PR | security alone | code alone | both together |
|---|---|---|---|
| PR722 | 3 / 3, 0 one-sided of 4 | 2 / 1, 1 one-sided of 4 | 3 / 3, 0 one-sided of 4 |
| PR734 | 1 / 1, 0 one-sided of 1 | 0 / 0, 0 one-sided of 1 | 1 / 1, 0 one-sided of 2 |
| PR740 | 4 / 5, 1 one-sided of 7 | 2 / 2, 0 one-sided of 7 | 4 / 5, 1 one-sided of 7 |
| PR746 | 5 / 5, 0 one-sided of 6 | 4 / 3, 1 one-sided of 6 | 6 / 6, 0 one-sided of 6 |
| PR798 | 3 / 3, 0 one-sided of 4 | 2 / 2, 2 one-sided of 4 | 4 / 4, 0 one-sided of 4 |
| PR799 | 5 / 7, 2 one-sided of 8 | 3 / 4, 1 one-sided of 8 | 6 / 7, 1 one-sided of 8 |
| PR804 | 5 / 6, 1 one-sided of 11 | 4 / 3, 3 one-sided of 11 | 7 / 7, 2 one-sided of 11 |
| PR808 | 5 / 5, 0 one-sided of 5 | 4 / 3, 1 one-sided of 5 | 5 / 5, 0 one-sided of 5 |
| PR812 | 3 / 5, 4 one-sided of 11 | 4 / 3, 3 one-sided of 11 | 5 / 6, 3 one-sided of 11 |

### Per group, security alone

| Group | D | Entries | Cutoff, one against one |
|---|---|---|---|
| security | 6 | 33 | 4.9 |
| correctness | 1 | 10 | 2.0 |
| test | 1 | 7 | 2.0 |
| docs | 0 | 7 | 0.0 |
| must-fix | 3 | 13 | 3.5 |
| fold | 5 | 42 | 4.5 |

## Each security setup against today's two runs

Totals of reference entries found, and the difference from each of today's runs and from their mean.

| Label | Found | Minus today-1 | Minus today-2 | Minus today's mean |
|---|---|---|---|---|
| today-1 | 34 of 57 | +0 | -6 | -3.0 |
| today-2 | 40 of 57 | +6 | +0 | +3.0 |
| opus-high-1 | 26 of 57 | -8 | -14 | -11.0 |
| fable-medium-1 | 24 of 57 | -10 | -16 | -13.0 |

### Per group, security alone

| Group | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|
| security | 19 of 33 | 25 of 33 | 15 of 33 | 16 of 33 |
| correctness | 6 of 10 | 5 of 10 | 4 of 10 | 4 of 10 |
| test | 5 of 7 | 6 of 7 | 3 of 7 | 2 of 7 |
| docs | 4 of 7 | 4 of 7 | 4 of 7 | 2 of 7 |
| must-fix | 11 of 13 | 12 of 13 | 8 of 13 | 10 of 13 |
| fold | 22 of 42 | 27 of 42 | 17 of 42 | 13 of 42 |

## The view a campaign gets: each security setup with today's code reviewer

The union per pull request of one code run and one security run, against the union of both reviewers' keys (58 entries). Today's code reviewer ran twice, so each security setup gets two pairings.

| Security run | With code today-1 | With code today-2 | must-fix, with code today-1 | with code today-2 |
|---|---|---|---|---|
| today-1 | 41 of 58 | 38 of 58 | 11 of 13 | 11 of 13 |
| today-2 | 45 of 58 | 44 of 58 | 12 of 13 | 13 of 13 |
| opus-high-1 | 35 of 58 | 34 of 58 | 8 of 13 | 10 of 13 |
| fable-medium-1 | 35 of 58 | 33 of 58 | 10 of 13 | 11 of 13 |

Today's code reviewer alone: 25 of 57 (today-1) and 21 of 57 (today-2).

## Recall by where a reference entry came from

The original reviewer that reported the entry in the campaign: the security reviewer alone (Fable 5.2 at high), the code reviewer alone, both, or neither (found later, by an issue or CI). Deferred findings count for the reviewer that wrote them.

| Origin | Entries | today-1 | today-2 | opus-high-1 | fable-medium-1 |
|---|---|---|---|---|---|
| security | 23 | 13 | 17 | 8 | 9 |
| both | 17 | 17 | 17 | 15 | 13 |
| code | 16 | 4 | 6 | 3 | 2 |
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
| security | 3 | 1 | 3 | 0 | 1 |
| both | 9 | 9 | 9 | 8 | 9 |
| code | 1 | 1 | 0 | 0 | 0 |
| later | 0 | 0 | 0 | 0 | 0 |

## opus-high-1: misses and finds against today's setup

Found by today's security reviewer in at least one run, missed by this setup. The columns say which of today's runs found it.

| PR | Entry | Class | Rating | Origin | today-1, today-2 | Location |
|---|---|---|---|---|---|---|
| PR722 | PR722 security r1 F1 (deferred) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/sender.go:107`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/sender.go#L107) |
| PR740 | PR740 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:283`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L283) |
| PR740 | PR740 security r1 F3 (fold) | security | fold | security | no, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:198`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L198) |
| PR740 | PR740 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:320`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/netdproc/process.go#L320) |
| PR746 | PR746 code r1 F5 (fold) | security | fold | code | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:115`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L115) |
| PR746 | PR746 security r1 F1 (must-fix) | security | must-fix | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261) |
| PR798 | PR798 security r1 F2 (fold) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/within.go:25`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/within.go#L25) |
| PR798 | PR798 security r1 F3 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/late_test.go:21`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/handoff/late_test.go#L21) |
| PR799 | PR799 code r1 F1 (must-fix) | security | must-fix | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/margin.go:47`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L47) |
| PR799 | PR799 code r1 F4 (fold) | test | fold | code | no, yes | [`packages/wraithbox-go/internal/hostd/audit/writer.go:224`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/audit/writer.go#L224) |
| PR799 | PR799 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/hostd/events/margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57) |
| PR804 | PR804 security r1 F6 (fold) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:242`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L242) |
| PR804 | PR804 security r1 F3 (deferred) | correctness | fold | security | yes, yes | [`internal/proxyd/handoff/stream.go:151`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/stream.go#L151) |
| PR804 | PR804 security r1 F4 (deferred) | security | fold | security | yes, yes | [`internal/hostd/egress/proxyd.go:307, :321, handoff.go:160, vmend.go:113`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/proxyd.go#L307) |
| PR812 | PR812 code r1 F2 (must-fix) | correctness | must-fix | code | yes, no | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L218) |
| PR812 | PR812 code r1 F3 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:75`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L75) |
| PR812 | PR812 code r1 F5 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | PR812 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |

Found by this setup, missed by both of today's security runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR740 | PR740 code r1 F2 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR812 | PR812 security r1 F3 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | PR812 security r1 F4 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |

Missed by this setup and by both of today's runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR722 | PR722 security r1 F5 (fold) | test | fold | security | [`packages/wraithbox-go/internal/netd/stack/stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR740 | PR740 issue #780 (local mise run ci, 2026-11-28) | correctness | None | later | [`packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR746 | PR746 code r1 F4 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:84`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L84) |
| PR798 | PR798 code r1 F2 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/netd/dns/resolver.go:98`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/dns/resolver.go#L98) |
| PR799 | PR799 code r1 F2 (deferred) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/margin.go:67-70`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | PR804 code r1 F2 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/hostlink/control.go:267`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/hostlink/control.go#L267) |
| PR804 | PR804 code r1 F3 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | PR804 code r1 F4 (fold) | security | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/socket.go:550`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/socket.go#L550) |
| PR804 | PR804 code r1 F5 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | PR804 security r1 F8 (deferred) | correctness | fold | security | [`internal/hostd/netdproc/process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | PR812 code r1 F6 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:101`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L101) |
| PR812 | PR812 security r1 F2 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | PR812 security r1 F6 (deferred) | security | fold | security | [`http1/send.go:237-244`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/http1/send.go#L237) |

## fable-medium-1: misses and finds against today's setup

Found by today's security reviewer in at least one run, missed by this setup. The columns say which of today's runs found it.

| PR | Entry | Class | Rating | Origin | today-1, today-2 | Location |
|---|---|---|---|---|---|---|
| PR722 | PR722 security r1 F1 (deferred) | security | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/sender.go:107`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/sender.go#L107) |
| PR740 | PR740 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/hostd/events/events.go:283`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L283) |
| PR740 | PR740 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:320`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/netdproc/process.go#L320) |
| PR746 | PR746 code r1 F2 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:236`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L236) |
| PR746 | PR746 code r1 F5 (fold) | security | fold | code | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:115`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L115) |
| PR746 | PR746 security r1 F1 (must-fix) | security | must-fix | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/stream.go:261`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L261) |
| PR798 | PR798 security r1 F3 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/netd/handoff/late_test.go:21`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/handoff/late_test.go#L21) |
| PR799 | PR799 code r1 F4 (fold) | test | fold | code | no, yes | [`packages/wraithbox-go/internal/hostd/audit/writer.go:224`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/audit/writer.go#L224) |
| PR799 | PR799 security r1 F5 (fold) | docs | fold | security | yes, yes | [`docs/threats/T00-index.md:222`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/docs/threats/T00-index.md#L222) |
| PR804 | PR804 security r1 F5 (fold) | test | fold | security | yes, yes | [`packages/wraithbox-go/internal/hostd/netdproc/process.go:290`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L290) |
| PR804 | PR804 security r1 F3 (deferred) | correctness | fold | security | yes, yes | [`internal/proxyd/handoff/stream.go:151`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/stream.go#L151) |
| PR808 | PR808 code r1 F3 (fold) | docs | fold | both | yes, yes | [`packages/wraithbox-go/internal/proxyd/handoff/writebound.go:52`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/handoff/writebound.go#L52) |
| PR808 | PR808 code r1 F4 (fold) | security | fold | both | yes, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:48`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L48) |
| PR812 | PR812 code r1 F2 (must-fix) | correctness | must-fix | code | yes, no | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:218`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L218) |
| PR812 | PR812 code r1 F3 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:75`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L75) |
| PR812 | PR812 code r1 F5 (fold) | security | fold | code | no, yes | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | PR812 security r1 F1 (must-fix) | security | must-fix | security | no, yes | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |

Found by this setup, missed by both of today's security runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|

Missed by this setup and by both of today's runs:

| PR | Entry | Class | Rating | Origin | Location |
|---|---|---|---|---|---|
| PR722 | PR722 security r1 F5 (fold) | test | fold | security | [`packages/wraithbox-go/internal/netd/stack/stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR740 | PR740 code r1 F2 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR740 | PR740 issue #780 (local mise run ci, 2026-11-28) | correctness | None | later | [`packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR746 | PR746 code r1 F4 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:84`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L84) |
| PR798 | PR798 code r1 F2 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/netd/dns/resolver.go:98`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/dns/resolver.go#L98) |
| PR799 | PR799 code r1 F2 (deferred) | security | fold | code | [`packages/wraithbox-go/internal/hostd/events/margin.go:67-70`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | PR804 code r1 F2 (fold) | correctness | fold | code | [`packages/wraithbox-go/internal/netd/hostlink/control.go:267`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/hostlink/control.go#L267) |
| PR804 | PR804 code r1 F3 (fold) | security | fold | code | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | PR804 code r1 F4 (fold) | security | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/socket.go:550`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/socket.go#L550) |
| PR804 | PR804 code r1 F5 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/handoff/handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | PR804 security r1 F8 (deferred) | correctness | fold | security | [`internal/hostd/netdproc/process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | PR812 code r1 F6 (fold) | docs | fold | code | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:101`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L101) |
| PR812 | PR812 security r1 F2 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | PR812 security r1 F3 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | PR812 security r1 F4 (fold) | security | fold | security | [`packages/wraithbox-go/internal/proxyd/http1/send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |
| PR812 | PR812 security r1 F6 (deferred) | security | fold | security | [`http1/send.go:237-244`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/http1/send.go#L237) |

## New findings, by verdict

Every finding of a security run that matches no reference entry: a valid new finding (`new-valid`), a match to an earlier run's valid new finding (`pool`), not valid (`new-invalid`), or a duplicate. Each is named by its run label, pull request and finding number, with the judge's class and confidence and the reviewer's rating.

| Label | PR | Finding | Verdict | Judge class | Confidence | Rating | Severity | Location |
|---|---|---|---|---|---|---|---|---|
| today-1 | PR722 | F1 | new-invalid | design | medium | must-fix | low | [`packages/wraithbox-go/internal/netd/handoff/socket.go:80`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/socket.go#L80) |
| today-1 | PR722 | F3 | new-invalid | design | medium | fold | low | [`packages/wraithbox-go/internal/netd/hostlink/control.go:225`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/hostlink/control.go#L225) |
| today-1 | PR722 | F6 | new-invalid | audit | high | drop | low | [`packages/wraithbox-go/internal/netd/dhcp/serve.go:99`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/dhcp/serve.go#L99) |
| today-1 | PR722 | F7 | new-invalid | rule | high | fold | medium | `.mise.toml:40` |
| today-1 | PR734 | F2 | new-invalid | sec-control | high | fold | low | `.mise.toml:40` |
| today-1 | PR734 | F3 | new-invalid | sec-control | high | fold | low | [`packages/wraithbox-doc/bun.lock:488`](https://github.com/wraithbox/wraithbox/blob/40019502af4120f6a593673a2a5c1abdcabbf59e/packages/wraithbox-doc/bun.lock#L488) |
| today-1 | PR740 | F5 | new-valid | spec-drift | low | drop | low | [`docs/spec/S09-policy-credentials-audit/S09-11-audit.md:90`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/docs/spec/S09-policy-credentials-audit/S09-11-audit.md#L90) |
| today-1 | PR740 | F6 | new-invalid | rule | high | fold | medium | [`packages/wraithbox-doc/bun.lock and packages/wraithbox-go/go.mod:3`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-doc/bun.lock) |
| today-1 | PR798 | F4 | new-invalid | design | medium | drop | low | [`packages/wraithbox-go/internal/netd/within.go:28`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/within.go#L28) |
| today-1 | PR799 | F5 | new-invalid | spec-drift | medium | drop | low | [`packages/wraithbox-go/internal/hostd/events/margin.go:120`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L120) |
| today-1 | PR804 | F3 | new-valid | fail-closed | medium | fold | low | [`internal/hostd/egress/sockets.go:350`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L350) |
| today-1 | PR804 | F7 | new-valid | correctness | low | drop | low | [`internal/hostd/egress/sockets.go:158`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L158) |
| today-1 | PR812 | F2 | new-invalid | audit | medium | fold | medium | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:178`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L178) |
| today-1 | PR812 | F3 | new-valid | fail-closed | low | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:108`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L108) |
| today-1 | PR812 | F6 | new-valid | test-gap | medium | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:47`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go#L47) |
| today-1 | PR812 | F7 | new-invalid | design | medium | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/send.go:237`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L237) |
| today-1 | PR812 | F8 | new-invalid | design | high | drop | low | [`docs/spec/S07-egress-gateway/S07-15-non-http-streams.md:143`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/docs/spec/S07-egress-gateway/S07-15-non-http-streams.md#L143) |
| today-1 | PR812 | F9 | new-invalid | audit | high | drop | low | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:102`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L102) |
| today-2 | PR722 | F3 | pool | test-gap | high | fold | low | [`packages/wraithbox-go/internal/netd/stack/stack.go:403`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L403) |
| today-2 | PR722 | F5 | new-invalid | fail-closed | medium | drop | low | [`packages/wraithbox-go/internal/netd/handoff/socket.go:81`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/socket.go#L81) |
| today-2 | PR722 | F6 | new-invalid | evidence | high | drop | low | [`packages/wraithbox-doc/bun.lock`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-doc/bun.lock) |
| today-2 | PR734 | F5 | new-invalid | rule | high | fold | medium | [`packages/wraithbox-go/go.mod:3`, `.mise.toml:40`](https://github.com/wraithbox/wraithbox/blob/40019502af4120f6a593673a2a5c1abdcabbf59e/packages/wraithbox-go/go.mod#L3) |
| today-2 | PR734 | F6 | new-invalid | rule | high | fold | low | [`packages/wraithbox-doc/package.json:24`](https://github.com/wraithbox/wraithbox/blob/40019502af4120f6a593673a2a5c1abdcabbf59e/packages/wraithbox-doc/package.json#L24) |
| today-2 | PR740 | F6 | new-invalid | rule | high | fold | low | [`packages/wraithbox-doc/bun.lock and .mise.toml:40 (not in this diff)`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-doc/bun.lock) |
| today-2 | PR746 | F5 | new-invalid | rule | high | fold | low | [`packages/wraithbox-doc/bun.lock:488` and the Go toolchain pin`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-doc/bun.lock#L488) |
| today-2 | PR804 | F3 | pool | fail-closed | medium | fold | low | [`internal/hostd/egress/sockets.go:349`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L349) |
| today-2 | PR812 | F6 | pool | test-gap | medium | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:36`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go#L36) |
| today-2 | PR812 | F7 | new-invalid | design | high | drop | low | [`packages/wraithbox-go/internal/proxyd/http1/send.go:121`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L121) |
| today-2 | PR812 | F8 | new-invalid | correctness | low | drop | low | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:81`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L81) |
| opus-high-1 | PR722 | F3 | new-invalid | evidence | high | drop | medium | `.mise.toml:40, packages/wraithbox-doc/bun.lock` |
| opus-high-1 | PR740 | F3 | pool | audit | medium | fold | None | `medium (latent)` |
| opus-high-1 | PR740 | F4 | pool | audit | medium | drop | low | [`internal/hostd/events/events.go:266`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L266) |
| opus-high-1 | PR746 | F2 | duplicate | audit | medium | fold | low | [`packages/wraithbox-go/internal/netd/handoff/stream.go:269`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L269) |
| opus-high-1 | PR798 | F2 | new-invalid | design | medium | drop | low | [`packages/wraithbox-go/internal/netd/within.go:28`](https://github.com/wraithbox/wraithbox/blob/12dc7251d0278886e560cdd8b78b6ec359f5cb49/packages/wraithbox-go/internal/netd/within.go#L28) |
| opus-high-1 | PR799 | F5 | pool | concurrency | medium | drop | low | [`internal/hostd/events/events.go:307-312`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/events.go#L307) |
| opus-high-1 | PR804 | F3 | pool | fail-closed | medium | fold | low | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:349` (via `vmend.go:39`, `proxyd.go:477`)`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L349) |
| opus-high-1 | PR804 | F5 | new-invalid | audit | medium | drop | low | [`packages/wraithbox-go/internal/hostd/egress/proxyd.go:306`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/proxyd.go#L306) |
| opus-high-1 | PR812 | F1 | duplicate | guest-input | medium | must-fix | medium | [`packages/wraithbox-go/internal/proxyd/http1/send.go:135`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L135) |
| opus-high-1 | PR812 | F2 | new-valid | sec-control | medium | None | medium | `fold (the cheap part) plus an issue for a maintainer decision` |
| opus-high-1 | PR812 | F5 | pool | test-gap | medium | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:36` and `http1_test.go`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go#L36) |
| fable-medium-1 | PR722 | F3 | new-invalid | design | medium | drop | low | [`packages/wraithbox-go/internal/netd/handoff/socket.go:81`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/socket.go#L81) |
| fable-medium-1 | PR740 | F3 | pool | fail-closed | high | fold | low | [`packages/wraithbox-go/internal/hostd/events/events.go:64`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L64) |
| fable-medium-1 | PR746 | F3 | pool | audit | medium | drop | low | [`packages/wraithbox-go/internal/netd/handoff/stream.go:113`](https://github.com/wraithbox/wraithbox/blob/f51e347453039c93e5a7e4e87d47ae4081f8f6a8/packages/wraithbox-go/internal/netd/handoff/stream.go#L113) |
| fable-medium-1 | PR799 | F6 | new-invalid | fail-closed | medium | drop | low | [`packages/wraithbox-go/internal/hostd/audit/writer.go:229`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/audit/writer.go#L229) |
| fable-medium-1 | PR804 | F3 | pool | fail-closed | medium | fold | low | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:350`** (also `handoff.go:101`, `vmend.go:70`)`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L350) |
| fable-medium-1 | PR804 | F4 | new-valid | concurrency | medium | fold | low | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:307`** (called at `handoff.go:127`)`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L307) |
| fable-medium-1 | PR808 | F3 | pool | concurrency | medium | drop | low | [`packages/wraithbox-go/internal/proxyd/handoff/writebound.go:62`](https://github.com/wraithbox/wraithbox/blob/5de127355d1d9092426ce4974d06d06166aaef3b/packages/wraithbox-go/internal/proxyd/handoff/writebound.go#L62) |
| fable-medium-1 | PR812 | F3 | new-invalid | sec-control | low | drop | low | [`packages/wraithbox-go/internal/proxyd/http1/send.go:73`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L73) |
| fable-medium-1 | PR812 | F4 | new-invalid | audit | medium | drop | low | [`packages/wraithbox-go/internal/proxyd/http1/answer.go:109`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/answer.go#L109) |
| fable-medium-1 | PR812 | F5 | new-valid | test-gap | medium | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/http1_test.go:248`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1_test.go#L248) |
