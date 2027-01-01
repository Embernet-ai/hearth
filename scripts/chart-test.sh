#!/usr/bin/env bash
# Renders the chart in the ways a person hosting Hearth themselves will use it, and
# checks that what they set arrives in the pod. Needs helm, nothing else.
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/charts/hearth
fail=0

render() { helm template hearth "$chart" -n hearth "$@" 2>&1; }
expect() { # name, text, pattern
  if grep -q -E -- "$3" <<<"$2"; then echo "ok: $1"; else echo "FAIL: $1 (wanted /$3/)"; fail=1; fi
}
reject() {
  if grep -q -E -- "$3" <<<"$2"; then echo "FAIL: $1 (did not want /$3/)"; fail=1; else echo "ok: $1"; fi
}

out=$(render)
expect "bundled postgres is the default" "$out" 'name: hearth-postgres|kind: StatefulSet'
expect "the default database URL points at the bundled server" "$out" 'sslmode=disable'

expect "the app has a writable /tmp on its read-only root filesystem, so an upload can be spooled" "$out" 'mountPath: /tmp'
expect "that /tmp is an emptyDir" "$out" 'name: tmp'

# An upgrade never leaves Hearth without a pod: the new one starts beside the old, the old keeps serving until the new has been Ready a while,
# and the old one waits for the ingress to move on before it drains (2.56.44 found rolling this way only by Kubernetes' rounding).
app=$(render | awk 'BEGIN{RS="\n---\n"} /kind: Deployment/ && /component: app/')
expect "the roll surges one new pod" "$app" 'maxSurge: 1'
expect "the roll never takes the old pod before the new is Ready" "$app" 'maxUnavailable: 0'
expect "the new pod stays Ready a while before the old one goes" "$app" 'minReadySeconds: 10'
expect "the old pod waits for the ingress to move on" "$app" 'seconds: 10'
expect "the grace period covers the wait and the drain" "$app" 'terminationGracePeriodSeconds: 45'
reject "a chart that turns the wait off renders no preStop" "$(render --set rollout.preStopSeconds=0 | awk 'BEGIN{RS="\n---\n"} /kind: Deployment/ && /component: app/')" 'preStop:'

# A backup volume that cannot be attached must never hold an app upgrade: the first volume's bind Job is a plain release object, not a hook that blocks
# the upgrade until it ends (hearth.fireballz.ai 2026-12-31: a Cinder attachment stuck deleting failed the 2.56.108 upgrade on this hook).
bind=$(render | awk 'BEGIN{RS="\n---\n"} /kind: Job/ && /name: hearth-backup-bind/')
expect "the backup volume's first-use Job is rendered" "$bind" 'name: hearth-backup-bind-r'
reject "that Job is not a hook, so a stuck mount cannot block an upgrade" "$bind" 'helm.sh/hook'
expect "that Job clears itself a day after it ends" "$bind" 'ttlSecondsAfterFinished: 86400'
expect "the second volume's bind Job clears itself too" "$(render --set backup.second.enabled=true | awk 'BEGIN{RS="\n---\n"} /kind: Job/ && /name: hearth-backup-second-bind-r/')" 'ttlSecondsAfterFinished: 86400'
expect "that Job gives up on its own" "$bind" 'activeDeadlineSeconds: 240'
reject "no hook in the chart waits on the backup volume" "$(render | grep -B8 -A20 'helm.sh/hook' | grep -E 'claimName: hearth-backups')" 'claimName'

# The backups claim: empty renders the chart's own, a named claim replaces it everywhere and the chart stops making one.
reject "the default backup claim is still the chart's own" "$(render | awk 'BEGIN{RS="\n---\n"} /kind: CronJob/ && /component: backup/')" 'claimName: moved-backups'
named=$(render --set backup.persistence.existingClaim=moved-backups)
expect "a named backups claim reaches the nightly job" "$(awk 'BEGIN{RS="\n---\n"} /kind: CronJob/ && /component: backup/' <<<"$named")" 'claimName: moved-backups'
expect "a named backups claim reaches the bind job" "$(awk 'BEGIN{RS="\n---\n"} /name: hearth-backup-bind-r/' <<<"$named")" 'claimName: moved-backups'
reject "a named backups claim means the chart makes no claim of its own" "$(awk 'BEGIN{RS="\n---\n"} /kind: PersistentVolumeClaim/ && /name: hearth-backups$/' <<<"$named")" 'PersistentVolumeClaim'
expect "the default still makes the chart's claim" "$(render | awk 'BEGIN{RS="\n---\n"} /kind: PersistentVolumeClaim/')" 'name: hearth-backups$'

# The backup pods take their own placement, so a node whose volume attachment is stuck cannot keep the nightly from running.
placed=$(render --set backup.nodeSelector.kubernetes\\.io/hostname=embernet003 --set backup.second.enabled=true)
for k in 'kind: CronJob' 'name: hearth-backup-bind-r' 'name: hearth-backup-second-bind-r'; do
  blk=$(awk -v k="$k" 'BEGIN{RS="\n---\n"} index($0,k) && /component: backup/' <<<"$placed")
  expect "a backup pod with $k takes backup.nodeSelector" "$blk" 'kubernetes.io/hostname: embernet003'
done
reject "the app does not take the backup placement" "$(awk 'BEGIN{RS="\n---\n"} /kind: Deployment/ && /component: app/' <<<"$placed")" 'embernet003'
reject "an unset backup placement adds nothing" "$(render | awk 'BEGIN{RS="\n---\n"} /kind: CronJob/ && /component: backup/')" 'nodeSelector'

out=$(render --set postgresPasswordSecret=pg-only --set crmSync.enabled=true --set mauticSync.enabled=true --set groupsSync.enabled=true)
expect "a separate password Secret is read by the app and every job" "$out" 'name: pg-only'
[ "$(grep -c 'name: pg-only' <<<"$out")" -ge 5 ] && echo "ok: every reader uses it" || { echo "FAIL: only some readers use the separate password Secret"; fail=1; }
expect "a new install can point Postgres at it too" "$(render --set postgresPasswordSecret=pg-only --set postgresql.passwordSecret=pg-only)" 'name: pg-only'
reject "an existing database's StatefulSet does not change when only the app's Secret does" "$(render --set postgresPasswordSecret=pg-only | awk 'BEGIN{RS="\n---\n"} /kind: StatefulSet/ && /component: postgres/')" 'pg-only'
reject "the default reads no separate password Secret" "$(render)" 'pg-only'

out=$(render --set postgresql.enabled=false --set externalDatabase.host=db.example.com --set externalDatabase.sslmode=verify-full)
expect "external host reaches the URL" "$out" '@db.example.com:5432/hearth\?sslmode=verify-full'
expect "the pod waits for the external host" "$out" 'nc -z db.example.com 5432'
reject "no bundled postgres is rendered" "$out" 'component: postgres'

out=$(render --set postgresql.enabled=false --set externalDatabase.dsnKey=DATABASE_DSN)
expect "a DSN is read from the secret" "$out" 'key: DATABASE_DSN'
reject "a DSN means no wait on a made-up host" "$out" 'nc -z'

out=$(render --set oidc.enabled=true --set oidc.issuer=https://vord.example/realms/embernet --set oidc.requiredOrganization=acme --set bootstrap.org="Acme Co" --set bootstrap.ownerEmail=boss@acme.example)
expect "a required Organization reaches the pod" "$out" 'HEARTH_OIDC_REQUIRED_ORG'
expect "a bootstrap owner reaches the pod" "$out" 'HEARTH_BOOTSTRAP_OWNER_EMAIL'
reject "no Organization and no bootstrap owner by default" "$(render)" 'HEARTH_OIDC_REQUIRED_ORG|HEARTH_BOOTSTRAP'
if render --set bootstrap.ownerEmail=boss@acme.example >/dev/null 2>&1; then
  echo "FAIL: an owner with no organization name should not render"; fail=1
else
  echo "ok: an owner with no organization name refuses to render"
fi

if render --set postgresql.enabled=false >/dev/null 2>&1; then
  echo "FAIL: turning off postgres without saying where it is should not render"; fail=1
else
  echo "ok: no database and no address refuses to render"
fi

out=$(render --set s3.endpoint=objects.example.com:443 --set s3.region=eu-central-1 --set s3.useSSL=true --set s3.pathStyle=true)
expect "s3 endpoint" "$out" 'value: "objects.example.com:443"'
expect "s3 region" "$out" 'HEARTH_S3_REGION'
expect "s3 tls" "$out" 'HEARTH_S3_USE_SSL'
expect "s3 path style" "$out" 'HEARTH_S3_PATH_STYLE'

out=$(render)
expect "the default object store is Garage" "$out" 'HEARTH_STORAGE_BACKEND'
expect "the default points at the bundled Garage" "$out" 'hearth-garage:3900'
reject "a default render runs no MinIO" "$out" 'component: minio'

out=$(render --set s3.backend=azure --set azure.account=acct)
expect "azure names its account" "$out" 'HEARTH_AZURE_ACCOUNT'
expect "azure reads its key from the Secret" "$out" 'key: AZURE_STORAGE_KEY'
reject "azure sets no S3 endpoint" "$out" 'HEARTH_S3_ENDPOINT'
if render --set s3.backend=azure >/dev/null 2>&1; then echo "FAIL: azure with no account should not render"; fail=1; else echo "ok: azure with no account refuses to render"; fi

out=$(render --set s3.backend=gcs --set gcs.bucket=files --set gcs.credentialsKey=GCS_KEY --set garage.enabled=false)
expect "gcs names its bucket" "$out" 'HEARTH_STORAGE_BUCKET'
expect "gcs reads its service account key from the Secret" "$out" 'key: GCS_KEY'
reject "gcs sets no S3 endpoint" "$out" 'HEARTH_S3_ENDPOINT'
out=$(render --set s3.backend=gcs --set gcs.bucket=files --set garage.enabled=false)
reject "gcs with application default credentials reads no key" "$out" 'HEARTH_GCS_CREDENTIALS_JSON'

out=$(render --set s3.backend=s3 --set s3.endpoint=objects.example.com:443)
expect "any S3 API says s3" "$out" 'value: "s3"'
if render --set s3.backend=s3 >/dev/null 2>&1; then echo "FAIL: s3 with no endpoint should not render"; fail=1; else echo "ok: s3 with no endpoint refuses to render"; fi

out=$(render --set mail.smtp.host=smtp.example.com:587 --set mail.smtp.from=hearth@example.com --set mail.smtp.username=hearth)
expect "smtp host" "$out" 'HEARTH_SMTP_HOST'
expect "smtp password from the secret" "$out" 'key: SMTP_PASSWORD'

out=$(render --set oidc.enabled=true --set oidc.issuer=https://accounts.google.com --set oidc.clientId=abc --set oidc.allowedDomains=example.com)
expect "any oidc issuer" "$out" 'value: "https://accounts.google.com"'

out=$(render)
n=$(grep -c "kind: NetworkPolicy" <<<"$out" || true)
if [ "$n" = "0" ]; then echo "ok: a default render has no NetworkPolicy at all"; else echo "FAIL: a default render has $n NetworkPolicy objects, wanted 0"; fail=1; fi
out=$(render | awk 'BEGIN{RS="\n---\n"} /kind: NetworkPolicy/ && /name: hearth-garage\n/ {print "ingress-policy"}')
reject "the object store has no ingress NetworkPolicy by default" "$out" 'ingress-policy'
out=$(render --set garage.networkPolicy.enabled=true | awk 'BEGIN{RS="\n---\n"} /kind: NetworkPolicy/ && /name: hearth-garage\n/ {print "ingress-policy"}')
expect "and it can be turned on" "$out" 'ingress-policy'

out=$(render --set opensearch.enabled=false)
reject "opensearch is off by default" "$out" 'component: opensearch'

out=$(render --set opensearch.enabled=true)
expect "opensearch reaches the app with single sign-on off" "$out" 'HEARTH_OPENSEARCH_URL'
out=$(render --set opensearch.enabled=true --set oidc.enabled=true --set oidc.issuer=https://idp.example.com --set oidc.clientId=abc --set oidc.allowedDomains=example.com)
expect "opensearch reaches the app with single sign-on on" "$out" 'HEARTH_OPENSEARCH_URL'

out=$(render)
reject "groups sync is off by default" "$out" 'groups-sync'
out=$(render --set groupsSync.enabled=true --set 'groupsSync.mappings[0].group=crew@example.com' --set 'groupsSync.mappings[0].teams[0]=Crew' --set 'groupsSync.protect[0]=boss@example.com' --set groupsSync.audience=//iam/aud --set groupsSync.serviceAccount=sa@example.com --set groupsSync.subject=admin@example.com)
expect "groups sync is a CronJob" "$out" 'name: hearth-groups-sync'
expect "the mapping reaches the pod" "$out" 'crew@example.com'
expect "the protect list reaches the pod" "$out" 'boss@example.com'
expect "removals are off by default" "$out" '"remove": false'
expect "it applies by default" "$out" '- -apply'
expect "the Vord secret comes from a Secret" "$out" 'key: client-secret'
reject "no Google key is mounted or named" "$out" 'GOOGLE_GROUPS_KEY_FILE|private_key'
out=$(render --set groupsSync.enabled=true --set groupsSync.apply=false)
reject "apply false is a dry run" "$out" '- -apply'

# The Garage bootstrap Job tidy: on by default with the bundled Garage, off with it, and it can only list and delete Jobs.
out=$(render)
expect "the Garage Job tidy is on by default" "$out" 'name: hearth-garage-job-tidy'
expect "it can list and delete Jobs and nothing else" "$(awk 'BEGIN{RS="\n---\n"} /kind: Role\n/ && /garage-job-tidy/' <<<"$out")" 'resources: \["jobs"\]'
reject "it never reads a Secret" "$(awk 'BEGIN{RS="\n---\n"} /garage-job-tidy/' <<<"$out")" 'secrets'
reject "no Garage means no tidy" "$(render --set garage.enabled=false)" 'garage-job-tidy'
reject "it can be switched off" "$(render --set garageJobTidy.enabled=false)" 'garage-job-tidy'

# The assistant: off with nothing set, your own endpoint when set, and the Private AI app's when that is on.
reject "the assistant is off by default and no endpoint is set" "$(render)" 'HEARTH_ASSISTANT'
out=$(render --set assistant.baseUrl=http://model.example:11434/v1 --set assistant.model=llama3.1:8b --set assistant.apiKeySecret=ai-key)
expect "your own endpoint reaches the pod" "$out" 'HEARTH_ASSISTANT_BASE_URL'
expect "and its model" "$out" 'value: "llama3.1:8b"'
expect "the API key comes from the Secret you named" "$out" 'name: "ai-key"'
out=$(render --set assistant.privateAi.enabled=true --set assistant.privateAi.service=embernet-private-model-node-011-model)
expect "Hearth with Private AI points at the model app's Service in its own namespace" "$out" 'http://embernet-private-model-node-011-model.hearth.svc.cluster.local:11434/v1'
expect "and uses the key Secret the model app made" "$out" 'name: "embernet-private-model-node-011-model-key"'
expect "and its default model" "$out" 'value: "llama3.1:8b"'
reject "no cloud address is anywhere in the assistant's settings" "$out" 'openai\.com|anthropic|api\.groq|googleapis'
expect "Private AI with no model app to find says what to do" "$(render --set assistant.privateAi.enabled=true 2>&1 || true)" 'needs the Private AI model app'
# The Secret Hearth reads is made for an install that has none (a Store install), and only when asked, with the three keys the pod needs.
hsecret() { awk 'BEGIN{RS="\n---\n"} /kind: Secret/ && /Source: hearth\/templates\/secret.yaml/' <<<"$1"; }
out=$(render)
expect "a Secret for Hearth is made by default" "$(hsecret "$out")" 'name: hearth'
for k in POSTGRES_PASSWORD ENCRYPTION_KEY INBOUND_KEY; do expect "it has $k" "$(hsecret "$out")" "$k"; done
expect "it is kept when the release is removed" "$(hsecret "$out")" 'helm.sh/resource-policy: keep'
reject "no Secret is made when told not to" "$(hsecret "$(render --set secret.create=false)")" 'kind: Secret'
expect "a Secret named for another install is made under that name" "$(hsecret "$(render --set existingSecret=acme-hearth)")" 'name: acme-hearth'
# The pin a Store install gives reaches the bundled Postgres too, so the database sits on the node it was asked for.
out=$(render --set 'nodeSelector.kubernetes\.io/hostname=node-012')
expect "the node pin reaches the bundled Postgres" "$(awk 'BEGIN{RS="\n---\n"} /kind: StatefulSet/ && /component: postgres/' <<<"$out")" 'kubernetes.io/hostname: node-012'
reject "no pin by default" "$(awk 'BEGIN{RS="\n---\n"} /kind: StatefulSet/ && /component: postgres/' <<<"$(render)")" 'nodeSelector'

# The bundled Postgres: a fresh install is named after its release, so two Hearths share a namespace; an upgrade keeps the bare name so no data moves.
out=$(helm template alpha "$chart" -n shared 2>&1)
expect "a fresh install names its Postgres Service after the release" "$out" 'name: alpha-postgres'
expect "and the StatefulSet's serviceName" "$out" 'serviceName: alpha-postgres'
expect "and the app reaches it by that name" "$out" '@alpha-postgres:5432'
reject "a fresh install does not take the bare name" "$out" '^  name: postgres$|@postgres:5432|serviceName: postgres$'
other=$(helm template beta "$chart" -n shared 2>&1)
expect "a second release in the namespace names its own" "$other" 'name: beta-postgres'
reject "two fresh releases never share a Postgres name" "$(comm -12 <(grep -E '^  name: .*postgres' <<<"$out" | sort -u) <(grep -E '^  name: .*postgres' <<<"$other" | sort -u))" 'postgres'
up=$(helm template alpha "$chart" -n shared --is-upgrade 2>&1)
expect "an upgrade keeps the bare Service name, so its volume is found" "$up" '^  name: postgres$'
expect "and the bare serviceName" "$up" 'serviceName: postgres$'
expect "and the app still reaches it as postgres" "$up" '@postgres:5432'
reject "an upgrade never renames to the release" "$up" 'alpha-postgres'
expect "an explicit fullnameOverride still wins" "$(helm template alpha "$chart" -n shared --set postgresql.fullnameOverride=custom-db 2>&1)" 'name: custom-db'

scripts/autoupgrade-test.sh || fail=1

exit $fail
