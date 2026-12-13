#!/usr/bin/env bash
# Shows verify-chart-index.sh doing its three jobs against a real HTTP server (python's) standing in for GitHub Pages:
#   1. a version that is served passes at once, and asks for no rebuild;
#   2. a version that is not served until a rebuild is asked for passes after that one rebuild;
#   3. a version that never appears fails the run, after exactly one rebuild request.
set -euo pipefail
cd "$(dirname "$0")/.."

dir=$(mktemp -d)
port=$((20000 + RANDOM % 20000))
trap 'kill "$srv" 2>/dev/null || true; rm -rf "$dir"' EXIT
mkdir -p "$dir/site"
python3 -m http.server "$port" --bind 127.0.0.1 --directory "$dir/site" >/dev/null 2>&1 &
srv=$!
for _ in $(seq 1 50); do curl -s -o /dev/null "http://127.0.0.1:$port/" && break; sleep 0.1; done

publish() { # version: the two packages and the index entries, the way Pages would serve them
  : > "$dir/site/hearth-$1.tgz"; : > "$dir/site/hearth-private-ai-$1.tgz"; : > "$dir/site/hearth-$1.tgz.sig"; : > "$dir/site/hearth-private-ai-$1.tgz.sig"
  printf 'entries:\n  hearth:\n  - apiVersion: v2\n    version: %s\n  hearth-private-ai:\n  - apiVersion: v2\n    version: %s\n' "$1" "$1" > "$dir/site/index.yaml"
}
run() { PAGES_BASE="http://127.0.0.1:$port" WAIT=2 STEP=1 REBUILD_CMD="echo rebuild >> $dir/rebuilds; $2" bash scripts/verify-chart-index.sh "$1" 2>&1; }
fail=0
check() { if [ "$2" = "$3" ]; then echo "ok: $1"; else echo "FAIL: $1 (got $2, wanted $3)"; fail=1; fi; }

# 1. served
publish 9.9.1; : > "$dir/rebuilds"
run v9.9.1 true >/dev/null && rc=0 || rc=$?
check "a served version passes" "$rc" 0
check "and asks for no rebuild" "$(wc -l < "$dir/rebuilds" | tr -d ' ')" 0

# 2. appears only after the rebuild is asked for
: > "$dir/rebuilds"
run 9.9.2 "touch $dir/site/hearth-9.9.2.tgz $dir/site/hearth-private-ai-9.9.2.tgz $dir/site/hearth-9.9.2.tgz.sig $dir/site/hearth-private-ai-9.9.2.tgz.sig; printf 'entries:\n  hearth:\n  - apiVersion: v2\n    version: 9.9.2\n  hearth-private-ai:\n  - apiVersion: v2\n    version: 9.9.2\n' > $dir/site/index.yaml" >/dev/null && rc=0 || rc=$?
check "a version served only after a rebuild passes" "$rc" 0
check "with one rebuild request" "$(wc -l < "$dir/rebuilds" | tr -d ' ')" 1

# 3. never appears
: > "$dir/rebuilds"
out=$(run 9.9.3 true) && rc=0 || rc=$?
check "a version that never appears fails the run" "$rc" 1
check "after one rebuild request" "$(wc -l < "$dir/rebuilds" | tr -d ' ')" 1
if grep -q "still not served after a Pages rebuild" <<<"$out"; then echo "ok: it says so loudly"; else echo "FAIL: no loud error"; fail=1; fi

# a version whose packages are served but whose Store signatures are not is not served either
publish 9.9.5; rm -f "$dir/site/hearth-private-ai-9.9.5.tgz.sig"
run 9.9.5 true >/dev/null && rc=0 || rc=$?
check "a missing Store signature is not served" "$rc" 1

# only one of the two packages served is not served
: > "$dir/site/hearth-9.9.4.tgz"; printf 'entries:\n  hearth:\n  - apiVersion: v2\n    version: 9.9.4\n' > "$dir/site/index.yaml"
run 9.9.4 true >/dev/null && rc=0 || rc=$?
check "one package of the two is not enough" "$rc" 1

exit $fail
