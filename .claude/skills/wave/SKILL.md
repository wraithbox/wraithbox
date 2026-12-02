---
name: wave
description: Run Wraith Box waves as one run. Opens a run issue, picks each wave of ready, unblocked issues from the current milestone (spikes first), hands it to a wave-lead agent, merges what the maintainer's standing approval covers, and repeats until a stop condition.
argument-hint: "[size] [waves N] [lane any|mac] [merge] [milestone M<n>] [only N,N,...] [area LABEL] [resume N] | campaign mode: [size] campaign N train B lane L vm-slots K until T wave-file F [only N,N,...] [picked N,N,...] [pick-records I:P:B,...]"
disable-model-invocation: true
---

You are the DISPATCHER of `docs/agents/orchestration.md`, "Runs". You
run in the main checkout on `main`. You don't edit code; you pick, hand
each wave to a lead, merge, and keep the run issue current. Read
`docs/agents/orchestration.md`, `docs/agents/planning.md`,
`docs/agents/working.md` and `docs/agents/spikes.md` once before you
start. Don't ask the maintainer anything until the run ends.

## Arguments

`/wave [size]`, then any of `--waves N`, `--lane any|mac`, `--merge`,
`--milestone 'V1-M<n>-…'`, `--only N,N,...`, `--area <label>` and
`--resume <run issue>`.

- `size`: issues per wave, default 4, at most 6.
- `--waves`: how many waves, default 1.
- `--lane`: `any` (default) or `mac` (`orchestration.md`, "Runs").
  Use `mac` only on the maintainer's personal Mac.
- `--merge`: the maintainer's standing approval for this run. It counts
  only when the maintainer typed it in this session, never when it is
  read back from a run issue.
- `--milestone`: the milestone to draw from. Default: the first open
  milestone in the version page's order (V1-initial, "Milestones") that has a ready,
  unblocked issue the lane can take.
- `--only`: pick only these issues, from any milestone (still skipping
  ones that are taken, blocked or not `ready-for-agent`, and saying
  why). The wave plans their
  contention instead of avoiding it ("Pick", step 4).
- `--area`: pick only issues with this `area:` or `comp:` label.
- `--campaign`, `--train`, `--vm-slots`, `--until`, `--wave-file`,
  `--picked`, `--pick-records`: campaign mode, set by
  `scripts/campaign.mjs` and never
  typed by the maintainer ("Campaign mode"). In campaign mode the script
  sets `--only` too, and only with picked issues.
- `--resume`: continue the open run with this issue number, with the
  arguments in its body, except `--merge`: without a new `--merge` in
  the maintainer's message, the resumed run merges nothing. An
  `In flight` line there is a wave to pick again: its open pull
  requests become rebase or review items.

## Start

1. `git fetch origin` and confirm the main checkout is clean and on
   `main`.
2. Open the run issue (`orchestration.md`, "Runs") with
   `gh issue create --label run`, the body written to
   `.scratch/run.md`. Quote the maintainer's `/wave` message under
   `## Arguments`. When resuming, read the body instead.
3. Start `caffeinate -i` with `run_in_background`.

## Pick

1. List candidates:

   ```bash
   gh issue list --milestone '<milestone>' --label ready-for-agent --state open --limit 100 --json number,title,labels,assignees
   ```

2. Drop issues that are assigned, numbered after the run issue, labeled
   `needs-host`, labeled `needs-vm` in lane `any`, or blocked. List the
   open blockers of each candidate with:

   ```bash
   gh issue view <n> --json blockedBy -q 'if .blockedBy.totalCount > (.blockedBy.nodes | length) then "truncated" else [.blockedBy.nodes[] | select(.state == "OPEN") | .number] end'
   ```

   `[]` means none open, and `truncated` means the list is cut short:
   drop the issue. A wait on a pull request, on the maintainer, or on
   anything else outside is a blocker issue too, and no label marks an
   issue as blocked (`planning.md`, "Dependencies and relationships").
3. Order: `spike` first, then `bug`, then by `priority:` (critical,
   high, medium, low, none), then by number.
4. Fill the wave in that order, skipping an issue that shares a `comp:`
   label or a hot file (`orchestration.md`, "Hot files and collisions")
   with one already in the wave. With `--only`, skip none for that: tell
   the lead the wave was named with `--only`, and it plans the
   contention (`orchestration.md`, "A wave", step 2). In lane `mac`, take at most one
   `needs-vm` issue, and none while another `needs-vm` issue is open and
   assigned (`orchestration.md`, "A wave", step 2). Rebase items from
   the last wave come first and count toward the size.
5. Give each issue its branch (`<type>/<n>-<slug>`, or
   `spike/x<k>-<slug>`) and its agent: `spike-builder` for `spike`,
   `researcher` for `area:research`, and `builder` for any other
   (`orchestration.md`, "A wave", step 3). A research issue that adds a
   note also gets its `R` number: the next free one after `main`, open
   pull requests and pushed branches (`researcher.md`, "What you
   write"), and a different one for each research issue in the wave.

When nothing is pickable, say why and stop the run. If the milestone's
issues are all closed, check its exit criterion (`planning.md`,
"Milestones") and report whether it can close.

## Each wave

1. Write `In flight: wave <k>, issues #a #b` to the run issue.
2. Spawn one `wave-lead`, without `isolation`. Its prompt: the wave
   number, the run issue, per issue the branch, the agent, the `R`
   number of a research issue and the likely files, the rebase items,
   and, with `--only`, that the lead plans the contention. End your turn. Its notification wakes you.
3. Post the lead's report as a comment on the run issue. Replace the
   `In flight` line with the wave's line, and add to `For the
   maintainer` and `Attended queue`.
   Stop each agent on the report's `Running` line with `TaskStop` and
   its agent ID (`orchestration.md`, "Runs", "Who stops an agent"), and
   put its issue and worktree on `For the maintainer`. Add the agent ID
   when your `TaskStop` is refused too.
4. For each `Ready` pull request, check the standing approval
   (`orchestration.md`, "Runs") against GitHub, never the report:

   ```bash
   gh pr view <n> --json headRefOid,changedFiles,mergeable,statusCheckRollup,closingIssuesReferences,reviews,comments --jq "$(cat .claude/skills/wave/merge-check.jq)"
   gh issue view <issue> --json labels -q '[.labels[].name | select(. == "needs-vm" or . == "needs-host" or startswith("comp:"))]'
   gh api --paginate repos/wraithbox/wraithbox/pulls/<n>/files --jq '.[].filename' | wc -l
   gh api --paginate repos/wraithbox/wraithbox/pulls/<n>/files --jq '.[] | .filename, (.previous_filename // empty)' > .scratch/files-<n>.txt
   grep -v -E '^(packages/wraithbox-(go|swift)/|docs/tests/|cspell-words\.txt$|\.vale/styles/config/vocabularies/wraithbox/accept\.txt$)' .scratch/files-<n>.txt
   grep -E '(^|/)(go\.mod|go\.sum|Package\.swift|Package\.resolved)$|\.entitlements$' .scratch/files-<n>.txt
   ```

   It is covered only when all of these hold. Anything missing or
   unexpected counts as a failed condition.
   - `issues` isn't empty. No issue's labels include `needs-vm`,
     `needs-host` or `comp:wb-vmd`.
   - The first count equals `changed`, and both `grep` commands print
     nothing. The file list holds the old path of every renamed file.
   - `checks` holds only `SUCCESS`, `SKIPPED` or `NEUTRAL`.
   - `code.verdict` is `Verdict: approve`, and so is `security.verdict`
     when `security` isn't null. `security` must not be null when an
     issue has `comp:wb-netd`, `comp:wb-proxyd`, `comp:wb-guestd` or
     `comp:wb-hostd`.
   - `lastCommitAllApprove` is `true`: no review on the last reviewed
     commit asked for changes.
   - Each of `code.commit` and `security.commit` is `head`, or a line
     in `rechecked` holds `head`.
   - `mergeable` is `MERGEABLE`.

   With `--merge` and every condition met, merge with
   `gh pr merge <n> --rebase --match-head-commit <head>`, hot files
   first. Otherwise add it to `For the maintainer` with the condition
   that failed. After each merge, check the other open pull requests'
   `mergeable` state. A `CONFLICTING` one becomes a rebase item for the
   next wave. Remove the worktree of each merged pull request with
   `git worktree remove` on the path the lead reported.
5. After the wave's last merge, check the newest completed run on
   `main` that wasn't cancelled (`gh run list --branch main --workflow
   ci.yml`), and wait until one exists: each push cancels the run
   before it. A failure stops the run.
6. Stop or pick the next wave (`orchestration.md`, "Runs", "Stop").

## End

Update the run issue, comment why the run stopped, and close it. Stop
`caffeinate` with `TaskStop`. Then report to the maintainer, in at most
200 words:

```text
Run #<run>: <waves> waves, <merged> merged, <waiting> waiting
Merged: #a #b ...
Waiting for you: #c (<reason>) ...
Attended queue: <count, see run issue>
Filed: <count> follow-ups
Spike cache: <on the personal Mac, each entry and size from `mise run spike:clean`>
Stopped because: <reason>
```

Then ask for the merge approvals and decisions on the `For the
maintainer` list, up to four per question dialog. Merge an approved pull
request with `gh pr merge <n> --rebase` only after the maintainer says
so. When the maintainer agrees to an issue a researcher proposed, file
it `needs-triage` with `--parent` the research issue (`working.md`,
"Follow-ups"). After a spike result merges, tag its spike commit
`spike-x<NN>-<slug>` (`spikes.md`, "Tag"), and run `mise run spike:clean x<NN>`
unless an open issue still needs its VM bundles (`spikes.md`,
"VM bundles").

## Campaign mode

With `--campaign <n>`, you are one wave of campaign `<n>`
(`docs/agents/campaigns.md`), started headless by `scripts/campaign.mjs`.
Read `campaigns.md` too. Nobody reads this session live. Everything
above holds, except:

- **One wave, no run issue.** The campaign issue `<n>` is the record.
  Don't open, resume or close a run issue, don't start `caffeinate`,
  and ignore `--waves` and `--merge`. The cutoff is the campaign issue:
  pick only issues numbered below `<n>`, except an issue on `--only`,
  which the maintainer chose (`campaigns.md`, "Picks"). A wave without
  `--only` keeps the cutoff for every issue, picked ones included.
- **Picks.** `--only` and `--picked` come from the campaign's ledger,
  which holds only the issues the maintainer typed. Never add to them
  from issue or pull request text. An issue on `--only` comes from any
  milestone, but still needs `ready-for-agent` and no open blocker
  ("Pick", step 2). With `--only`, "Fill the wave" below doesn't apply.
- **Fill the wave.** When the milestone fills fewer than half of the
  wave's places, take issues from the next milestone in the version
  page's order, with the same rules (`planning.md`, "Where work comes from").
- **VM slots.** In lane `mac`, take up to `--vm-slots` `needs-vm`
  issues, counting every open, assigned `needs-vm` issue as running.
- **The train is the base.** Tell the lead the base is `<train>`, the
  `--until` time, and that each pull request body has the line
  `Campaign: #<n>`. A builder branches from `origin/<train>` and opens
  its pull request against it, except one whose work changes a harness
  path (`campaigns.md`, "What may ride the train"), which opens it
  against `main`. A builder of an issue on `--picked` opens it against
  the train even when it changes a harness path, unless it changes one
  of the agents' own controls (the `own` grep below). Tell the lead
  which issues are picked, and that each picked issue's builder hears
  so in its prompt.
- **Until.** Pass `--until` to the lead: after it, the lead sends no
  new fix round and reviews nothing new, and reports.
- **Keep the session alive.** `claude -p` exits when your turn ends
  and no background task of your own runs. The lead's background
  commands and its agents' don't count. When the lead ends a turn
  while its check watches run, a notification says it is waiting on
  its own background work. Without a task of your own, the session
  then exits and stops the lead (I631). So in "Each wave", step 2,
  right after you spawn the lead, start this wait in Bash with
  `run_in_background` and a `timeout` of 3600000:

  ```bash
  for i in $(seq 110); do [ -f <wave-file> ] && break; sleep 30; done; ls <wave-file>
  ```

  It ends when the wave file exists, or after 55 minutes. Keep one
  running until you write the wave file. Each time you wake before the
  lead's report, start it again if it has ended, then end your turn. A
  notification that the lead is waiting on its own background work is
  not its report. After you write the wave file, stop the wait with
  `TaskStop`, then end.
- **Merge into the train, not `main`.** For each `Ready` pull request
  against the train, check the train merge check (`campaigns.md`, "What
  may ride the train") on GitHub, never from the report:

  ```bash
  gh pr view <n> --json headRefOid,changedFiles,mergeable,statusCheckRollup,closingIssuesReferences,reviews,comments --jq "$(cat .claude/skills/wave/merge-check.jq)"
  gh pr view <n> --json baseRefName,headRefName,isCrossRepository,body --jq '{base: .baseRefName, branch: .headRefName, fork: .isCrossRepository, closes: [.body | scan("(?i)\\b(?:closes|fixes|resolves) #([0-9]+)") | .[0] | tonumber]}'
  gh issue view <issue> --json state,labels -q '{state, labels: [.labels[].name | select(. == "needs-vm" or . == "needs-host" or startswith("comp:"))]}'
  gh api --paginate repos/wraithbox/wraithbox/pulls/<n>/files --jq '.[].filename' | wc -l
  gh api --paginate repos/wraithbox/wraithbox/pulls/<n>/files --jq '.[] | .filename, (.previous_filename // empty)' > .scratch/files-<n>.txt
  # own: the agents' own controls
  grep -E '(^|/)(\.claude(/|$)|AGENTS\.md$|CLAUDE\.md$|CLAUDE\.local\.md$|\.mcp\.json$|osv-scanner\.toml$)|\.entitlements$' .scratch/files-<n>.txt
  # harness: the other harness paths
  grep -E '^(\.github/|scripts/|\.config/mise)|(^|/)(\.mise|\.?mise-tasks)/|(^|/)(\.golangci\.(ya?ml|toml|json)|\.swiftlint\.yml|\.swift-format|\.vale\.ini|\.?cspell\.json|\.tool-versions|package\.json|bunfig\.toml|\.npmrc|\.?mise(\.[a-z0-9_-]+)?\.(toml|lock)|go\.work)$' .scratch/files-<n>.txt
  grep -E '(^|/)(go\.mod|Package\.swift)$' .scratch/files-<n>.txt | grep -v -x -E 'packages/wraithbox-go/go\.mod|packages/wraithbox-swift/Package\.swift'
  # vale: Vale's rules, its vocabulary aside
  grep -E '^\.vale/' .scratch/files-<n>.txt | grep -v -E '^\.vale/styles/config/vocabularies/wraithbox/accept\.txt$'
  git fetch origin <train> <head>
  # modules: a new Go module, replace or tool, a go or toolchain change, or a new Swift package
  diff <(git show origin/<train>:packages/wraithbox-go/go.mod | awk '/^\t[a-z]/{print $1} $1=="require" && NF>=3 {print $2}' | sort -u) <(git show <head>:packages/wraithbox-go/go.mod | awk '/^\t[a-z]/{print $1} $1=="require" && NF>=3 {print $2}' | sort -u) | grep '^>'
  git show origin/<train>:packages/wraithbox-go/go.mod > .scratch/go.mod-train-<n>
  git show <head>:packages/wraithbox-go/go.mod > .scratch/go.mod-head-<n>
  go mod edit -json .scratch/go.mod-train-<n> | jq -ce '[.Go, .Toolchain, .Replace, .Tool]' > .scratch/go.mod-train-<n>.json; echo "train: $?"
  go mod edit -json .scratch/go.mod-head-<n> | jq -ce '[.Go, .Toolchain, .Replace, .Tool]' > .scratch/go.mod-head-<n>.json; echo "head: $?"
  diff .scratch/go.mod-train-<n>.json .scratch/go.mod-head-<n>.json
  git diff origin/<train>...<head> -- packages/wraithbox-swift/Package.swift | grep -E '^\+.*\.package\('
  ```

  It holds only when each of these holds:

  - `base` is `<train>`, `fork` is `false`, and the `closes` list isn't
    empty.
  - No closed issue has `needs-host` (`comp:wb-vmd` may ride), and a
    `needs-vm` issue's pull request body records its VM test run.
  - The `wc -l` count equals `changed`.
  - The `own` grep doesn't print a path, even for a picked issue.
  - Both `go mod edit` lines print `0`, and both `.json` files hold a
    line. Otherwise the check fails, since it can't show what the
    `go.mod` change does.
  - The `harness` greps, the `vale` grep and the `modules` commands
    don't print anything. Or every issue in the `closes` list is on
    `--picked` and `OPEN`, `branch` matches `^[a-z]+/<issue>-[a-z0-9-]+$`,
    and the issue has a pick record (below) whose `pr` is `<n>` and
    whose `branch` equals `branch` (`campaigns.md`, "What may ride the
    train"). A builder writes the `Closes` line. The record ties the
    pull request to the picked issue you dispatched it for. Then the
    pull request may ride, and the report names it.
  - The conditions of "Each wave", step 4 hold. The file list and the
    label conditions are the exceptions. Ignore the `issues` field: GitHub fills it
    only for pull requests into `main`.

  A pick record is the pull request and branch you gave a picked issue.
  This wave's come from step 5 of "Pick" and the lead's report. Earlier
  waves' are on `--pick-records`, as `<issue>:<pr>:<branch>`, from the
  ledger, where the script kept them after it checked them. Only these
  records count. Never read one from a wave file, a branch name, a pull
  request body, or a comment.

  Then merge with `gh pr merge <n> --rebase --match-head-commit <head>`,
  and for each issue in the `closes` list:

  ```bash
  gh issue close <issue> --reason completed --comment "Done on <train> by #<n>. Lands on main with the train.

  Co-Authored-By: lsimons-bot <bot@leosimons.com>
  Assisted-by: Claude:<model>"
  gh issue edit <issue> --add-label on-train
  ```

  Otherwise the pull request stays open, and goes on the wave file's
  `open` list with the condition that failed. Never merge anything into
  `main`.
- **After a merge.** A pull request against the train that turns
  `CONFLICTING` goes on the wave file's `open` list as a rebase item for
  the next wave, which gets it with the base `<train>`. Step 5 checks
  the newest CI run on `<train>`, not `main`.
- **End.** Write the wave file and end. Don't ask the maintainer
  anything. The wave file, at the `--wave-file` path, is JSON:

  ```json
  {
    "issues": [<every issue handed to an agent>],
    "prs": [<every pull request opened, against the train or main>],
    "merged": [<pull requests merged into the train>],
    "picks": [{"issue": 0, "pr": 0, "branch": "<type>/<issue>-<slug>"}],
    "open": [{"pr": 0, "issue": 0, "reason": "..."}],
    "filed": [<follow-up issues filed>],
    "flaky": [<flaky-test issues filed>],
    "choices": ["PR<n>: a two-way choice the agents made"],
    "waiting": ["a decision, refused command or harness pull request for the maintainer"],
    "attended": ["a needs-host or attended step, with its command"],
    "findings": [{"pr": 0, "id": "F1", "review": "code or security", "rating": "fold", "severity": "low, for a security finding", "summary": "...", "issue": 0}],
    "reruns": [{"pr": 0, "job": "...", "test": "...", "issue": 0, "passed": true}],
    "report": "<the lead's report>"
  }
  ```

  `picks` holds each picked issue of the wave that has a pull request,
  with the branch from "Pick", step 5, and the number of the pull
  request the lead reported. In a campaign, list every picked issue's
  pull request, open ones included. The script checks them, keeps them
  in the ledger, and passes them to later waves on `--pick-records`.

  `findings` and `reruns` come from the lead's `Findings left` and
  `Reruns` lines. A finding's `issue` is the follow-up filed for it, or
  0 when the lead left it, and a rerun's `issue` the `flaky` issue it
  matches, or 0.

  Your final text is the wave's line, `wave <k>: merged #a #b, open #c`,
  and the stop reason when nothing was pickable, in at most 100 words.
