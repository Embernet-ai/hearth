#!/usr/bin/env bash
# chart-image-exists.sh TAG
#
# Exits 0 when ghcr.io/embernet-ai/hearth-community:TAG can be read with no credentials, which is how an install pulls it, and 1 when it cannot.
# The chart publish uses it so a Hearth chart whose image is not on the registry is never listed: anything that follows the index (a Fleet
# HelmOp, the Store, a self-hoster) takes a chart the moment it is listed, and its pods would sit in ImagePullBackOff.
set -euo pipefail
tag="${1:?usage: chart-image-exists.sh TAG}"
repo="${IMAGE_REPO:-embernet-ai/hearth-community}"
tok=$(curl -fsS "https://ghcr.io/token?service=ghcr.io&scope=repository:$repo:pull" | python3 -c 'import sys,json;print(json.load(sys.stdin)["token"])') || { echo "could not get a registry token" >&2; exit 1; }
code=$(curl -s -o /dev/null -w '%{http_code}' -I -H "Authorization: Bearer $tok" \
  -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json' \
  "https://ghcr.io/v2/$repo/manifests/$tag")
if [ "$code" = 200 ]; then echo "image $repo:$tag is on the registry"; exit 0; fi
echo "image $repo:$tag is not on the registry (HTTP $code)"
exit 1
