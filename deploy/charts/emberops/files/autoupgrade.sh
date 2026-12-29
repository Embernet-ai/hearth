#!/bin/bash
set -euo pipefail
log() { echo "$(date -u +%FT%TZ) $*"; }
# A name that will not resolve, or a registry that answers late, is the network and not a failed upgrade. Retry it, and when it still fails say so and
# leave the release alone: the next run is 15 minutes away.
cx() { curl -fsS --retry 5 --retry-all-errors --retry-delay 3 --connect-timeout 10 --max-time 40 "$@"; }
retry() { local i; for i in 1 2 3 4 5; do "$@" && return 0; sleep 4; done; return 1; }
export HELM_CACHE_HOME=/tmp/helm/cache HELM_CONFIG_HOME=/tmp/helm/config HELM_DATA_HOME=/tmp/helm/data

# The image tag a chart ships: the `tag:` under `image:` in its values. Unlike Hearth's, an EmberOps chart's version is not its image's tag (the
# image is built from a different repository and a chart-only change keeps the image), so the tag is read from the chart about to be installed.
image_tag_of() {
  awk '/^image:/ { f = 1; next } f && /^[^ #]/ { f = 0 } f && /^  tag:/ { sub(/^  tag:[ ]*/, ""); gsub(/["'"'"' ]/, ""); sub(/#.*/, ""); print; exit }'
}

[ "${1:-}" = "--source-only" ] && return 0 2>/dev/null || true

rel=$(helm list -n "$NS" --filter "^${RELEASE}\$" -o json)
if [ "$(jq length <<<"$rel")" != 1 ]; then
  log "no release $RELEASE in $NS. Not installing anything, that is a person's job."; exit 1
fi
status=$(jq -r '.[0].status' <<<"$rel")
cur=$(jq -r '.[0].chart' <<<"$rel"); cur=${cur#"$CHART"-}
# A release that failed is upgraded from, like a deployed one: the failure was an upgrade that did not finish (a hook, a roll that did not come up),
# and the next chart is the fix forward. Anything else (pending, uninstalling, unknown) is mid-operation or damaged and is left alone.
if [ "$status" = failed ]; then
  log "$RELEASE is failed at $cur. Upgrading forward from it, or trying the same chart again when it is the newest."
elif [ "$status" != deployed ]; then
  log "$RELEASE is $status at $cur. Hands off until a person sorts it out."; exit 1
fi

if ! retry helm repo add src "$REPO_URL" --force-update >/dev/null; then
  log "could not read the chart repo $REPO_URL. $RELEASE stays at $cur. Trying again next run."; exit 0
fi
# A failed release at the newest chart is retried at that same chart, not left: the upgrade that failed can have lost to something outside the chart (a
# migration waiting on a lock a backup held, 2026-12-29: 2.56.104 failed, and with ">2.56.104" there was nothing newer, so every run exited and Hearth sat
# failed until a person looked). ">=" takes the installed chart again when it is the newest, and a newer one when there is one.
constraint=">$cur, $RANGE"; [ "$status" = failed ] && constraint=">=$cur, $RANGE"
want=$(helm search repo "src/$CHART" --version "$constraint" -o json | jq -r '.[0].version // empty')
if [ -z "$want" ]; then
  log "$RELEASE at $cur, nothing newer in $RANGE"; exit 0
fi

# The chart can land before its image does. Upgrading to a tag that is not there takes EmberOps down, so wait for it. The image is a private package:
# the pull credential mounted at /pull (the namespace's ghcr-secret) is what reads its manifest.
tag=$(helm show values "src/$CHART" --version "$want" | image_tag_of)
if [ -z "$tag" ]; then
  log "chart $want names no image tag. $RELEASE stays at $cur."; exit 1
fi
reg=${IMAGE_REPO%%/*}; path=${IMAGE_REPO#*/}
auth=()
if [ -f /pull/.dockerconfigjson ]; then
  a=$(jq -r --arg r "$reg" '.auths[$r].auth // empty' /pull/.dockerconfigjson)
  [ -n "$a" ] && auth=(-H "Authorization: Basic $a")
fi
if ! tok=$(cx "${auth[@]}" "https://$reg/token?service=$reg&scope=repository:$path:pull" | jq -r .token) || [ -z "$tok" ] || [ "$tok" = null ]; then
  log "could not get a registry token from $reg to look for the $tag image. $RELEASE stays at $cur. Trying again next run."; exit 0
fi
code=$(curl -s -o /dev/null -w '%{http_code}' --retry 3 --retry-all-errors --retry-delay 3 --connect-timeout 10 --max-time 40 -I \
  -H "Authorization: Bearer $tok" \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json, application/vnd.oci.image.manifest.v1+json' \
  "https://$reg/v2/$path/manifests/$tag")
if [ "$code" != 200 ]; then
  log "chart $want is out but $IMAGE_REPO:$tag is not ($code). Trying again next run."; exit 0
fi

# After --wait every pod is Ready, which says the process started and not that the site serves. Ask the site itself: wait for the web rollout to finish,
# then ask for its ping with the site's own name (Frappe picks the site from the Host header), each for about two minutes. A first answer of nothing
# ('000') is a connection that was reset or a page that was not warm yet, not a failed release, so it is retried and only a steady failure is reported.
probe() { # probe URL max-time accepted-code
  local url=$1 mt=$2 ok=$3 code="" i
  for i in $(seq 1 20); do
    code=$(curl -s -o /dev/null -w '%{http_code}' --max-time "$mt" -H "Host: $SITE" "$url" || true)
    [ "$code" = "$ok" ] && { echo "$code"; return 0; }
    sleep 6
  done
  echo "${code:-nothing}"; return 1
}
health() {
  local svc="http://${SERVICE}.${NS}.svc.cluster.local:8000" code
  kubectl -n "$NS" rollout status "deployment/${SERVICE}" --timeout=300s || true
  if ! code=$(probe "$svc/api/method/ping" 20 200); then
    log "HEALTH CHECK FAILED: $svc/api/method/ping answered '$code' for two minutes after $RELEASE was upgraded to $1. Not rolling back; fix forward."
    return 1
  fi
  log "health check passed at $1: /api/method/ping $code"
}

# The setup Job migrates the site and every pod waits for it, so --wait is long: a first install took half an hour, an upgrade is a few minutes.
log "upgrading $RELEASE $cur -> $want (image $IMAGE_REPO:$tag)"
helm upgrade "$RELEASE" "src/$CHART" --version "$want" -n "$NS" --reset-then-reuse-values --wait --timeout 45m
kubectl -n "$NS" get deployment -l app.kubernetes.io/instance="$RELEASE" \
  -o jsonpath='{range .items[*]}{.metadata.name} {.spec.template.spec.containers[0].image} ready={.status.readyReplicas}{"\n"}{end}'
log "done: $RELEASE at $want"
health "$want"
