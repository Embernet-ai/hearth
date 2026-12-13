#!/usr/bin/env bash
# relay-image.sh vX.Y.Z
#
# Asks the relay in Embernet-ai/hearth-original to build the private image for a release tag, then waits for that run to end.
# It exits 0 only when the relay run passed, which is when ghcr.io/embernet-ai/hearth:X.Y.Z exists (the relay reads its image
# back before it passes). The chart is listed after this, so nothing that follows the index can resolve a chart whose image
# is missing. GH_TOKEN must be a token with Actions read and write on hearth-original.
set -euo pipefail

tag="${1:?usage: relay-image.sh vX.Y.Z}"
repo="${RELAY_REPO:-Embernet-ai/hearth-original}"
[ -n "${GH_TOKEN:-}" ] || { echo "::error::RELAY_TOKEN is not set, so the relay cannot be asked for $tag"; exit 1; }

started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
gh workflow run relay.yml -R "$repo" -f tag="$tag"

# The run appears a few seconds after the dispatch. Take the earliest dispatched run created since.
id=""
for _ in $(seq 1 24); do
  sleep 5
  id=$(gh run list -R "$repo" --workflow relay.yml --event workflow_dispatch --created ">=$started" \
    --json databaseId --jq 'map(.databaseId) | min // empty')
  [ -n "$id" ] && break
done
[ -n "$id" ] || { echo "::error::the relay run for $tag never started"; exit 1; }
echo "relay run $id for $tag"

# A relay run takes 2 to 10 minutes; give it 30.
for _ in $(seq 1 90); do
  st=$(gh run view "$id" -R "$repo" --json status,conclusion --jq '.status + " " + (.conclusion // "")')
  case "$st" in
    "completed success")
      echo "the relay image for $tag is built"
      exit 0
      ;;
    completed*)
      echo "::error::the relay run $id ended: $st"
      exit 1
      ;;
  esac
  sleep 20
done
echo "::error::the relay run $id did not finish in 30 minutes"
exit 1
