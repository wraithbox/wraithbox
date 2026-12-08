# R00 - Research notes

**Purpose:** Background research that informs the design without
deciding it: surveys of prior art, measurements, and reading notes.

Where a spike (X00-index) answers a yes/no question with a prototype,
and a spec (S00-index) decides, a research note reports what is out
there and what it tells us. Each note is
`docs/research/R<NN>-<slug>.md`. Run `mise run doc:index` to list a
new one here.

| ID | Description | Status |
|----|-------------|--------|
| R01-defenseclaw | DefenseClaw | Read 2026-10-14. V1 never shipped, so no re-review (I240 is still open in post-V1) |
| R02-builder-effort | Builder effort trial | Measured 2026-10-22 over 32 pull requests of V1-M2. Decided 2026-10-22: builders and code reviewers at medium |
| R03-fix-rounds-compaction | Fix rounds and compaction | Measured 2026-10-22 over 42 fix rounds of V1-M2. PR389 applies the recommendations in commit 28ab7e2, and merging it accepts them. Follow-up 2026-10-22: I392 turned compaction on, with builders at 200k, and was closed on 2026-10-26 after the check that followed the merge |
| R04-matchlock | Matchlock | Read 2026-10-23, no follow-up issues |
| R05-iron-proxy | iron-proxy | Read 2026-10-23. V1 never shipped, so no re-review |
| R06-nono | nono | Read 2026-10-25. V1 never shipped, so no re-review (I240 is still open in post-V1) |
| R07-egzo | egzo | Read 2026-10-25. V1 never shipped, so no re-review (I240 is still open in post-V1) |
| R08-markdown-wrapping | Markdown line wrapping | Measured 2026-11-01 over 238 Markdown and MDX files at `10b7ab59`, recommends dprint at 72 for `.md` after two parser fixes and a decision on the S01-spec-based-development size limits |
| R09-v1-progress-and-quality | V1 progress, effort and quality | Measured 2026-11-02 over 2026-10-03 to 2026-11-01 at `6138336c`. V1 is about 28% implemented, the median forecast is January 2027 at the current attention, and quality is good to spec and unmeasured in use. Superseded: R13-backlog-convergence forecast mid-September 2027 at the rates of 2026-12-07, and development stopped on 2026-12-08 (R14-retrospective) |
| R10-campaign-efficiency | Campaign efficiency | Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 35 pull requests). A pull request costs about 8.80 dollars plus 5.25 per 1,000 code lines, and I792's larger pull requests explain its higher cost per pull request. Recommends five harness changes, ranked by wave minutes and lost waves saved, then dollars, then risk, and keeps the `comp:` rule. |
| R11-review-overlap | Overlap of the code and security reviews | Measured 2026-11-29 over 34 pull requests and 93 reviews of I604, I622, I720 and I792 (2026-11-08 to 2026-11-29). 54 duplicate pairs, 13 of 25 `must-fix` defects found by both reviewers, 7 by code only and 5 by security only. Recommends review lanes and a synthesis step, to be measured on a replay set and seeded defects first. X34-review-replay built the twelve seeded trees, but no review ever ran on them before development stopped on 2026-12-08 |
| R12-model-fit-by-role | Model fit by agent role | Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 34 pull requests), and recommends tests without deciding. The tests ran as X34-review-replay to X37-sonnet-builder, and the decisions of 2026-11-29 (I824 to I826) left every model unchanged |
| R13-backlog-convergence | Backlog convergence | Measured 2026-12-07 over 643 issues, 437 pull requests, and campaigns I604 to I1018, at `191b826d`. Each closed work issue brings about 0.84 new ones, so V1's open work takes about 40 weeks at today's rates. Recommends one intake test for follow-ups, a written zero-defects rule, a severity floor for filing, converging reviews, a one-off prune, and a capped hardening harvest, for 7 to 13 weeks. Development stopped on 2026-12-08 before the recommendations were decided or applied (B1080-backlog-convergence, R14-retrospective). |
| R14-retrospective | Retrospective | Measured 2026-12-08 at `69df1e3f`, the day development stopped. 2 of 10 V1 milestones closed, about 103,000 lines of production Go and 116,000 lines of tests, about $6,500 of tokens at list price. Recommends, for a next project, a thin end-to-end path first, a bar for follow-ups, and machine-readable status. |
