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

# The tenant's own upgrade: on by default, with the namespace's pull credential, the site's name for the health check, and a script that parses and reads an
# image tag out of a chart's values the way the chart ships them.
out=$(render --set siteName=ops-acme.example.net)
expect "an upgrade CronJob is rendered by default" "$out" 'kind: CronJob'
expect "it reads the private image with the namespace's pull credential" "$out" 'secretName: "ghcr-secret"'
web=$(grep -E '^kind: Service$' -B1 -A3 <<<"$out" | grep -o 'name: acme-web' | head -1)
[ -n "$web" ] && expect "the health check asks the web Service this chart makes ($web)" "$out" 'name: SERVICE, value: "acme-web"' || { echo "FAIL: no web Service named acme-web in the render"; fail=1; }
expect "it asks the site by its own name" "$out" 'name: SITE, value: "ops-acme.example.net"'
expect "it stays in this chart's own version range" "$out" 'name: RANGE, value: "<1.0.0"'
reject "it never grants itself cluster-admin" "$out" 'name: cluster-admin'
reject "no upgrade objects when switched off" "$(render --set autoupgrade.enabled=false)" 'acme-autoupgrade'
if bash -n "$chart/files/autoupgrade.sh"; then echo "ok: the upgrade script parses"; else echo "FAIL: the upgrade script has a syntax error"; fail=1; fi
tag=$(printf 'image:\n  repository: ghcr.io/x/emberops\n  tag: "pre-abc12345"   # note\n  pullPolicy: IfNotPresent\nother:\n  tag: no\n' | bash -c "source $chart/files/autoupgrade.sh --source-only; image_tag_of")
[ "$tag" = "pre-abc12345" ] && echo "ok: the image tag is read from a chart's values" || { echo "FAIL: image tag read as '$tag'"; fail=1; }
co=$(render --set company.name="Acme Co" --set company.abbr=ACM --set company.adminEmail=boss@acme.example --set company.adminName="Pat Boss")
expect "the setup Job makes the tenant's own company" "$co" 'name: COMPANY_NAME'
expect "it names the company" "$co" 'value: "Acme Co"'
expect "it gives the company's abbreviation" "$co" 'value: "ACM"'
expect "its first staff account is the tenant admin" "$co" 'value: "boss@acme.example"'
reject "a chart with no company keeps the install script's own defaults" "$out" 'COMPANY_NAME'

cur=$(sed -n 's/^  tag: *//p' "$chart/values.yaml" | head -n1)
[ -n "$cur" ] && echo "ok: this chart names an image tag ($cur)" || { echo "FAIL: this chart names no image tag"; fail=1; }

[ "$fail" = 0 ] && echo "all ok" || exit 1
