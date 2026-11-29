#!/bin/sh
# Fetch reviews, comments, commits and metadata for each campaign PR.
# Usage: fetch.sh <outdir>
set -eu
out="$1"
mkdir -p "$out"
for base in 604 622 720 792; do
  gh pr list --state all --base "train/$base" --limit 100 \
    --json number,title,state,headRefName,mergedAt,createdAt,labels,body,closingIssuesReferences,additions,deletions,changedFiles \
    > "$out/prs-$base.json"
done
for n in $(cat "$out"/prs-*.json | jq -r '.[].number'); do
  gh api --paginate "repos/wraithbox/wraithbox/pulls/$n/reviews" > "$out/reviews-$n.json"
  gh api --paginate "repos/wraithbox/wraithbox/issues/$n/comments" > "$out/comments-$n.json"
  gh api --paginate "repos/wraithbox/wraithbox/pulls/$n/commits" > "$out/commits-$n.json"
done
echo done
