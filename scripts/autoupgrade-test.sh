#!/usr/bin/env bash
# Runs the chart's autoupgrade.sh against a real helm and a local chart repo served on loopback, with `helm list` and the registry answered by stand-ins, and checks
# which chart it picks: a failed release at the newest chart is retried at that chart, a deployed one at the newest chart stays put, and a newer chart
# is still taken. Needs helm, jq and curl.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
tmp=$(mktemp -d); srv=""; trap '[ -n "$srv" ] && kill "$srv" 2>/dev/null; rm -rf "$tmp"' EXIT
real=$(command -v helm); realcurl=$(command -v curl)
mkdir -p "$tmp/bin" "$tmp/repo" "$tmp/c"
for v in 2.56.103 2.56.104; do
  rm -rf "$tmp/c/hearth"; mkdir -p "$tmp/c/hearth/templates"
  printf 'apiVersion: v2\nname: hearth\nversion: %s\nappVersion: %s\n' "$v" "$v" > "$tmp/c/hearth/Chart.yaml"
  : > "$tmp/c/hearth/templates/x.yaml"
  "$real" package "$tmp/c/hearth" -d "$tmp/repo" >/dev/null
done
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
"$real" repo index "$tmp/repo" --url "http://127.0.0.1:$port" >/dev/null
(cd "$tmp/repo" && exec python3 -m http.server "$port" --bind 127.0.0.1 >/dev/null 2>&1) & srv=$!
for _ in $(seq 1 30); do "$realcurl" -fs "http://127.0.0.1:$port/index.yaml" >/dev/null 2>&1 && break; sleep 0.2; done

# helm: `list` answers from $LIST_STATUS and $LIST_CHART, everything else is the real helm. curl: every registry call answers 404, so the run ends
# at "image is not there", after the chart has been chosen.
cat > "$tmp/bin/helm" <<SH
#!/bin/bash
if [ "\$1" = list ]; then printf '[{"name":"hearth","chart":"%s","status":"%s"}]' "\$LIST_CHART" "\$LIST_STATUS"; exit 0; fi
exec "$real" "\$@"
SH
cat > "$tmp/bin/curl" <<'SH'
#!/bin/bash
for a in "$@"; do [ "$a" = "-w" ] && { printf 404; exit 0; }; done
printf '{"token":"t"}'
SH
chmod +x "$tmp/bin/helm" "$tmp/bin/curl"

fail=0
run() { # name, status, installed chart, pattern
  local out
  out=$(PATH="$tmp/bin:$PATH" LIST_STATUS=$2 LIST_CHART=hearth-$3 NS=hearth RELEASE=hearth CHART=hearth REPO_URL="http://127.0.0.1:$port" RANGE="<3.0.0" \
    IMAGE_REPO=ghcr.io/embernet-ai/hearth SERVICE=hearth bash "$root/deploy/charts/hearth/files/autoupgrade.sh" 2>&1 || true)
  if grep -q -E -- "$4" <<<"$out"; then echo "ok: $1"; else echo "FAIL: $1 (wanted /$4/)"; echo "$out" | sed 's/^/    /'; fail=1; fi
}
run "a failed release at the newest chart is retried at that chart" failed 2.56.104 'chart 2.56.104 is out but .*:2.56.104 is not'
run "a deployed release at the newest chart stays put" deployed 2.56.104 'nothing newer in <3.0.0'
run "a failed release below a newer chart takes the newer one" failed 2.56.103 'chart 2.56.104 is out but'
run "a deployed release below a newer chart takes the newer one" deployed 2.56.103 'chart 2.56.104 is out but'
[ "$fail" = 0 ] && echo "all ok" || exit 1
