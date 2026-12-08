# W00 - Campaign reports

**Purpose:** One page per campaign, numbered after its campaign issue:
what the campaign put on its train, what it spent, and what waits for
the maintainer.

A campaign runs waves unattended within a budget and merges into a
train branch, and the maintainer reviews the train as a whole
(`docs/agents/campaigns.md`). `scripts/campaign.mjs` renders each
report, and it reaches `main` and this site when its train merges.

- A report takes the number of its campaign issue: `W700` belongs to `I700`,
  and its train is `train/700`.
- `Running` reports are on a train that hasn't merged. A report on
  `main` says what ended its campaign.

| ID | Description | Status |
|----|-------------|--------|
| W604-network-floor-mac | Campaign 604: network floor, lane mac | Ended 2026-11-08 |
| W622-network-floor-mac | Campaign 622: network floor, lane mac | Ended 2026-11-09: wave 1 merged nothing into the train itself: its headless session exited while the wave lead waited on its own check watches (I631) |
| W720-network-floor-mac | Campaign 720: network floor, lane mac | Ended 2026-11-10: The maintainer ended the campaign after wave 4, with the budget left: 7.8 of 12 hours and 119 of 240 dollars |
| W792-network-floor-mac | Campaign 792: network floor, lane mac | Ended 2026-11-29: The train's CI failed after wave 4 (I815, `TestC11StoppedUnexpectedly` on Windows), so the campaign ended after wave 5, at 7.7 of 12 hours and 254 of 300 dollars |
| W849-network-floor-mac-2 | Campaign 849: network floor, lane mac, second run | Ended 2026-11-29: The maintainer ended the campaign after wave 3 and I869, which the manager session built outside the waves |
| W954-network-floor-mac-3 | Campaign 954: network floor, lane mac, third run | Ended 2026-12-02: All eight picked bugs merged into the train after wave 4, as the maintainer asked |
| W991-network-floor-mac-4 | Campaign 991: network floor, lane mac, fourth run | Ended 2026-12-03: The hours limit, 8.1 of 8 hours, after wave 4 |
| W1018-claude-end-to-end-mac | Campaign 1018: claude end to end, lane mac | Ended 2026-12-03: Train CI failed after wave 3: S06-09-session-lifecycle is over the 300-line limit (I1036). The train merged into `main` on 2026-12-06 |
| W1061-claude-end-to-end-mac-2 | Campaign 1061: claude end to end, lane mac, 2 | Ended 2026-12-07: Train CI failed after wave 3: TestHangupWait/interactive failed on Linux in code the train doesn't change, with no flaky issue to match (I1076). The train merged into `main` on 2026-12-07 |
