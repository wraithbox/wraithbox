#!/bin/sh
# Print the pull requests that closed each issue given as an argument.
for n in "$@"; do
  gh api graphql -f query="{repository(owner:\"wraithbox\",name:\"wraithbox\"){issue(number:$n){closedByPullRequestsReferences(first:5,includeClosedPrs:true){nodes{number title mergedAt baseRefName}}}}}" \
    -q ".data.repository.issue.closedByPullRequestsReferences.nodes[] | \"$n -> PR\(.number) \(.baseRefName) \(.mergedAt) \(.title)\""
done
