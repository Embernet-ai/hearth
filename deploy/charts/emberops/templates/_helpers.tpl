{{- define "emberops.name" -}}emberops{{- end -}}
{{- /* The one Frappe site. Empty siteName is a bare install with no host of its own: the site is named for the Service it answers on. */}}
{{- define "emberops.siteName" -}}{{ .Values.siteName | default (printf "%s.%s.svc.cluster.local" .Release.Name .Release.Namespace) }}{{- end -}}
{{- /* The Secret the object store's key lives in: the one the Garage subchart makes for this release, unless another is named. */}}
{{- define "emberops.blobSecret" -}}{{ .Values.blobSecret | default (ternary (printf "%s-garage-key-emberops" .Release.Name) "" .Values.garage.enabled) }}{{- end -}}
{{- /* site_config.json: what was set, plus the blob store settings whenever there is a blob store. */}}
{{- define "emberops.siteConfig" -}}
{{- $c := deepCopy .Values.siteConfig -}}
{{- if include "emberops.blobSecret" . -}}
{{- $_ := set $c "blob_storage" (mergeOverwrite (dict "mode" "write_new" "region" "garage" "path_style" true "private_delivery" "stream" "public_delivery" "stream") (get $c "blob_storage" | default dict)) -}}
{{- end -}}
{{- toJson $c -}}
{{- end -}}
{{- define "emberops.fullname" -}}{{ .Release.Name }}{{- end -}}
{{- define "emberops.labels" -}}
app.kubernetes.io/name: emberops
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- /* The Store stamps the tenant, the app and who deployed it as tenantLabels, so Running Apps and the tenant's own views find the install. */}}
{{- range $k, $v := .Values.tenantLabels }}
{{ $k }}: {{ $v | quote }}
{{- end }}
{{- end -}}
{{- define "emberops.selector" -}}
app.kubernetes.io/name: emberops
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
{{- define "emberops.image" -}}{{ .Values.image.repository }}:{{ required "image.tag is required" .Values.image.tag }}{{- end -}}
{{/* Env shared by every Frappe pod. */}}
{{- define "emberops.env" -}}
- name: SITE_NAME
  value: {{ include "emberops.siteName" . | quote }}
- name: IMAGE_TAG
  value: {{ include "emberops.readytag" . | quote }}
{{- /* The database and Redis are reached by the Service's address, not by name. Kubernetes puts it in every
pod's environment as <SERVICE>_SERVICE_HOST, and $(VAR) below expands it, so a request never waits on a DNS
lookup it can lose. The short name failed now and then ("Name or service not known": 1 in 3000 lookups measured,
and in bursts while a release rolled), and the absolute name did not remove every failure. */}}
{{- $db := upper (replace "-" "_" (printf "%s-mariadb" (include "emberops.fullname" .))) }}
{{- $rd := upper (replace "-" "_" (printf "%s-redis" (include "emberops.fullname" .))) }}
- name: DB_HOST
  value: $({{ $db }}_SERVICE_HOST)
- name: REDIS_CACHE
  value: redis://$({{ $rd }}_SERVICE_HOST):6379/0
- name: REDIS_QUEUE
  value: redis://$({{ $rd }}_SERVICE_HOST):6379/1
- name: REDIS_SOCKETIO
  value: redis://$({{ $rd }}_SERVICE_HOST):6379/2
{{- /* The company the setup wizard makes on a fresh site. Empty leaves the script's own defaults (Fireball's), so the house install is unchanged. */}}
{{- range $k, $v := dict "COMPANY_NAME" .Values.company.name "COMPANY_ABBR" .Values.company.abbr "ADMIN_EMAIL" .Values.company.adminEmail "ADMIN_FULL_NAME" .Values.company.adminName "COUNTRY" .Values.company.country "CURRENCY" .Values.company.currency "TIMEZONE" .Values.company.timezone }}
{{- if $v }}
- name: {{ $k }}
  value: {{ $v | quote }}
{{- end }}
{{- end }}
{{- if .Values.gworkspaceSecret }}
{{- range $k := list "GWORKSPACE_WIF_TOKEN_URL" "GWORKSPACE_WIF_CLIENT_ID" "GWORKSPACE_WIF_CLIENT_SECRET" "GWORKSPACE_WIF_AUDIENCE" "GWORKSPACE_WIF_SERVICE_ACCOUNT" }}
- name: {{ $k }}
  valueFrom: { secretKeyRef: { name: {{ $.Values.gworkspaceSecret }}, key: {{ $k }} } }
{{- end }}
{{- end }}
{{- if include "emberops.blobSecret" . }}
- name: EMBEROPS_BLOB_ACCESS_KEY_ID
  valueFrom: { secretKeyRef: { name: {{ (include "emberops.blobSecret" .) }}, key: AWS_ACCESS_KEY_ID } }
- name: EMBEROPS_BLOB_SECRET_ACCESS_KEY
  valueFrom: { secretKeyRef: { name: {{ (include "emberops.blobSecret" .) }}, key: AWS_SECRET_ACCESS_KEY } }
- name: EMBEROPS_BLOB_ENDPOINT_URL
  valueFrom: { secretKeyRef: { name: {{ (include "emberops.blobSecret" .) }}, key: S3_ENDPOINT } }
- name: EMBEROPS_BLOB_BUCKET
  valueFrom: { secretKeyRef: { name: {{ (include "emberops.blobSecret" .) }}, key: S3_BUCKET } }
- name: EMBEROPS_BLOB_REGION
  valueFrom: { secretKeyRef: { name: {{ (include "emberops.blobSecret" .) }}, key: S3_REGION } }
{{- end }}
{{- end -}}
{{- define "emberops.uns.env" -}}
{{- if .Values.uns.brokerUrl }}
- name: UNS_BROKER_URL
  value: {{ .Values.uns.brokerUrl | quote }}
- name: UNS_TENANT
  value: {{ .Values.uns.tenant | quote }}
- name: UNS_USERNAME
  valueFrom: { secretKeyRef: { name: {{ .Values.uns.secret }}, key: mqtt-username, optional: true } }
- name: UNS_PASSWORD
  valueFrom: { secretKeyRef: { name: {{ .Values.uns.secret }}, key: mqtt-password, optional: true } }
{{- end }}
{{- end -}}
{{- define "emberops.pod" -}}
securityContext: { runAsNonRoot: true, runAsUser: 1000, runAsGroup: 1000, fsGroup: 1000 }
{{- /* A pod's lookups of public names (Vord's keys and token endpoint) stalled for 5 seconds now and then, which is
the parallel A and AAAA lookup race plus ndots 5 search-domain tries. Vord's back-channel logout call gives the
site only a few seconds, so a cold key fetch inside it timed out and the session stayed. */}}
dnsConfig:
  options:
    - { name: single-request-reopen }
    - { name: ndots, value: "2" }
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- /* What the setup Job reads. Its name and the ready marker both move with it: a Job template is immutable, and a pod must wait for the setup that matches ITS settings, not an older one with the same image. */ -}}
{{- define "emberops.setuphash" -}}{{ printf "%s%s%s%s" .Values.image.tag (include "emberops.siteConfig" .) (toJson .Values.serviceUsers) .Chart.Version | sha256sum | trunc 8 }}{{- end -}}
{{- define "emberops.readytag" -}}{{ .Values.image.tag }}-{{ include "emberops.setuphash" . }}{{- end -}}

{{- /* Frappe reads its config, its assets and writes its logs on every request. Over the Longhorn NFS share (ReadWriteMany) one stalled RPC hung every
request on every pod for 60 seconds or more (measured 2026-11-22: reads of common_site_config.json took 339 and 417 seconds). So each pod keeps `sites`
on its own disk: an init step copies the site's config from the share once the setup Job is done, the assets come from the image, logs are local, and only
what must be shared stays on the share: public and private files, locks and the full text search index, mounted as subPaths. No data moves. */ -}}
{{- define "emberops.sites.initContainers" -}}
{{- if .Values.localSites.enabled }}
initContainers:
  - name: localize
    image: {{ include "emberops.image" . }}
    imagePullPolicy: {{ .Values.image.pullPolicy }}
    command: ["/bin/sh", "-ec"]
    args:
      - |
        S=/home/frappe/frappe-bench/shared-sites
        L=/home/frappe/frappe-bench/sites
        R=".emberops-ready-${IMAGE_TAG}"
        until [ -f "$S/$R" ]; do echo "[wait] setup of ${IMAGE_TAG} not finished"; sleep 5; done
        for f in apps.txt apps.json currentsite.txt; do [ -f "$S/$f" ] && cp "$S/$f" "$L/$f"; done
        cp "$S/$R" "$L/$R"
        cp -a /home/frappe/frappe-bench/sites.dist/assets "$L/assets"
        mkdir -p "$L/${SITE_NAME}/logs" "$S/${SITE_NAME}/indexes" "$S/${SITE_NAME}/locks"
        # Frappe makes the encryption key the first time something needs it and writes it to the site's own site_config.json. With a copy per pod that
        # would be a different key on every pod, so it is made here once, on the shared file (under a lock), if the setup left none, and then copied.
        SC="$S/${SITE_NAME}/site_config.json" python3 - <<'PY'
        import base64, fcntl, json, os
        p = os.environ["SC"]
        with open(p + ".lock", "w") as lk:
            fcntl.flock(lk, fcntl.LOCK_EX)
            d = json.load(open(p))
            if not d.get("encryption_key"):
                d["encryption_key"] = base64.urlsafe_b64encode(os.urandom(32)).decode()
                json.dump(d, open(p + ".new", "w"), indent=1)
                os.replace(p + ".new", p)
                print("[encryption_key] made on the shared site_config.json")
        PY
        cp "$S/${SITE_NAME}/site_config.json" "$L/${SITE_NAME}/site_config.json"
        # Frappe keeps assets.json (the hashed file names of the css and js bundles) in the shared cache and clears it on migrate, but a pod still
        # on the previous image serves requests until it is replaced and puts its own old names back, so pages pointed at bundles that no longer
        # exist (404). Every new pod makes the cache hold this image's names, and drops the rendered website pages built from the old ones.
        cat > "$L/common_site_config.json" <<CONF
        {"db_host": "${DB_HOST}", "db_port": ${DB_PORT:-3306}, "redis_cache": "${REDIS_CACHE:-redis://redis:6379/0}", "redis_queue": "${REDIS_QUEUE:-redis://redis:6379/1}", "redis_socketio": "${REDIS_SOCKETIO:-redis://redis:6379/2}", "default_site": "${SITE_NAME}"}
        CONF
        ( cd "$L" && /home/frappe/frappe-bench/env/bin/python - <<'PY'
        import os, frappe, frappe.utils
        from frappe.website.utils import clear_website_cache
        frappe.init(site=os.environ["SITE_NAME"], sites_path=".")
        frappe.cache.delete_value(("assets_json",), shared=True)
        frappe.utils.get_assets_json()
        frappe.connect()
        clear_website_cache()
        print("[assets_json] cache holds this image's bundle names")
        PY
        ) || echo "[assets_json] not refreshed"
        echo "[localized] config and assets are local to this pod; files, locks and the search index stay on the share"
    env:
      {{- include "emberops.env" . | nindent 6 }}
    resources: { requests: { cpu: 50m, memory: 64Mi }, limits: { cpu: "1", memory: 512Mi } }
    volumeMounts:
      - { name: sites, mountPath: /home/frappe/frappe-bench/sites }
      - { name: shared, mountPath: /home/frappe/frappe-bench/shared-sites }
{{- end }}
{{- end -}}
{{- define "emberops.sites.volumeMounts" -}}
{{- if .Values.localSites.enabled }}
- { name: sites, mountPath: /home/frappe/frappe-bench/sites }
{{- range $d := list "public" "private" "locks" "indexes" }}
- { name: shared, mountPath: /home/frappe/frappe-bench/sites/{{ include "emberops.siteName" $ }}/{{ $d }}, subPath: {{ include "emberops.siteName" $ }}/{{ $d }} }
{{- end }}
{{- else }}
- { name: sites, mountPath: /home/frappe/frappe-bench/sites }
{{- end }}
{{- end -}}
{{- define "emberops.sites.volumes" -}}
{{- if .Values.localSites.enabled }}
- name: sites
  emptyDir: { sizeLimit: 2Gi }
- name: shared
  persistentVolumeClaim: { claimName: {{ include "emberops.fullname" . }}-sites }
{{- else }}
- name: sites
  persistentVolumeClaim: { claimName: {{ include "emberops.fullname" . }}-sites }
{{- end }}
{{- end -}}

{{/* Labels on the auto-upgrade's objects. No chart version in them, so an upgrade does not rewrite a cluster-scoped object for a label. */}}
{{- define "emberops.autoupgrade.labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/component: autoupgrade
{{- end }}
