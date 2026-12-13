#!/usr/bin/env bash
# Renders the EmberOps chart the ways the Store and a tenant install use it, and checks what was set arrives. Needs helm, nothing else.
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/charts/emberops
fail=0
render() { helm template acme "$chart" -n tenant-acme "$@" 2>&1; }
expect() { if grep -q -E -- "$3" <<<"$2"; then echo "ok: $1"; else echo "FAIL: $1 (wanted /$3/)"; fail=1; fi; }
reject() { if grep -q -E -- "$3" <<<"$2"; then echo "FAIL: $1 (did not want /$3/)"; fail=1; else echo "ok: $1"; fi; }

# Every chart file is in git. A .gitignore rule once swallowed templates/secrets.yaml, a local render passed on the file left on disk, and the
# published 0.4.1 had no credentials Secret (2026-12-13, live Work proof). A fresh checkout is what CI and the published chart see.
if git rev-parse --git-dir >/dev/null 2>&1; then
  stray=$(git ls-files --others --ignored --exclude-standard -- "$chart" | grep -v '/charts/.*\.tgz$' || true)
  if [ -n "$stray" ]; then echo "FAIL: ignored files sit in the chart and would be left out of the package: $stray"; fail=1; else echo "ok: no chart file is hidden from git"; fi
fi

out=$(render)
expect "the credentials Secret the database and setup Job read is rendered" "$out" '^  name: acme-credentials$'
expect "a bare install renders" "$out" 'kind: StatefulSet'
expect "the object store key Secret is the one the chart's own Garage makes" "$out" 'name: acme-garage-key-emberops'
expect "every pod reads the blob key from it" "$out" 'EMBEROPS_BLOB_BUCKET'
expect "the site's blob settings are written when there is a blob store" "$out" 'blob_storage'
expect "a site with no name is named for its Service" "$out" 'acme.tenant-acme.svc.cluster.local'
reject "no Ingress without a site name" "$out" 'kind: Ingress'

out=$(render --set siteName=ops-acme.example.net --set 'tenantLabels.embernet\.ai/tenant=acme')
expect "the site name reaches the Ingress host" "$out" 'host: "ops-acme.example.net"'
expect "the tenant label is on the objects" "$out" 'embernet.ai/tenant: "acme"'

out=$(render --set garage.enabled=false)
reject "no blob store, no blob settings" "$out" 'blob_storage'
reject "no blob store, no Garage" "$out" 'garage-key'

out=$(render --set garage.enabled=false --set blobSecret=my-s3)
expect "another S3 store is read from the Secret named" "$out" 'name: my-s3'

out=$(render --set 'siteConfig.mail_reply_to=admin@acme.example' --set 'siteConfig.email_sender_name=Acme Co')
expect "the reply address reaches the site config" "$out" 'mail_reply_to'
expect "the sender name reaches the site config" "$out" 'email_sender_name'

[ "$fail" = 0 ] && echo "all ok" || exit 1
