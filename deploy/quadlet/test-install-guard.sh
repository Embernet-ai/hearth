#!/usr/bin/env bash
# Proves install.sh's encryption-key guard with a fake podman: a first install makes the key, a re-run keeps it, and a missing key beside an existing data volume is refused
# with nothing made. Run: bash deploy/quadlet/test-install-guard.sh
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
mkdir -p "$T/bin" "$T/state"
cat > "$T/bin/podman" <<'P'
#!/usr/bin/env bash
S="${FAKE_STATE:?}"
case "$1 $2" in
  "secret inspect") [ -e "$S/secret-$3" ] ;;
  "secret create") cat > "$S/secret-$3" ;;
  "volume exists") [ -e "$S/volume-$3" ] ;;
  *) echo "fake podman: $*" >&2; exit 9 ;;
esac
P
chmod +x "$T/bin/podman"
cat > "$T/bin/openssl" <<'O'
#!/usr/bin/env bash
echo "fake-random-key"
O
chmod +x "$T/bin/openssl"
export PATH="$T/bin:$PATH" FAKE_STATE="$T/state"
# shellcheck source=lib-secrets.sh
. "$here/lib-secrets.sh"
fail=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fail=1; }

# 1. first install: no data volume, no key: the key is made
make_encryption_key && [ -s "$T/state/secret-hearth-encryption-key" ] && ok "a first install makes the key" || bad "a first install makes the key"

# 2. re-run: the key is there and is not overwritten
echo original > "$T/state/secret-hearth-encryption-key"
make_encryption_key && [ "$(cat "$T/state/secret-hearth-encryption-key")" = original ] && ok "a re-run keeps the key" || bad "a re-run keeps the key"

# 3. lost key with the data volume present: refused, nothing made
rm -f "$T/state/secret-hearth-encryption-key"; touch "$T/state/volume-hearth-postgres"
if make_encryption_key 2>"$T/err"; then bad "a lost key beside the data volume is refused"; else
  { [ ! -e "$T/state/secret-hearth-encryption-key" ] && grep -q "Restore the podman secret" "$T/err"; } && ok "a lost key beside the data volume is refused, nothing made" || bad "refusal left a key or said nothing"
fi

# 4. upgrade with data and the key still present: unchanged
echo kept > "$T/state/secret-hearth-encryption-key"
make_encryption_key && [ "$(cat "$T/state/secret-hearth-encryption-key")" = kept ] && ok "an install with data and its key is unchanged" || bad "an install with data and its key is unchanged"
exit $fail
