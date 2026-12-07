#!/usr/bin/env bash
# w10-cover-sdwan — real end-to-end coverage for sdwan / iptv / exitpool / tunnel route groups.
#
# Starts a throwaway mgmtd instance on 127.0.0.1:9403 with a temp config and temp
# user file, logs in, and asserts every route registered for these four groups.
#
# Safety: this script never calls a handler that would touch the host.
#   - sdwan/apply is exercised only on its "no mesh configured" gate (400).
#   - tunnel/gre/apply is exercised only with an empty store (applied 0).
#   - tunnel/ipsec/apply is SKIPPED (renders + writes + runs swanctl); declared in report.
#   - exitpool refresh is exercised with enabled=false (no outbound fetch).
# Mutating endpoints use validation branches or create -> readback -> reset closures.
set -u

MGM_PORT="${MGM_PORT:-9403}"
MGM_CONFIG="$(mktemp)"
TMPD="${TMPDIR:-/tmp}"
BIN="${TMPD}/mgmtd-coversdwan-$$"
USERFILE="${TMPD}/users-coversdwan-$$.json"
LOGFILE="${TMPD}/mgmtd-coversdwan-$$.log"
IPSECCONF="${TMPD}/ipsec-coversdwan-$$.conf"
ROOT=/home/jimwong/projects/router-re

cd "$ROOT/mgmtd" || { echo "FAIL: project root not found"; exit 1; }
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$USERFILE"
export MGM_ALLOW_EPHEMERAL_STORE=1
export MGM_IPSEC_CONF="$IPSECCONF"

"$BIN" >"$LOGFILE" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$MGM_CONFIG" "$BIN" "$USERFILE" "$LOGFILE" "$IPSECCONF" \
        "${TMPD}"/cs_* 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for i in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" --max-time 2 "${BASE}/api/v1/ipv6/wan" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat "$LOGFILE"; exit 1; fi

TOKEN=$(curl -s --max-time 5 -X POST "${BASE}/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
chk()  { TOTAL=$((TOTAL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); }
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); SKIPS+=("$1"); }

# GET <path> <outfile> -> prints status code
gget() { curl -s -o "$2" -w "%{http_code}" --max-time 10 -H "$AUTH" "${BASE}$1"; }
# POST <path> <json> <outfile> -> prints status code
gpost() {
  curl -s -o "$3" -w "%{http_code}" --max-time 10 -X POST "${BASE}$1" \
    -H "$AUTH" -H 'Content-Type: application/json' -d "$2"
}

echo "== static route-registration audit (files, not live server) =="
SRC="$ROOT/mgmtd/internal/server"
chk
if grep -q 'GET /api/v1/sdwan/mesh' "$SRC"/*.go &&
   grep -q 'POST /api/v1/sdwan/mesh' "$SRC"/*.go &&
   grep -q 'GET /api/v1/sdwan/plan' "$SRC"/*.go &&
   grep -q 'POST /api/v1/sdwan/apply' "$SRC"/*.go; then
  pass "STATIC sdwan: 4 routes registered"
else fail "STATIC sdwan: route registration missing"; fi

chk
if grep -q 'GET /api/v1/iptv/config' "$SRC"/*.go &&
   grep -q 'POST /api/v1/iptv/config' "$SRC"/*.go &&
   grep -q 'GET /api/v1/iptv/status' "$SRC"/*.go &&
   grep -q 'GET /api/v1/iptv/stream/' "$SRC"/*.go; then
  pass "STATIC iptv: 4 routes registered"
else fail "STATIC iptv: route registration missing"; fi

chk
if grep -q 'GET /api/v1/exitpool"' "$SRC"/*.go &&
   grep -q 'POST /api/v1/exitpool/config' "$SRC"/*.go &&
   grep -q 'POST /api/v1/exitpool/refresh' "$SRC"/*.go &&
   grep -q 'GET /api/v1/exitpool/exits' "$SRC"/*.go &&
   grep -q 'GET /api/v1/exitpool/status' "$SRC"/*.go &&
   grep -q 'GET /api/v1/exitpool/export' "$SRC"/*.go; then
  pass "STATIC exitpool: 6 routes registered (incl. export)"
else fail "STATIC exitpool: route registration missing"; fi

chk
if grep -q 'GET /api/v1/tunnel/gre"' "$SRC"/*.go &&
   grep -q 'POST /api/v1/tunnel/gre"' "$SRC"/*.go &&
   grep -q 'POST /api/v1/tunnel/gre/apply' "$SRC"/*.go &&
   grep -q 'GET /api/v1/tunnel/gre/status' "$SRC"/*.go &&
   grep -q 'GET /api/v1/tunnel/ipsec"' "$SRC"/*.go &&
   grep -q 'POST /api/v1/tunnel/ipsec"' "$SRC"/*.go &&
   grep -q 'POST /api/v1/tunnel/ipsec/apply' "$SRC"/*.go &&
   grep -q 'GET /api/v1/tunnel/ipsec/status' "$SRC"/*.go; then
  pass "STATIC tunnel: 8 routes registered (gre 4 + ipsec 4)"
else fail "STATIC tunnel: route registration missing"; fi

echo "== sdwan (4 routes) =="

# S1 GET /sdwan/mesh — empty store
chk; code=$(gget /api/v1/sdwan/mesh "${TMPD}/cs_s1"); resp=$(cat "${TMPD}/cs_s1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"mesh":null' && echo "$resp" | grep -q '"local"'; then
  pass "S1 GET sdwan/mesh empty -> 200 mesh:null"
else fail "S1 GET sdwan/mesh (code=$code) $resp"; fi

# S2 GET /sdwan/plan — no mesh
chk; code=$(gget /api/v1/sdwan/plan "${TMPD}/cs_s2"); resp=$(cat "${TMPD}/cs_s2")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":false' && echo "$resp" | grep -q 'no mesh configured'; then
  pass "S2 GET sdwan/plan no-mesh -> 200 ok:false"
else fail "S2 GET sdwan/plan (code=$code) $resp"; fi

# S3 POST /sdwan/apply — gate branch: no mesh configured (never reaches gretun/ipsec)
chk; code=$(gpost /api/v1/sdwan/apply '{}' "${TMPD}/cs_s3"); resp=$(cat "${TMPD}/cs_s3")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'no mesh configured'; then
  pass "S3 POST sdwan/apply no-mesh gate -> 400"
else fail "S3 POST sdwan/apply (code=$code) $resp"; fi

# S4 POST /sdwan/mesh — bad json
chk; code=$(gpost /api/v1/sdwan/mesh '{bad' "${TMPD}/cs_s4"); resp=$(cat "${TMPD}/cs_s4")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'invalid json'; then
  pass "S4 POST sdwan/mesh invalid json -> 400"
else fail "S4 POST sdwan/mesh invalid (code=$code) $resp"; fi

# S5 POST /sdwan/mesh — missing mesh name
chk; code=$(gpost /api/v1/sdwan/mesh '{"local":"site-a"}' "${TMPD}/cs_s5"); resp=$(cat "${TMPD}/cs_s5")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'mesh name required'; then
  pass "S5 POST sdwan/mesh missing name -> 400"
else fail "S5 POST sdwan/mesh missing name (code=$code) $resp"; fi

# S6 POST /sdwan/mesh — valid 2-site GRE mesh (store + plan only, no apply)
MESH='{"local":"site-a","mesh":{"name":"e2e-mesh","transport":"gre","sites":[{"name":"site-a","public_ip":"192.0.2.1","subnets":["10.10.1.0/24"],"tunnel_ip":"10.255.0.1"},{"name":"site-b","public_ip":"192.0.2.2","subnets":["10.10.2.0/24"],"tunnel_ip":"10.255.0.2"}]}}'
chk; code=$(gpost /api/v1/sdwan/mesh "$MESH" "${TMPD}/cs_s6"); resp=$(cat "${TMPD}/cs_s6")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true' && echo "$resp" | grep -q '"local":"site-a"'; then
  pass "S6 POST sdwan/mesh valid -> 200 ok:true"
else fail "S6 POST sdwan/mesh valid (code=$code) $resp"; fi

# S7 GET /sdwan/mesh — readback
chk; code=$(gget /api/v1/sdwan/mesh "${TMPD}/cs_s7"); resp=$(cat "${TMPD}/cs_s7")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"e2e-mesh"' && \
   echo "$resp" | grep -q '"name":"site-b"' && echo "$resp" | grep -q '"local":"site-a"'; then
  pass "S7 GET sdwan/mesh readback (e2e-mesh, 2 sites)"
else fail "S7 GET sdwan/mesh readback (code=$code) $resp"; fi

# S8 GET /sdwan/plan — expanded plan for local site
chk; code=$(gget /api/v1/sdwan/plan "${TMPD}/cs_s8"); resp=$(cat "${TMPD}/cs_s8")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true' && \
   echo "$resp" | grep -q '"local":"site-a"' && echo "$resp" | grep -q '"gre":\[' && \
   echo "$resp" | grep -q '"routes":\['; then
  pass "S8 GET sdwan/plan -> ok:true with gre+routes"
else fail "S8 GET sdwan/plan (code=$code) $resp"; fi

echo "== iptv (4 routes) =="

# I1 GET /iptv/config — empty
chk; code=$(gget /api/v1/iptv/config "${TMPD}/cs_i1"); resp=$(cat "${TMPD}/cs_i1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"config"'; then
  pass "I1 GET iptv/config -> 200"
else fail "I1 GET iptv/config (code=$code) $resp"; fi

# I2 GET /iptv/status
chk; code=$(gget /api/v1/iptv/status "${TMPD}/cs_i2"); resp=$(cat "${TMPD}/cs_i2")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"listen"' && echo "$resp" | grep -q '"channels"' && \
   echo "$resp" | grep -q '"relays"'; then
  pass "I2 GET iptv/status -> 200"
else fail "I2 GET iptv/status (code=$code) $resp"; fi

# I3 GET /iptv/stream/{name} — unknown channel (unauthenticated route)
chk; code=$(curl -s -o "${TMPD}/cs_i3" -w "%{http_code}" --max-time 10 "${BASE}/api/v1/iptv/stream/e2e-missing"); resp=$(cat "${TMPD}/cs_i3")
if [ "$code" = "404" ] && echo "$resp" | grep -q 'unknown channel'; then
  pass "I3 GET iptv/stream/unknown -> 404"
else fail "I3 GET iptv/stream/unknown (code=$code) $resp"; fi

# I4 POST /iptv/config — bad json
chk; code=$(gpost /api/v1/iptv/config '{bad' "${TMPD}/cs_i4"); resp=$(cat "${TMPD}/cs_i4")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'invalid json'; then
  pass "I4 POST iptv/config invalid json -> 400"
else fail "I4 POST iptv/config invalid (code=$code) $resp"; fi

# I5 POST /iptv/config — invalid channel (bad group)
chk; code=$(gpost /api/v1/iptv/config '{"channels":[{"name":"e2e_ch","group":"not-an-ip"}]}' "${TMPD}/cs_i5"); resp=$(cat "${TMPD}/cs_i5")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'channels\[0\]'; then
  pass "I5 POST iptv/config bad group -> 400"
else fail "I5 POST iptv/config bad group (code=$code) $resp"; fi

# I6 POST /iptv/config — valid (listen empty => no socket bound, relay lazy)
chk; code=$(gpost /api/v1/iptv/config '{"listen":"","idle_timeout_sec":60,"channels":[{"name":"e2e_ch","group":"239.1.1.1:5000","enabled":false}]}' "${TMPD}/cs_i6"); resp=$(cat "${TMPD}/cs_i6")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true'; then
  pass "I6 POST iptv/config valid -> 200 ok:true"
else fail "I6 POST iptv/config valid (code=$code) $resp"; fi

# I7 GET /iptv/config — readback
chk; code=$(gget /api/v1/iptv/config "${TMPD}/cs_i7"); resp=$(cat "${TMPD}/cs_i7")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"e2e_ch"' && echo "$resp" | grep -q '239.1.1.1:5000'; then
  pass "I7 GET iptv/config readback e2e_ch"
else fail "I7 GET iptv/config readback (code=$code) $resp"; fi

# I8 POST /iptv/config {} reset + GET confirms channel gone (closure)
chk; code=$(gpost /api/v1/iptv/config '{"listen":"","idle_timeout_sec":60,"channels":[]}' "${TMPD}/cs_i8"); resp=$(cat "${TMPD}/cs_i8")
code2=$(gget /api/v1/iptv/config "${TMPD}/cs_i8b"); resp2=$(cat "${TMPD}/cs_i8b")
if [ "$code" = "200" ] && [ "$code2" = "200" ] && ! echo "$resp2" | grep -q 'e2e_ch'; then
  pass "I8 iptv/config reset -> channel reclaimed"
else fail "I8 iptv/config reset (code=$code/$code2) $resp / $resp2"; fi

echo "== exitpool (6 routes) =="

# E1 POST /exitpool/config — bad json (13020)
chk; code=$(gpost /api/v1/exitpool/config '{bad' "${TMPD}/cs_e1"); resp=$(cat "${TMPD}/cs_e1")
if [ "$code" = "400" ] && echo "$resp" | grep -q '13020'; then
  pass "E1 POST exitpool/config invalid json -> 400/13020"
else fail "E1 POST exitpool/config invalid (code=$code) $resp"; fi

# E2 POST /exitpool/config — invalid source_url (13021)
chk; code=$(gpost /api/v1/exitpool/config '{"enabled":false,"source_url":"ftp://bad","refresh_sec":60}' "${TMPD}/cs_e2"); resp=$(cat "${TMPD}/cs_e2")
if [ "$code" = "422" ] && echo "$resp" | grep -q '13021'; then
  pass "E2 POST exitpool/config bad source -> 422/13021"
else fail "E2 POST exitpool/config bad source (code=$code) $resp"; fi

# E3 POST /exitpool/config — disabled, no source, no exits (avoids outbound fetch)
chk; code=$(gpost /api/v1/exitpool/config '{"enabled":false,"source_url":"","refresh_sec":60,"ipv6_enabled":false,"exits":[]}' "${TMPD}/cs_e3"); resp=$(cat "${TMPD}/cs_e3")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":true' && echo "$resp" | grep -q '"count":0'; then
  pass "E3 POST exitpool/config disabled -> 200 applied:true"
else fail "E3 POST exitpool/config disabled (code=$code) $resp"; fi

# E4 GET /exitpool
chk; code=$(gget /api/v1/exitpool "${TMPD}/cs_e4"); resp=$(cat "${TMPD}/cs_e4")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"config"' && echo "$resp" | grep -q '"exits"' && \
   echo "$resp" | grep -q '"count":0' && echo "$resp" | grep -q '"last_fetch"'; then
  pass "E4 GET exitpool -> 200 config+exits+count"
else fail "E4 GET exitpool (code=$code) $resp"; fi

# E5 GET /exitpool/status
chk; code=$(gget /api/v1/exitpool/status "${TMPD}/cs_e5"); resp=$(cat "${TMPD}/cs_e5")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"enabled":false' && echo "$resp" | grep -q '"exit_count":0'; then
  pass "E5 GET exitpool/status -> 200"
else fail "E5 GET exitpool/status (code=$code) $resp"; fi

# E6 GET /exitpool/exits
chk; code=$(gget /api/v1/exitpool/exits "${TMPD}/cs_e6"); resp=$(cat "${TMPD}/cs_e6")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"exits"' && echo "$resp" | grep -q '"count":0'; then
  pass "E6 GET exitpool/exits -> 200 empty"
else fail "E6 GET exitpool/exits (code=$code) $resp"; fi

# E7 POST /exitpool/refresh — disabled => applied without fetch
chk; code=$(gpost /api/v1/exitpool/refresh '{}' "${TMPD}/cs_e7"); resp=$(cat "${TMPD}/cs_e7")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":true'; then
  pass "E7 POST exitpool/refresh disabled -> 200"
else fail "E7 POST exitpool/refresh (code=$code) $resp"; fi

# E8 GET /exitpool/export?format=json
chk; code=$(gget '/api/v1/exitpool/export?format=json' "${TMPD}/cs_e8"); resp=$(cat "${TMPD}/cs_e8")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ipv6_enabled"'; then
  pass "E8 GET exitpool/export json -> 200 Config JSON"
else fail "E8 GET exitpool/export json (code=$code) $resp"; fi

# E9 GET /exitpool/export?format=bogus -> 422/13703
chk; code=$(gget '/api/v1/exitpool/export?format=bogus' "${TMPD}/cs_e9"); resp=$(cat "${TMPD}/cs_e9")
if [ "$code" = "422" ] && echo "$resp" | grep -q '13703'; then
  pass "E9 GET exitpool/export bad format -> 422/13703"
else fail "E9 GET exitpool/export bad format (code=$code) $resp"; fi

# E10 GET /exitpool/export default text
chk; code=$(gget '/api/v1/exitpool/export' "${TMPD}/cs_e10"); resp=$(cat "${TMPD}/cs_e10")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"format":"text"' && echo "$resp" | grep -q '"content"'; then
  pass "E10 GET exitpool/export default -> 200 text"
else fail "E10 GET exitpool/export default (code=$code) $resp"; fi

# E11 POST static exit
chk; code=$(gpost /api/v1/exitpool/config '{"enabled":false,"source_url":"","refresh_sec":60,"ipv6_enabled":false,"exits":[{"name":"e2e-exit","family":"ipv4","kind":"direct","address":"127.0.0.1","exit_ip":"127.0.0.1","enabled":true}]}' "${TMPD}/cs_e11"); resp=$(cat "${TMPD}/cs_e11")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"count":1' && echo "$resp" | grep -q '"name":"e2e-exit"'; then
  pass "E11 POST exitpool/config static exit -> 200 count:1"
else fail "E11 POST exitpool/config static exit (code=$code) $resp"; fi

# E12 GET /exitpool/exits readback
chk; code=$(gget /api/v1/exitpool/exits "${TMPD}/cs_e12"); resp=$(cat "${TMPD}/cs_e12")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"e2e-exit"' && echo "$resp" | grep -q '"count":1'; then
  pass "E12 GET exitpool/exits readback e2e-exit"
else fail "E12 GET exitpool/exits readback (code=$code) $resp"; fi

# E13 reset exits [] + readback count 0 (closure)
chk; code=$(gpost /api/v1/exitpool/config '{"enabled":false,"source_url":"","refresh_sec":60,"ipv6_enabled":false,"exits":[]}' "${TMPD}/cs_e13"); resp=$(cat "${TMPD}/cs_e13")
code2=$(gget /api/v1/exitpool/exits "${TMPD}/cs_e13b"); resp2=$(cat "${TMPD}/cs_e13b")
if [ "$code" = "200" ] && [ "$code2" = "200" ] && echo "$resp2" | grep -q '"count":0' && ! echo "$resp2" | grep -q 'e2e-exit'; then
  pass "E13 exitpool static exit reclaimed"
else fail "E13 exitpool static exit reclaim (code=$code/$code2) $resp / $resp2"; fi

echo "== tunnel (8 routes: gre 4 + ipsec 4) =="

# T1 GET /tunnel/gre
chk; code=$(gget /api/v1/tunnel/gre "${TMPD}/cs_t1"); resp=$(cat "${TMPD}/cs_t1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"tunnels"'; then
  pass "T1 GET tunnel/gre -> 200"
else fail "T1 GET tunnel/gre (code=$code) $resp"; fi

# T2 GET /tunnel/gre/status (no tunnels => no ip link calls)
chk; code=$(gget /api/v1/tunnel/gre/status "${TMPD}/cs_t2"); resp=$(cat "${TMPD}/cs_t2")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"status"'; then
  pass "T2 GET tunnel/gre/status -> 200"
else fail "T2 GET tunnel/gre/status (code=$code) $resp"; fi

# T3 POST /tunnel/gre bad json
chk; code=$(gpost /api/v1/tunnel/gre '{bad' "${TMPD}/cs_t3"); resp=$(cat "${TMPD}/cs_t3")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'invalid json'; then
  pass "T3 POST tunnel/gre invalid json -> 400"
else fail "T3 POST tunnel/gre invalid (code=$code) $resp"; fi

# T4 POST /tunnel/gre invalid tunnel
chk; code=$(gpost /api/v1/tunnel/gre '[{"name":"bad name","remote":"nope"}]' "${TMPD}/cs_t4"); resp=$(cat "${TMPD}/cs_t4")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'tunnels\[0\]'; then
  pass "T4 POST tunnel/gre invalid tunnel -> 400"
else fail "T4 POST tunnel/gre invalid tunnel (code=$code) $resp"; fi

# T5 POST /tunnel/gre valid definition (no kernel apply)
chk; code=$(gpost /api/v1/tunnel/gre '[{"name":"gre-e2e","remote":"192.0.2.10","address":"10.255.0.1/32"}]' "${TMPD}/cs_t5"); resp=$(cat "${TMPD}/cs_t5")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true' && echo "$resp" | grep -q '"name":"gre-e2e"' && echo "$resp" | grep -q '"enabled":true'; then
  pass "T5 POST tunnel/gre valid -> 200 (enabled defaults true)"
else fail "T5 POST tunnel/gre valid (code=$code) $resp"; fi

# T6 GET /tunnel/gre readback
chk; code=$(gget /api/v1/tunnel/gre "${TMPD}/cs_t6"); resp=$(cat "${TMPD}/cs_t6")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"gre-e2e"'; then
  pass "T6 GET tunnel/gre readback gre-e2e"
else fail "T6 GET tunnel/gre readback (code=$code) $resp"; fi

# T7 POST [] reset + readback empty
chk; code=$(gpost /api/v1/tunnel/gre '[]' "${TMPD}/cs_t7"); resp=$(cat "${TMPD}/cs_t7")
code2=$(gget /api/v1/tunnel/gre "${TMPD}/cs_t7b"); resp2=$(cat "${TMPD}/cs_t7b")
if [ "$code" = "200" ] && [ "$code2" = "200" ] && ! echo "$resp2" | grep -q 'gre-e2e'; then
  pass "T7 tunnel/gre reset -> reclaimed"
else fail "T7 tunnel/gre reset (code=$code/$code2) $resp / $resp2"; fi

# T8 POST /tunnel/gre/apply with empty store -> early return, no ip(8) calls
chk; code=$(gpost /api/v1/tunnel/gre/apply '{}' "${TMPD}/cs_t8"); resp=$(cat "${TMPD}/cs_t8")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":0' && echo "$resp" | grep -q '"disabled":0'; then
  pass "T8 POST tunnel/gre/apply empty -> 200 applied:0"
else fail "T8 POST tunnel/gre/apply empty (code=$code) $resp"; fi

# T9 GET /tunnel/ipsec
chk; code=$(gget /api/v1/tunnel/ipsec "${TMPD}/cs_t9"); resp=$(cat "${TMPD}/cs_t9")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"conns"'; then
  pass "T9 GET tunnel/ipsec -> 200"
else fail "T9 GET tunnel/ipsec (code=$code) $resp"; fi

# T10 POST /tunnel/ipsec [] -> explicit-clear guard 422/11022
chk; code=$(gpost /api/v1/tunnel/ipsec '[]' "${TMPD}/cs_t10"); resp=$(cat "${TMPD}/cs_t10")
if [ "$code" = "422" ] && echo "$resp" | grep -q '11022'; then
  pass "T10 POST tunnel/ipsec [] -> 422/11022 empty rejected"
else fail "T10 POST tunnel/ipsec [] (code=$code) $resp"; fi

# T11 POST /tunnel/ipsec bad json -> 400/11023
chk; code=$(gpost /api/v1/tunnel/ipsec '{bad' "${TMPD}/cs_t11"); resp=$(cat "${TMPD}/cs_t11")
if [ "$code" = "400" ] && echo "$resp" | grep -q '11023'; then
  pass "T11 POST tunnel/ipsec invalid json -> 400/11023"
else fail "T11 POST tunnel/ipsec invalid (code=$code) $resp"; fi

# T12 POST /tunnel/ipsec missing traffic selectors
chk; code=$(gpost /api/v1/tunnel/ipsec '[{"name":"ipsec-x","local":"192.0.2.1","remote":"192.0.2.2"}]' "${TMPD}/cs_t12"); resp=$(cat "${TMPD}/cs_t12")
if [ "$code" = "400" ] && echo "$resp" | grep -q 'local_ts and remote_ts'; then
  pass "T12 POST tunnel/ipsec missing ts -> 400"
else fail "T12 POST tunnel/ipsec missing ts (code=$code) $resp"; fi

# T13 POST /tunnel/ipsec valid -> 200, secret must not echo back
chk; code=$(gpost /api/v1/tunnel/ipsec '[{"name":"ipsec-e2e","local":"192.0.2.1","remote":"192.0.2.2","local_ts":["10.10.1.0/24"],"remote_ts":["10.10.2.0/24"],"psk":"e2e-secret-0123"}]' "${TMPD}/cs_t13"); resp=$(cat "${TMPD}/cs_t13")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true' && ! echo "$resp" | grep -q 'e2e-secret-0123'; then
  pass "T13 POST tunnel/ipsec valid -> 200 with PSK redacted"
else fail "T13 POST tunnel/ipsec valid (code=$code) $resp"; fi

# T14 GET /tunnel/ipsec readback (redacted psk)
chk; code=$(gget /api/v1/tunnel/ipsec "${TMPD}/cs_t14"); resp=$(cat "${TMPD}/cs_t14")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"ipsec-e2e"' && \
   echo "$resp" | grep -q '\*\*\*\*\*\*\*\*' && ! echo "$resp" | grep -q 'e2e-secret-0123'; then
  pass "T14 GET tunnel/ipsec readback (psk ********)"
else fail "T14 GET tunnel/ipsec readback (code=$code) $resp"; fi

# T15 POST {"clear":true} + readback empty (closure)
chk; code=$(gpost /api/v1/tunnel/ipsec '{"clear":true}' "${TMPD}/cs_t15"); resp=$(cat "${TMPD}/cs_t15")
code2=$(gget /api/v1/tunnel/ipsec "${TMPD}/cs_t15b"); resp2=$(cat "${TMPD}/cs_t15b")
if [ "$code" = "200" ] && [ "$code2" = "200" ] && ! echo "$resp2" | grep -q 'ipsec-e2e'; then
  pass "T15 tunnel/ipsec clear -> reclaimed"
else fail "T15 tunnel/ipsec clear (code=$code/$code2) $resp / $resp2"; fi

# T16 GET /tunnel/ipsec/status (runs swanctl --list-sas, read-only; may report ok:false)
chk; code=$(gget /api/v1/tunnel/ipsec/status "${TMPD}/cs_t16"); resp=$(cat "${TMPD}/cs_t16")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok"'; then
  pass "T16 GET tunnel/ipsec/status -> 200"
else fail "T16 GET tunnel/ipsec/status (code=$code) $resp"; fi

# Declared skips: endpoints whose only path is a real host-side apply.
skip "TUNNEL_IPSEC_APPLY (POST /api/v1/tunnel/ipsec/apply: renders swanctl config, writes to disk, runs swanctl --load-all -> real host side effect; no validation-only gate branch exists)"
echo "SKIP: tunnel/ipsec/apply not exercised (real config write + swanctl load) -> declared in report"

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
