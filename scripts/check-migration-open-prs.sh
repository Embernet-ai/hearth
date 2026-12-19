#!/usr/bin/env bash
# Fails when this pull request adds a migration with the same number as one another open pull request adds. Two branches that each took the next number
# collide when the second merges (goose needs every number once): the later one must renumber. check-migration-numbers.sh covers main; this covers the
# other open pull requests, so the collision shows on both before either merges.
# usage: scripts/check-migration-open-prs.sh PR_NUMBER   (needs GH_TOKEN and gh; run in CI on a pull request)
set -euo pipefail
cd "$(dirname "$0")/.."
me=${1:?pull request number}
repo=${GITHUB_REPOSITORY:-Embernet-ai/hearth}
num() { sed -E 's#.*/([0-9]+)_.*#\1#' | sed -E 's/^0+//'; }
mine=$(gh api "repos/$repo/pulls/$me/files" --paginate --jq '.[] | select(.status=="added") | .filename' | grep -E '^migrations/[0-9]+_.*\.sql$' || true)
[ -z "$mine" ] && { echo "ok: this pull request adds no migration"; exit 0; }
fail=0
for other in $(gh api "repos/$repo/pulls?state=open&per_page=100" --paginate --jq '.[].number'); do
  [ "$other" = "$me" ] && continue
  theirs=$(gh api "repos/$repo/pulls/$other/files" --paginate --jq '.[] | select(.status=="added") | .filename' | grep -E '^migrations/[0-9]+_.*\.sql$' || true)
  for f in $mine; do
    n=$(echo "$f" | num)
    for g in $theirs; do
      if [ "$(echo "$g" | num)" = "$n" ] && [ "$f" != "$g" ]; then
        echo "::error file=$f::migration $n is also taken by open pull request #$other ($g); whichever merges second renumbers"
        fail=1
      fi
    done
  done
done
[ "$fail" = 0 ] && echo "ok: no other open pull request takes a number this one adds"
exit $fail
