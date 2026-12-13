#!/usr/bin/env bash
# verify-chart-index.sh VERSION
#
# Reads the public chart repository after a publish and fails the run unless the new version is really served: both packages
# (hearth and hearth-private-ai) and the Store signature beside each answer 200, and index.yaml lists the version. Anything that follows the index picks a chart up the
# moment it is listed, so a publish that GitHub Pages did not finish is not a publish.
#
# GitHub Pages sometimes times out syncing a push ("Page build failed", 2026-12-13, v2.46.0), and the files are already in the
# gh-pages branch when it does. So the check waits a bounded time, and when the version is still not served it asks GitHub to
# rebuild Pages, waits the same time again, and fails loudly if it is still not there.
#
#   VERSION       the version to look for, 2.46.0 (a leading v is dropped)
#   PAGES_BASE    where the repository is served (default https://embernet-ai.github.io/hearth)
#   WAIT          seconds to wait before the rebuild and again after it (default 300)
#   STEP          seconds between reads (default 15)
#   REBUILD_CMD   the command that asks for a rebuild (default: the Pages builds API with GH_TOKEN)
set -euo pipefail

version="${1:?usage: verify-chart-index.sh VERSION}"
version="${version#v}"
base="${PAGES_BASE:-https://embernet-ai.github.io/hearth}"
wait_s="${WAIT:-300}"
step="${STEP:-15}"
charts=(hearth hearth-private-ai)

served() {
  local c code
  for c in "${charts[@]}"; do
    code=$(curl -s -o /dev/null -w '%{http_code}' "$base/$c-$version.tgz?cb=$RANDOM$RANDOM" || true)
    [ "$code" = 200 ] || { echo "not yet: $c-$version.tgz answers $code"; return 1; }
    code=$(curl -s -o /dev/null -w '%{http_code}' "$base/$c-$version.tgz.sig?cb=$RANDOM$RANDOM" || true)
    [ "$code" = 200 ] || { echo "not yet: $c-$version.tgz.sig answers $code"; return 1; }
  done
  # one entry per chart in the index, each naming this version
  local n
  n=$(curl -s "$base/index.yaml?cb=$RANDOM$RANDOM" | grep -c -E "^\s+version: \"?$version\"?\s*$" || true)
  [ "$n" -ge "${#charts[@]}" ] || { echo "not yet: index.yaml lists $version $n times, wanted ${#charts[@]}"; return 1; }
}

wait_for() {
  local waited=0
  while :; do
    if served; then return 0; fi
    [ "$waited" -ge "$wait_s" ] && return 1
    sleep "$step"
    waited=$((waited + step))
  done
}

if wait_for; then
  echo "served: ${charts[*]} $version are in the public index"
  exit 0
fi

echo "::warning::$version is not served after ${wait_s}s; asking GitHub to rebuild Pages"
if [ -n "${REBUILD_CMD:-}" ]; then
  bash -c "$REBUILD_CMD"
else
  : "${GH_TOKEN:?GH_TOKEN is needed to ask for a Pages rebuild}"
  gh api -X POST "repos/${GITHUB_REPOSITORY:?}/pages/builds" --jq '.status'
fi

if wait_for; then
  echo "served after the rebuild: ${charts[*]} $version are in the public index"
  exit 0
fi
echo "::error::$version is still not served after a Pages rebuild and another ${wait_s}s. The packages are in the gh-pages branch; re-run the deploy."
exit 1
