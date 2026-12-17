#!/usr/bin/env bash
# Fails when a pull request adds a migration numbered at or below the highest one already on main. Two branches that each took the next
# number ship in some order, and the second to ship leaves a gap below the database's version: 2.52.0 would have stopped on live that way
# (2026-12-17). A branch whose number is taken renumbers after a rebase on main, before it merges.
# usage: scripts/check-migration-numbers.sh [base ref, default origin/main]
set -euo pipefail
cd "$(dirname "$0")/.."
base=${1:-origin/main}
git rev-parse --verify -q "$base" >/dev/null || { echo "no $base to compare against"; exit 2; }
num() { sed -E 's#.*/([0-9]+)_.*#\1#' | sed -E 's/^0+//'; }
top=$(git ls-tree --name-only "$base" migrations/ | grep -E '/[0-9]+_.*\.sql$' | num | sort -n | tail -1)
fail=0
for f in $(git diff --name-only --diff-filter=A "$base"...HEAD -- migrations/ | grep -E '/[0-9]+_.*\.sql$'); do
  n=$(echo "$f" | num)
  if [ "$n" -le "$top" ]; then
    echo "::error file=$f::migration $n is not above $top, the highest on $base; rebase on $base and renumber it above $top"
    fail=1
  fi
done
[ "$fail" = 0 ] && echo "ok: every migration this branch adds is above $top"
exit $fail
