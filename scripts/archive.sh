#!/usr/bin/env bash
# Archive the wraithbox/wraithbox repository at the end of the project
# (R14-retrospective, the About page of the docs site).
#
# The maintainer runs it by hand, one phase at a time, in this order:
#
#   scripts/archive.sh preflight            # read-only: is main green and deployed?
#   scripts/archive.sh snapshot [dir]       # read-only on GitHub: write the issue and PR state
#     ... commit the snapshot through a pull request, merge it ...
#   scripts/archive.sh close   [--execute]  # comment on and close every open issue and PR
#   scripts/archive.sh disable [--execute]  # disable every GitHub Actions workflow
#   scripts/archive.sh archive [--execute]  # archive the repository (read-only from then on)
#
# Without --execute, a phase that changes GitHub only prints what it
# would do. Each phase checks the state the one before it leaves, and
# stops if it doesn't find it. Branches are kept: nothing is deleted.
#
# Order matters. The site (wraithbox.nl) is deployed by
# .github/workflows/deploy.yml, so the final site content has to be
# deployed before `disable`. A Pages site stays published after its
# workflows are disabled and the repository is archived. Once archived,
# nothing in the repository can be written, so `snapshot` and `close`
# come first.
#
# Needs: gh (logged in as a repository admin), jq, curl.
set -euo pipefail

repo="wraithbox/wraithbox"
site="https://wraithbox.nl"
snapshot_dir_default="archive/github"
pause_seconds=1 # GitHub limits how fast content can be created.

close_message="Wraith Box development has stopped, and this repository is being archived. \
This item was open when development stopped. Its state at that time is recorded in \
\`${snapshot_dir_default}/\` in the repository. Why the project stopped, and what it leaves \
behind: ${site}/about/. The code stays available under the Apache License, version 2.0."

log() { printf '%s\n' "$*" >&2; }
die() {
	log "archive.sh: $*"
	exit 1
}

require_tools() {
	local tool
	for tool in gh jq curl; do
		command -v "$tool" >/dev/null || die "missing tool: $tool"
	done
}

# run prints a command and runs it only when --execute was given.
run() {
	if [[ "$execute" == "yes" ]]; then
		log "+ $*"
		"$@"
		sleep "$pause_seconds"
	else
		log "(dry run) $*"
	fi
}

# api_all fetches every page of a REST list endpoint as JSON Lines: one
# compact object per line, which stays small and greps well.
api_all() {
	gh api --paginate "$1" --jq '.[]'
}

latest_run_conclusion() {
	gh run list --repo "$repo" --branch main --workflow "$1" --limit 1 \
		--json headSha,status,conclusion \
		--jq '.[0] | "\(.headSha) \(.status) \(.conclusion)"'
}

preflight() {
	local main_sha ci deploy code
	main_sha=$(gh api "repos/$repo/commits/main" --jq '.sha')
	log "main is at $main_sha"

	ci=$(latest_run_conclusion ci.yml)
	log "newest CI run on main: $ci"
	[[ "$ci" == "$main_sha completed success" ]] || die "CI on main's head has not passed"

	deploy=$(latest_run_conclusion deploy.yml)
	log "newest deploy run on main: $deploy"
	[[ "$deploy" == *" completed success" ]] || die "the newest site deploy has not passed"

	code=$(curl -s -o /dev/null -w '%{http_code}' "$site/about/")
	log "$site/about/ answers $code"
	[[ "$code" == "200" ]] || die "the About page is not live"

	[[ "$(gh api "repos/$repo/contents/renovate.json" --jq '.content' | base64 --decode | jq '.enabled')" == "false" ]] ||
		die "renovate.json on main does not set \"enabled\": false"
	log "renovate.json on main sets \"enabled\": false"
	log "preflight passed"
}

snapshot() {
	local dir="$1" numbers number
	mkdir -p "$dir"
	log "writing the snapshot of $repo to $dir"

	jq -n --arg repo "$repo" --arg taken "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
		'{repository: $repo, taken: $taken, by: "scripts/archive.sh snapshot",
		  files: "JSON Lines from the GitHub REST API; open-at-halt.tsv lists what was open"}' \
		>"$dir/snapshot.json"
	gh api "repos/$repo" >"$dir/repository.json"
	# The issues endpoint lists pull requests too, with a pull_request field.
	api_all "repos/$repo/issues?state=all&per_page=100" >"$dir/issues.jsonl"
	api_all "repos/$repo/issues/comments?per_page=100" >"$dir/issue-comments.jsonl"
	api_all "repos/$repo/pulls?state=all&per_page=100" >"$dir/pulls.jsonl"
	api_all "repos/$repo/pulls/comments?per_page=100" >"$dir/pull-review-comments.jsonl"
	api_all "repos/$repo/milestones?state=all&per_page=100" >"$dir/milestones.jsonl"
	api_all "repos/$repo/labels?per_page=100" >"$dir/labels.jsonl"

	# Reviews have no repository-wide endpoint: one request per pull
	# request. Each line is one review, with the pull request's number.
	numbers=$(jq -r '.number' "$dir/pulls.jsonl")
	for number in $numbers; do
		gh api --paginate "repos/$repo/pulls/$number/reviews?per_page=100" \
			--jq ".[] | {pull_request: $number} + ."
	done >"$dir/pull-reviews.jsonl"

	open_summary "$dir/issues.jsonl" >"$dir/open-at-halt.tsv"

	log "$(wc -l <"$dir/issues.jsonl" | tr -d ' ') issues and pull requests,"
	log "$(jq -s 'map(select(.state == "open")) | length' "$dir/issues.jsonl") of them open"
	log "next: commit $dir through a pull request, merge it, then run: scripts/archive.sh close"
}

# open_summary writes the items open at the snapshot as a table of
# tab-separated values, which GitHub shows as a table.
open_summary() {
	printf 'number\tkind\tmilestone\tlabels\ttitle\n'
	jq -s -r '
		map(select(.state == "open")) | sort_by(.number) | .[] |
		[.number, (if .pull_request then "pull request" else "issue" end),
			(.milestone.title // ""), ([.labels[].name] | join(", ")), .title] | @tsv
	' "$1"
}

require_snapshot_on_main() {
	gh api "repos/$repo/contents/$snapshot_dir_default/issues.jsonl" --jq '.path' >/dev/null 2>&1 ||
		die "no snapshot on main: run snapshot, and merge it, first"
	log "the snapshot is on main"
}

close_all() {
	local number
	require_snapshot_on_main
	for number in $(gh pr list --repo "$repo" --state open --limit 1000 --json number --jq '.[].number'); do
		run gh pr close "$number" --repo "$repo" --comment "$close_message"
	done
	for number in $(gh issue list --repo "$repo" --state open --limit 1000 --json number --jq '.[].number'); do
		run gh issue close "$number" --repo "$repo" --reason "not planned" --comment "$close_message"
	done
	log "next: scripts/archive.sh disable"
}

disable_workflows() {
	local open id
	open=$(gh issue list --repo "$repo" --state open --limit 1 --json number --jq 'length')
	open=$((open + $(gh pr list --repo "$repo" --state open --limit 1 --json number --jq 'length')))
	[[ "$execute" == "no" || "$open" == "0" ]] || die "issues or pull requests are still open: run close first"
	preflight
	for id in $(gh workflow list --repo "$repo" --all --json id,state --jq '.[] | select(.state == "active") | .id'); do
		run gh workflow disable "$id" --repo "$repo"
	done
	log "next: scripts/archive.sh archive"
}

archive_repo() {
	local active
	active=$(gh workflow list --repo "$repo" --all --json state --jq 'map(select(.state == "active")) | length')
	[[ "$execute" == "no" || "$active" == "0" ]] || die "$active workflows are still active: run disable first"
	run gh repo archive "$repo" --yes
}

main() {
	local phase="${1:-}"
	shift || true
	execute="no"
	local dir="$snapshot_dir_default"
	while [[ $# -gt 0 ]]; do
		case "$1" in
		--execute) execute="yes" ;;
		*) dir="$1" ;;
		esac
		shift
	done
	require_tools
	case "$phase" in
	preflight) preflight ;;
	snapshot) snapshot "$dir" ;;
	close) close_all ;;
	disable) disable_workflows ;;
	archive) archive_repo ;;
	*) die "usage: scripts/archive.sh preflight | snapshot [dir] | close|disable|archive [--execute]" ;;
	esac
}

main "$@"
