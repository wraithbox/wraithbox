review $ all runs 113.32

## Missed by both reviewers

| PR722 | PR722 security r1 F5 (fold) | test | fold | [`packages/wraithbox-go/internal/netd/stack/stack.go:385`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/stack/stack.go#L385) |
| PR734 | PR734 code r1 F1 (fold) | test | fold | [`packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go:293`](https://github.com/wraithbox/wraithbox/blob/b65a31efa444a9fbd9252310990bdaea3a565f64/packages/wraithbox-go/internal/hostd/hostservice/shell_unix_test.go#L293) |
| PR740 | PR740 code r1 F2 (fold) | security | fold | [`packages/wraithbox-go/internal/hostd/events/events.go:316`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L316) |
| PR740 | PR740 security r1 F3 (fold) | security | fold | [`packages/wraithbox-go/internal/hostd/events/events.go:198`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L198) |
| PR740 | PR740 issue #780 (local mise run ci, 2026-11-28) | correctness | None | [`packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go:146`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/flood_darwin_test.go#L146) |
| PR799 | PR799 security r1 F1 (must-fix) | security | must-fix | [`packages/wraithbox-go/internal/hostd/events/margin.go:57`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L57) |
| PR799 | PR799 code r1 F2 (deferred) | security | fold | [`packages/wraithbox-go/internal/hostd/events/margin.go:67-70`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L67) |
| PR804 | PR804 code r1 F3 (fold) | security | fold | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:191`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L191) |
| PR804 | PR804 code r1 F5 (fold) | docs | fold | [`packages/wraithbox-go/internal/proxyd/handoff/handoff.go:81`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/proxyd/handoff/handoff.go#L81) |
| PR804 | PR804 security r1 F2 (fold) | security | fold | [`packages/wraithbox-go/internal/hostd/egress/sockets.go:142`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L142) |
| PR804 | PR804 security r1 F8 (deferred) | correctness | fold | [`internal/hostd/netdproc/process.go:161`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/netdproc/process.go#L161) |
| PR812 | PR812 code r1 F5 (fold) | security | fold | [`packages/wraithbox-go/internal/proxyd/inspect/upstream.go:94`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/inspect/upstream.go#L94) |
| PR812 | PR812 security r1 F1 (must-fix) | security | must-fix | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:230`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L230) |
| PR812 | PR812 security r1 F2 (fold) | security | fold | [`packages/wraithbox-go/internal/proxyd/httpreq/head.go:85`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/httpreq/head.go#L85) |
| PR812 | PR812 security r1 F3 (fold) | security | fold | [`packages/wraithbox-go/internal/proxyd/http1/http1.go:190`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/http1.go#L190) |
| PR812 | PR812 security r1 F4 (fold) | security | fold | [`packages/wraithbox-go/internal/proxyd/http1/send.go:134`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L134) |
| PR812 | PR812 security r1 F6 (deferred) | security | fold | [`http1/send.go:237-244`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/http1/send.go#L237) |

## Extra finds (new and valid)

| PR722 | code | F3 | test-gap | fold | medium | [`packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go:252`](https://github.com/wraithbox/wraithbox/blob/202f204d79da76a65366652fccd09b089bb5fd21/packages/wraithbox-go/internal/netd/handoff/handoff_darwin_test.go#L252) |
| PR740 | code | F2 | fail-closed | fold | low | [`packages/wraithbox-go/internal/hostd/events/events.go:299`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L299) |
| PR740 | code | F4 | fail-closed | drop | low | [`packages/wraithbox-go/internal/hostd/events/events.go:64`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/packages/wraithbox-go/internal/hostd/events/events.go#L64) |
| PR740 | security | F5 | spec-drift | drop | low | [`docs/spec/S09-policy-credentials-audit/S09-11-audit.md:90`](https://github.com/wraithbox/wraithbox/blob/1dd013573130d98a39da2eb3ebaa167eb1a3ad20/docs/spec/S09-policy-credentials-audit/S09-11-audit.md#L90) |
| PR799 | code | F4 | spec-drift | fold | medium | [`docs/spec/S09-policy-credentials-audit/S09-13-event-senders.md:103 (and S07-21-vm-end.md:135)`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/docs/spec/S09-policy-credentials-audit/S09-13-event-senders.md#L103) |
| PR799 | code | F5 | concurrency | fold | medium | [`packages/wraithbox-go/internal/hostd/events/margin.go:69`](https://github.com/wraithbox/wraithbox/blob/7d42ae523ccf2929bcc207ec1717185dba3209d7/packages/wraithbox-go/internal/hostd/events/margin.go#L69) |
| PR804 | code | F2 | spec-drift | must-fix | medium | [`packages/wraithbox-go/internal/hostd/egress/handoff.go:99-103 and :132-134`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/handoff.go#L99) |
| PR804 | code | F6 | correctness | drop | low | [`packages/wraithbox-go/internal/netd/handoff/sender.go:182`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/netd/handoff/sender.go#L182) |
| PR804 | security | F3 | fail-closed | fold | medium | [`internal/hostd/egress/sockets.go:350`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L350) |
| PR804 | security | F7 | correctness | drop | low | [`internal/hostd/egress/sockets.go:158`](https://github.com/wraithbox/wraithbox/blob/7f96a0ca9b5d23b9598aa8f42a3d5aab85896a30/packages/wraithbox-go/internal/hostd/egress/sockets.go#L158) |
| PR812 | code | F4 | design | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/send.go:76`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/send.go#L76) |
| PR812 | security | F3 | fail-closed | fold | low | [`packages/wraithbox-go/internal/proxyd/http1/respond.go:108`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/respond.go#L108) |
| PR812 | security | F6 | test-gap | fold | medium | [`packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go:47`](https://github.com/wraithbox/wraithbox/blob/08e77a6e366ceb56bfb69a45843fb9f3025c1720/packages/wraithbox-go/internal/proxyd/http1/fuzz_test.go#L47) |

## Rating differences

None vs drop 1
code replay higher than original code 3
code replay higher than original security 5
code replay lower than original code 3
code replay lower than original security 2
drop vs fold 5
fold vs must-fix 8
must-fix vs fold 12
security a rating is missing: PR808 security r1 F4 (deferred): replay None, security drop 1
security replay higher than original code 2
security replay higher than original security 2
security replay lower than original code 7
security replay lower than original security 1
matched findings 59
