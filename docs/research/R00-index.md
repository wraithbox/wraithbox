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
| R01-defenseclaw | DefenseClaw | Read 2026-10-14, re-review after V1 (I240) |
| R02-builder-effort | Builder effort trial | Measured 2026-10-22 over 32 pull requests of V1-M2. Decided 2026-10-22: builders and code reviewers at medium |
| R03-fix-rounds-compaction | Fix rounds and compaction | Measured 2026-10-22 over 42 fix rounds of V1-M2. PR389 applies the recommendations in commit 28ab7e2, and merging it accepts them. Follow-up 2026-10-22: I392 turns compaction on, with builders at 200k, and is closed after the check that follows the merge |
| R04-matchlock | Matchlock | Read 2026-10-23, no follow-up issues |
| R05-iron-proxy | iron-proxy | Read 2026-10-23, re-review after V1 (no issue yet) |
| R06-nono | nono | Read 2026-10-25, re-review after V1 (I240) |
| R07-egzo | egzo | Read 2026-10-25, re-review after V1 (I240) |
| R08-markdown-wrapping | Markdown line wrapping | Measured 2026-11-01 over 238 Markdown and MDX files at `10b7ab59`, recommends dprint at 72 for `.md` after two parser fixes and a decision on the S01-spec-based-development size limits |
| R09-v1-progress-and-quality | V1 progress, effort and quality | Measured 2026-11-02 over 2026-10-03 to 2026-11-01 at `6138336c`. V1 is about 28% implemented, the median forecast is January 2027 at the current attention, and quality is good to spec and unmeasured in use |
| R10-campaign-efficiency | Campaign efficiency | Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 35 pull requests). A pull request costs about 8.80 dollars plus 5.25 per 1,000 code lines, and I792's larger pull requests explain its higher cost per pull request. Recommends five harness changes, ranked by wave minutes and lost waves saved, then dollars, then risk, and keeps the `comp:` rule. |
| R11-review-overlap | Overlap of the code and security reviews | Measured 2026-11-29 over 34 pull requests and 93 reviews of I604, I622, I720 and I792 (2026-11-08 to 2026-11-29). 54 duplicate pairs, 13 of 25 `must-fix` defects found by both reviewers, 7 by code only and 5 by security only. Recommends review lanes and a synthesis step, to be measured on a replay set and seeded defects first. The seed recipes haven't been run yet |
| R12-model-fit-by-role | Model fit by agent role | Measured 2026-11-29 over campaigns I604, I622, I720 and I792 (178 agents, 34 pull requests). Recommends tests and doesn't decide |
| R13-backlog-convergence | Backlog convergence | Measured 2026-12-07 over 643 issues, 437 pull requests, and campaigns I604 to I1018, at `191b826d`. Each closed work issue brings about 0.84 new ones, so V1's open work takes about 40 weeks at today's rates. Recommends one intake test for follow-ups, a written zero-defects rule, a severity floor for filing, converging reviews, a one-off prune, and a capped hardening harvest, for 7 to 13 weeks. |
