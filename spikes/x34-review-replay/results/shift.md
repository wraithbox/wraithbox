# security: today-1 against today-2

| PR | Judge | today-1 found | today-2 found | only today-1 | only today-2 | pool size seen, today-1 / today-2 |
|---|---|---|---|---|---|---|
| PR734 | claude-opus-5-5-medium | 1 | 1 | 0 | 0 | 0 / 0 |
| PR734 | claude-sonnet-5-5-medium | 1 | 1 | 0 | 0 | 0 / 0 |
| PR740 | claude-opus-5-5-medium | 4 | 5 | 0 | 1 | 1 / 6 |
| PR740 | claude-sonnet-5-5-medium | 4 | 5 | 0 | 1 | 3 / 3 |
| PR799 | claude-opus-5-5-medium | 5 | 7 | 0 | 2 | 2 / 2 |
| PR799 | claude-sonnet-5-5-medium | 5 | 7 | 0 | 2 | 4 / 4 |
| PR804 | claude-opus-5-5-medium | 5 | 6 | 0 | 1 | 0 / 7 |
| PR804 | claude-sonnet-5-5-medium | 5 | 6 | 0 | 1 | 4 / 5 |
| PR812 | claude-opus-5-5-medium | 3 | 5 | 1 | 3 | 1 / 3 |
| PR812 | claude-sonnet-5-5-medium | 3 | 5 | 1 | 3 | 1 / 1 |
| all | claude-opus-5-5-medium | 18 | 24 | 1 | 7 | |
| all | claude-sonnet-5-5-medium | 18 | 24 | 1 | 7 | |

### Findings and verdicts, judged by claude-opus-5-5-medium

| Label | Findings | Reference entries found | Pool entries found | New, valid | New, invalid | Duplicate |
|---|---|---|---|---|---|---|
| today-1 | 31 | 18 | 0 | 5 | 8 | 0 |
| today-2 | 31 | 24 | 2 | 0 | 5 | 0 |

## Entries only one run found, judged by claude-opus-5-5-medium

For each, the other run's findings in the same file and how the judge called them.

- PR740, found only by today-2: PR740 security r1 F3 (fold) (security, fold). today-1 in `packages/wraithbox-go/internal/hostd/events/events.go`: F2 match PR740 code r1 F3 (deferred), F3 match PR740 code r1 F4 (fold).
- PR799, found only by today-2: PR799 code r1 F4 (fold) (test, fold). today-1 in `packages/wraithbox-go/internal/hostd/audit/writer.go`: no finding in that file.
- PR799, found only by today-2: PR799 security r1 F1 (must-fix) (security, must-fix). today-1 in `packages/wraithbox-go/internal/hostd/events/margin.go`: F1 match PR799 code r1 F1 (must-fix), F2 match PR799 security r1 F4 (fold), F3 match PR799 code r1 F3 (fold), F5 new-invalid.
- PR804, found only by today-2: PR804 security r1 F2 (fold) (security, fold). today-1 in `packages/wraithbox-go/internal/hostd/egress/sockets.go`: no finding in that file.
- PR812, found only by today-1: PR812 code r1 F2 (must-fix) (correctness, must-fix). today-2 in `packages/wraithbox-go/internal/proxyd/http1/http1.go`: F1 match PR812 security r1 F1 (must-fix).
- PR812, found only by today-2: PR812 code r1 F3 (fold) (security, fold). today-1 in `packages/wraithbox-go/internal/proxyd/http1/answer.go`: F9 new-invalid.
- PR812, found only by today-2: PR812 code r1 F5 (fold) (security, fold). today-1 in `packages/wraithbox-go/internal/proxyd/inspect/upstream.go`: no finding in that file.
- PR812, found only by today-2: PR812 security r1 F1 (must-fix) (security, must-fix). today-1 in `packages/wraithbox-go/internal/proxyd/http1/respond.go`: F1 match PR812 code r1 F4 (fold), F3 new-valid, F4 match PR812 code r1 F1 (must-fix).

## The same entries under the other judge

- PR734: only today-2 by claude-opus-5-5-medium: []. By claude-sonnet-5-5-medium: []. Only today-1 by claude-opus-5-5-medium: [], by claude-sonnet-5-5-medium: [].
- PR740: only today-2 by claude-opus-5-5-medium: ['PR740 security r1 F3 (fold)']. By claude-sonnet-5-5-medium: ['PR740 security r1 F3 (fold)']. Only today-1 by claude-opus-5-5-medium: [], by claude-sonnet-5-5-medium: [].
- PR799: only today-2 by claude-opus-5-5-medium: ['PR799 code r1 F4 (fold)', 'PR799 security r1 F1 (must-fix)']. By claude-sonnet-5-5-medium: ['PR799 code r1 F4 (fold)', 'PR799 security r1 F1 (must-fix)']. Only today-1 by claude-opus-5-5-medium: [], by claude-sonnet-5-5-medium: [].
- PR804: only today-2 by claude-opus-5-5-medium: ['PR804 security r1 F2 (fold)']. By claude-sonnet-5-5-medium: ['PR804 security r1 F2 (fold)']. Only today-1 by claude-opus-5-5-medium: [], by claude-sonnet-5-5-medium: [].
- PR812: only today-2 by claude-opus-5-5-medium: ['PR812 code r1 F3 (fold)', 'PR812 code r1 F5 (fold)', 'PR812 security r1 F1 (must-fix)']. By claude-sonnet-5-5-medium: ['PR812 code r1 F3 (fold)', 'PR812 code r1 F5 (fold)', 'PR812 security r1 F1 (must-fix)']. Only today-1 by claude-opus-5-5-medium: ['PR812 code r1 F2 (must-fix)'], by claude-sonnet-5-5-medium: ['PR812 code r1 F2 (must-fix)'].
