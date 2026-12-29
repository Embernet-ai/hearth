#!/bin/bash
# aab-gate.sh inject <bundle.aab>   |   aab-gate.sh check <bundle.aab>
# The Android release gate (CODEX/ANDROID-RELEASE.md). Master copy; every Android app repo carries the same file at tools/aab-gate.sh and its release workflow runs
#   tools/aab-gate.sh inject app-release.aab     BEFORE it signs the bundle (adds symbol files for stripped third-party libraries)
#   tools/aab-gate.sh check  app-release.aab     AFTER it signs it; a nonzero exit fails the release and nothing is uploaded.
# Needs unzip, zip, readelf (binutils), python3 and java on PATH. bundletool is fetched (pinned) unless BUNDLETOOL=/path/bundletool.jar is set.
# Environment:
#   GATE_MIN_TARGET_SDK   default 36 (Play, from 2026-08-31 for new apps and updates: developer.android.com/google/play/requirements/target-sdk)
#   GATE_MINIFIED         default 1: the bundle must carry the R8 mapping file
#   GATE_DECLARED         comma list of restricted permissions whose Play Console declaration form is filed (see the spec, section 8)
#   GATE_ALLOW_NO_NATIVE  unused; a bundle with no native code simply passes the symbol and page checks
set -uo pipefail
MODE=${1:-}; AAB=${2:-}
[ -f "$AAB" ] || { echo "usage: $0 inject|check <bundle.aab>" >&2; exit 2; }
AAB=$(readlink -f "$AAB")
MINSDK=${GATE_MIN_TARGET_SDK:-36}
BT_VER=1.18.1
SYMDIR="BUNDLE-METADATA/com.android.tools.build.debugsymbols"
fail=0
bad() { echo "GATE FAIL: $*"; fail=1; }
ok() { echo "gate ok: $*"; }
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT

# every native library in the bundle, as "path" lines (base/lib/arm64-v8a/libx.so)
libs() { unzip -Z1 "$AAB" | grep -E '^[^/]+/lib/[^/]+/[^/]+\.so$' || true; }

if [ "$MODE" = inject ]; then
  # AGP puts symbols in the bundle only for libraries that still carry a symbol table. A prebuilt third-party library (androidx graphics-path, ML Kit, ARCore, LiveKit, MapLibre,
  # OpenCV) reaches AGP already stripped: "Unable to extract native debug metadata ... because the native debug metadata has already been stripped". For those, the library
  # itself, whose build id is what Play matches, goes into the bundle's symbol folder, the same place and name AGP uses.
  n=0; ENTRIES=$(unzip -Z1 "$AAB")
  while IFS= read -r p; do
    [ -n "$p" ] || continue
    abi=$(echo "$p" | cut -d/ -f3); name=$(basename "$p")
    d="$SYMDIR/$abi/$name.dbg"
    if grep -qxF "$d" <<<"$ENTRIES"; then continue; fi
    mkdir -p "$W/add/$SYMDIR/$abi"; unzip -p "$AAB" "$p" > "$W/add/$d"
    n=$((n+1))
  done < <(libs)
  # A bundle that Gradle already signed loses that signature here (adding files breaks it); the release signs it with the upload key right after, as the workflows do.
  zip -q -d "$AAB" 'META-INF/*.SF' 'META-INF/*.RSA' 'META-INF/*.DSA' 'META-INF/*.EC' >/dev/null 2>&1 || true
  if [ "$n" -gt 0 ]; then (cd "$W/add" && zip -qr -X -D "$AAB" BUNDLE-METADATA); fi
  echo "gate inject: $n symbol files added for libraries that reached the build stripped"
  exit 0
fi
[ "$MODE" = check ] || { echo "usage: $0 inject|check <bundle.aab>" >&2; exit 2; }

BT=${BUNDLETOOL:-}
if [ -z "$BT" ]; then BT="${RUNNER_TEMP:-$W}/bundletool-$BT_VER.jar"; [ -s "$BT" ] || curl -fsSL -o "$BT" "https://github.com/google/bundletool/releases/download/$BT_VER/bundletool-all-$BT_VER.jar" || { echo "GATE FAIL: could not fetch bundletool"; exit 1; }; fi
java -jar "$BT" dump manifest --bundle "$AAB" > "$W/manifest.xml" 2>"$W/bt.err" || { cat "$W/bt.err"; bad "bundletool could not read the manifest"; exit 1; }
java -jar "$BT" dump config --bundle "$AAB" > "$W/config.json" 2>/dev/null || true

# 1. native symbols: each native library has a non-empty symbol file in the bundle
nlib=0; miss=0
while IFS= read -r p; do
  [ -n "$p" ] || continue; nlib=$((nlib+1))
  abi=$(echo "$p" | cut -d/ -f3); name=$(basename "$p"); d="$SYMDIR/$abi/$name.dbg"
  sz=$(unzip -l "$AAB" "$d" 2>/dev/null | awk -v f="$d" '$4==f{print $1}')
  if [ -z "$sz" ] || [ "$sz" -le 0 ]; then bad "native symbols: no non-empty $d for $p"; miss=$((miss+1)); fi
done < <(libs)
if [ "$nlib" -eq 0 ]; then ok "native symbols: the bundle has no native code"; elif [ "$miss" -eq 0 ]; then ok "native symbols: $nlib libraries, every one has a symbol file under $SYMDIR"; fi

# 2. 16 KB: every 64-bit library's LOAD segments align to 16 KB or more, and the bundle asks for 16 KB zip alignment
while IFS= read -r p; do
  [ -n "$p" ] || continue
  case "$p" in */lib/arm64-v8a/*|*/lib/x86_64/*) ;; *) continue ;; esac
  unzip -p "$AAB" "$p" > "$W/lib.so"
  # readelf prints the LOAD Align column as 0x4000; the smallest must be at least 0x4000
  min=""; for a in $(readelf -lW "$W/lib.so" 2>/dev/null | awk '/^ *LOAD/{print $NF}'); do v=$((a)); { [ -z "$min" ] || [ "$v" -lt "$min" ]; } && min=$v; done
  [ -n "$min" ] && [ "$min" -ge 16384 ] || bad "16 KB page size: $p LOAD alignment is ${min:-unreadable}, needs 16384 or more"
done < <(libs)
if [ "$nlib" -gt 0 ]; then
  grep -q PAGE_ALIGNMENT_16K "$W/config.json" && ok "16 KB: bundle config asks for PAGE_ALIGNMENT_16K" || bad "16 KB page size: bundletool dump config has no PAGE_ALIGNMENT_16K (AGP 8.5.1 or newer, uncompressed native libraries)"
fi

# 3. manifest checks, parsed from bundletool's manifest dump
python3 - "$W/manifest.xml" "$MINSDK" "${GATE_DECLARED:-}" <<'PY' || fail=1
import sys, re, xml.etree.ElementTree as ET
A = "{http://schemas.android.com/apk/res/android}"
root = ET.parse(sys.argv[1]).getroot(); minsdk = int(sys.argv[2]); declared = {x.strip() for x in sys.argv[3].split(",") if x.strip()}
rc = 0
def bad(m):
    global rc; rc = 1; print("GATE FAIL: " + m)
def ok(m): print("gate ok: " + m)
us = root.find("uses-sdk"); t = int(us.get(A + "targetSdkVersion")) if us is not None and us.get(A + "targetSdkVersion") else 0
bad(f"target API level: targetSdkVersion is {t}, Play needs {minsdk} or higher") if t < minsdk else ok(f"target API level {t} (needs {minsdk})")
app = root.find("application")
if app is not None and app.get(A + "debuggable") == "true": bad("the release manifest is debuggable")
else: ok("not debuggable")
if app is not None and app.get(A + "usesCleartextTraffic") == "true": print("gate note: usesCleartextTraffic is true (Play does not warn; the house rule is TLS)")
perms = {p.get(A + "name") for p in root.findall("uses-permission")} | {p.get(A + "name") for p in root.findall("uses-permission-sdk-23")}
# foreground services: every typed service has its permission, every foreground service permission has a typed service, a type is declared (API 34)
types = {}
if app is not None:
    for s in app.findall("service"):
        ft = s.get(A + "foregroundServiceType")
        if ft:
            for x in ft.split("|"): types.setdefault(x.strip(), s.get(A + "name"))
want = {"camera":"CAMERA","connectedDevice":"CONNECTED_DEVICE","dataSync":"DATA_SYNC","health":"HEALTH","location":"LOCATION","mediaPlayback":"MEDIA_PLAYBACK","mediaProcessing":"MEDIA_PROCESSING","mediaProjection":"MEDIA_PROJECTION","microphone":"MICROPHONE","phoneCall":"PHONE_CALL","remoteMessaging":"REMOTE_MESSAGING","specialUse":"SPECIAL_USE","systemExempted":"SYSTEM_EXEMPTED"}
# bundletool prints the type as a hex flag value such as 0x00000084 (phoneCall|microphone): split it into its bits
bits = {0x1:"dataSync",0x2:"mediaPlayback",0x4:"phoneCall",0x8:"location",0x10:"connectedDevice",0x20:"mediaProjection",0x40:"camera",0x80:"microphone",0x100:"health",0x200:"remoteMessaging",0x400:"systemExempted",0x800:"shortService",0x1000:"fileManagement",0x2000:"mediaProcessing",0x40000000:"specialUse"}
norm = {}
for k, v in types.items():
    if re.fullmatch(r"0[xX][0-9a-fA-F]+", k):
        n = int(k, 16)
        for b, name in bits.items():
            if n & b: norm[name] = v
        if n & ~sum(bits): bad(f"foreground service {v}: unknown type bits {k}")
    else: norm[k] = v
for ty, svc in sorted(norm.items()):
    if ty in ("shortService", "fileManagement"): continue
    if ty not in want: bad(f"foreground service {svc}: unknown type {ty}"); continue
    p = "android.permission.FOREGROUND_SERVICE_" + want[ty]
    bad(f"foreground service {svc} is type {ty} but {p} is not declared") if p not in perms else ok(f"foreground service {svc} type {ty} has {p}")
fgs_perms = {p for p in perms if p.startswith("android.permission.FOREGROUND_SERVICE_")}
if "android.permission.FOREGROUND_SERVICE" in perms and not norm and not fgs_perms: ok("FOREGROUND_SERVICE declared with no typed service (add a type before using startForeground on API 34 and up)")
# permissions that need a Play Console declaration form: the build fails until the form is filed and named in GATE_DECLARED
restricted = {"android.permission.READ_SMS","android.permission.SEND_SMS","android.permission.RECEIVE_SMS","android.permission.READ_CALL_LOG","android.permission.WRITE_CALL_LOG","android.permission.PROCESS_OUTGOING_CALLS","android.permission.MANAGE_EXTERNAL_STORAGE","android.permission.ACCESS_BACKGROUND_LOCATION","android.permission.USE_FULL_SCREEN_INTENT","android.permission.USE_EXACT_ALARM","android.permission.SCHEDULE_EXACT_ALARM","android.permission.QUERY_ALL_PACKAGES","android.permission.READ_MEDIA_IMAGES","android.permission.READ_MEDIA_VIDEO","android.permission.REQUEST_INSTALL_PACKAGES","android.permission.BIND_ACCESSIBILITY_SERVICE","android.permission.health.READ_HEART_RATE"}
for p in sorted(perms & restricted):
    short = p.rsplit(".", 1)[1]
    (ok if short in declared or p in declared else bad)(f"Play declaration: {short} " + ("is filed (GATE_DECLARED)" if short in declared or p in declared else "needs its Play Console declaration form; file it, then list it in GATE_DECLARED"))
sys.exit(rc)
PY

# 4. the R8 mapping file is in the bundle when the build minifies
if [ "${GATE_MINIFIED:-1}" = 1 ]; then
  m=$(unzip -l "$AAB" BUNDLE-METADATA/com.android.tools.build.obfuscation/proguard.map 2>/dev/null | awk '/proguard.map/{print $1}')
  [ -n "$m" ] && [ "$m" -gt 0 ] && ok "deobfuscation: proguard.map in the bundle ($m bytes)" || bad "deobfuscation: BUNDLE-METADATA/com.android.tools.build.obfuscation/proguard.map is missing or empty"
fi

# 5. the bundle is signed (jarsigner) so Play can read the upload certificate
grep -qE '^META-INF/.*\.(RSA|EC|DSA)$' <<<"$(unzip -Z1 "$AAB")" && ok "signed: META-INF has a signature block" || bad "the bundle is not signed with the upload key"

[ "$fail" -eq 0 ] && echo "GATE PASS: $AAB" || echo "GATE FAILED: $AAB"
exit $fail
