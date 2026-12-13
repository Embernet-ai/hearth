#!/bin/sh
# Keeps one Garage bootstrap Job. The Garage subchart makes one Job per Helm revision (a Job's pod template cannot be updated, so
# the name carries the revision), and Helm removes the previous release's Job only after a successful upgrade. A failed or retried
# upgrade leaves its Job behind, and with the long TTL that keeps the current Job in place for a Fleet-run install, every one of them
# stays. This deletes every bootstrap Job except the newest, and never one that is still running. The newest is the current
# revision's, the one the release and Fleet track, so nothing they track is ever missing.
set -eu

NS="${NS:?}"
REL="${RELEASE:?}"
sel="app.kubernetes.io/name=garage-bootstrap,app.kubernetes.io/instance=$REL"

list=$(kubectl -n "$NS" get jobs -l "$sel" --sort-by=.metadata.creationTimestamp \
  -o jsonpath='{range .items[*]}{.metadata.name}{"|"}{.status.active}{"\n"}{end}')
[ -n "$list" ] || { echo "no bootstrap Job to tidy"; exit 0; }

keep=$(echo "$list" | tail -n 1 | cut -d'|' -f1)
echo "keeping $keep"
n=0
for row in $(echo "$list" | awk -F'|' -v k="$keep" '$1 != k { print $1 "|" $2 }'); do
  name="${row%%|*}"
  active="${row#*|}"
  # A Job that is still running is left alone.
  if [ -n "$active" ] && [ "$active" != 0 ]; then
    echo "leaving $name, it is running"
    continue
  fi
  kubectl -n "$NS" delete job "$name" --wait=false
  n=$((n + 1))
done
echo "deleted $n older bootstrap Job(s)"
