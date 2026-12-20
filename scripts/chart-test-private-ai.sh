#!/usr/bin/env bash
# Renders the Hearth with Private AI chart and checks what makes it that: the same Hearth chart and image, the Private AI model server beside
# it, and Hearth's assistant pointed at that server. Needs helm and network access to the flux-helm-charts index, which holds the model chart.
set -euo pipefail
cd "$(dirname "$0")/.."
chart=deploy/charts/hearth-private-ai
fail=0

expect() { if grep -q -E -- "$3" <<<"$2"; then echo "ok: $1"; else echo "FAIL: $1 (wanted /$3/)"; fail=1; fi; }
reject() { if grep -q -E -- "$3" <<<"$2"; then echo "FAIL: $1 (did not want /$3/)"; fail=1; else echo "ok: $1"; fi; }

helm repo add embernet-flux https://embernet-ai.github.io/flux-helm-charts/ >/dev/null 2>&1 || true
helm repo update embernet-flux >/dev/null 2>&1 || true
helm dependency build "$chart" >/dev/null
helm lint "$chart" >/dev/null && echo "ok: lint"

render() { helm template rel "$chart" -n tenant "$@" 2>&1; }

# One number: this chart, the Hearth chart it installs and the dependency line all say the same version.
v=$(sed -n 's/^version: *//p' "$chart/Chart.yaml" | head -n1)
hv=$(sed -n 's/^version: *//p' deploy/charts/hearth/Chart.yaml | head -n1)
dv=$(awk '/- name: hearth$/{f=1;next} f&&/version:/{print $2; exit}' "$chart/Chart.yaml")
[ "$v" = "$hv" ] && [ "$v" = "$dv" ] && echo "ok: one version ($v) in both charts and the dependency line" || { echo "FAIL: versions differ: private-ai $v, hearth $hv, dependency $dv"; fail=1; }

out=$(render)
expect "Hearth's assistant points at the model server's fixed Service in this namespace" "$out" 'http://private-model\.tenant\.svc\.cluster\.local:11434/v1'
expect "Documents draws pictures and reads aloud through the model server's second port" "$out" 'HEARTH_ASSISTANT_MEDIA_BASE_URL'
expect "the picture model is named" "$out" 'value: "flux\.2-klein-4b"'
expect "the speech model is named" "$out" 'value: "kokoros?"'
expect "the media address is the model server's port 8085" "$out" 'http://private-model\.tenant\.svc\.cluster\.local:8085/v1'
expect "the model server serves pictures and speech beside the language model" "$out" 'name: media'
expect "and uses the key Secret the model server makes" "$out" 'name: "private-model-key"'
expect "the model server is installed beside it" "$out" 'name: private-model$'
expect "it asks for a GPU" "$out" 'nvidia\.com/gpu'
expect "Hearth runs the same public image as the Hearth card" "$out" 'ghcr\.io/embernet-ai/hearth-community:'
reject "there is no second Hearth image" "$out" 'image: .*ghcr\.io/embernet-ai/hearth:|hearth-private-ai:|hearth-gpu'
reject "no cloud address in the assistant's settings" "$out" 'openai\.com|api\.anthropic|googleapis'
names=$(grep -E '^kind: Service$' -A3 <<<"$out" | grep -E '^  name:' | sort | uniq -d || true)
[ -z "$names" ] && echo "ok: no two Services share a name" || { echo "FAIL: Services share a name: $names"; fail=1; }

reject "a node with no GPU can run it on the CPU" "$(render --set embernet-private-model.gpu.enabled=false)" 'nvidia\.com/gpu'

exit $fail
