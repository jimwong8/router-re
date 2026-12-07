#!/usr/bin/env bash
# w13-cover-singles — real end-to-end coverage for 7 single-point mgmtd endpoints.
#
#   GET  /api/v1/logs/categories
#   GET  /api/v1/objects/groups/usage
#   GET  /api/v1/route/current
#   POST /api/v1/multiwan/probe
#   POST /api/v1/radius/test
#   POST /api/v1/users/{username}/password
#   POST /api/v1/tasks/{id}/cancel
#
# Starts a THROWAWAY mgmtd instance on 127.0.0.1:9413 (never touches the
# production instance on :9090). In-memory config store, temp user file, temp
# task store, temp audit/plugin dirs — nothing on the host is written.
#
# Safety:
#   - never calls /api/v1/system/reboot (or any other host-side mutating probe)
#   - route/current only runs `ip -json route show` (read-only)
#   - multiwan/probe uses a member name that exists in no configuration, so the
#     state-flip kernel path (only taken when a known member flips) is not hit
#   - radius/test points at 127.0.0.1:19999 (closed UDP port) — honest failure
#   - users/{username}/password works on a temp user created by the script
#   - tasks/{id}/cancel targets a non-existent id -> honest 409 not-found
set -u

MGM_PORT="${MGM_PORT:-9413}"
TMPD="${TMPDIR:-/tmp}"
BIN="${TMPD}/mgmtd-coversingles-$$"
USERFILE="${TMPD}/users-coversingles-$$.json"
TASKSTORE="${TMPD}/tasks-coversingles-$$.json"
LOGFILE="${TMPD}/mgmtd-coversingles-$$.log"
AUDITLOG="${TMPD}/audit-coversingles-$$.log"
CONFDIR="${TMPD}/conf-coversingles-$$"
PLUGINDIR="${TMPD}/plugins-coversingles-$$"
OUT="${TMPD}/cs_out_$$"
ROOT=/home/jimwong/projects/router-re

mkdir -p "$CONFDIR" "$PLUGINDIR" "$OUT"

cd "$ROOT/mgmtd" || { echo "FAIL: project root not found"; exit 1; }
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR="127.0.0.1:${MGM_PORT}"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$USERFILE"
export MGM_TASK_STORE="$TASKSTORE"
export MGM_AUDIT_LOG="$AUDITLOG"
export MGM_CONFIG_DIR="$CONFDIR"
export MGM_PLUGIN_DIR="$PLUGINDIR"
export MGM_IPSEC_CONF="${CONFDIR}/ipsec.conf"
export MGM_WEBFILTER_CONF="${CONFDIR}/webfilter.conf"
export MGM_WOL_TARGETS="${CONFDIR}/wol.json"
export ROUTER_RE_STATS_HISTORY="${CONFDIR}/stats-history.json"
# empty => in-memory config store (no downgrade, no host writes)
export MGM_CONFIG_FILE=""

"$BIN" >"$LOGFILE" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -rf "$BIN" "$USERFILE" "$TASKSTORE" "$LOGFILE" "$AUDITLOG" \
         "$CONFDIR" "$PLUGINDIR" "$OUT"
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" --max-time 2 "${BASE}/api/v1/logs/categories" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready on ${BASE}"; cat "$LOGFILE"; exit 1; fi

login() { # login <user> <pass> [outfile] -> prints http code
  local u="$1" p="$2" o="${3:-${OUT}/login}"
  curl -s -o "$o" -w "%{http_code}" --max-time 5 -X POST "${BASE}/api/v1/auth/login" \
    -H 'Content-Type: application/json' \
    -d "{\"username\":\"${u}\",\"password\":\"${p}\"}"
}
token_of() { sed -n 's/.*"token":"\([^"]*\)".*/\1/p' "$1"; }

code=$(login admin admin123 "${OUT}/login_admin")
TOKEN=$(token_of "${OUT}/login_admin")
if [ -z "$TOKEN" ]; then echo "FAIL: admin login (code=$code) $(cat "${OUT}/login_admin")"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
chk()  { TOTAL=$((TOTAL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); }
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); SKIPS+=("$1"); }

gget() { curl -s -o "$2" -w "%{http_code}" --max-time 15 -H "$AUTH" "${BASE}$1"; }
gpost() {
  curl -s -o "$3" -w "%{http_code}" --max-time 15 -X POST "${BASE}$1" \
    -H "$AUTH" -H 'Content-Type: application/json' -d "$2"
}
gdel() { curl -s -o "$2" -w "%{http_code}" --max-time 15 -X DELETE -H "$AUTH" "${BASE}$1"; }

echo "== static route-registration audit (source files, not the live 9090 instance) =="
SRC="$ROOT/mgmtd/internal/server"
chk
if grep -q 'GET /api/v1/logs/categories' "$SRC"/*.go &&
   grep -q 'GET /api/v1/objects/groups/usage' "$SRC"/*.go &&
   grep -q 'GET /api/v1/route/current' "$SRC"/*.go &&
   grep -q 'POST /api/v1/multiwan/probe' "$SRC"/*.go &&
   grep -q 'POST /api/v1/radius/test' "$SRC"/*.go &&
   grep -q 'POST /api/v1/users/{username}/password' "$SRC"/*.go &&
   grep -q 'POST /api/v1/tasks/{id}/cancel' "$SRC"/*.go; then
  pass "STATIC 7/7 single-point routes registered in mgmtd/internal/server"
else fail "STATIC: at least one of the 7 routes is not registered"; fi

echo "== 1) GET /api/v1/logs/categories =="
chk; code=$(gget /api/v1/logs/categories "${OUT}/s1"); resp=$(cat "${OUT}/s1")
if [ "$code" = "200" ] && echo "$resp" | grep -qF '"categories":[' && echo "$resp" | grep -qF '"key"'; then
  n=$(echo "$resp" | grep -o '"key"' | wc -l)
  pass "S1 GET logs/categories -> 200, categories[] with ${n} keyed entries"
else fail "S1 GET logs/categories (code=$code) $resp"; fi

echo "== 2) GET /api/v1/objects/groups/usage =="
chk; code=$(gget /api/v1/objects/groups/usage "${OUT}/s2"); resp=$(cat "${OUT}/s2")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"groups":' && echo "$resp" | grep -q '"dangling":'; then
  pass "S2 GET objects/groups/usage -> 200, groups/refs view (empty store)"
else fail "S2 GET objects/groups/usage (code=$code) $resp"; fi

echo "== 3) GET /api/v1/route/current =="
chk; code=$(gget /api/v1/route/current "${OUT}/s3"); resp=$(cat "${OUT}/s3")
if [ "$code" = "200" ] && echo "$resp" | grep -qF '"routes":[' && echo "$resp" | grep -Eq '"count":[0-9]+'; then
  pass "S3 GET route/current -> 200, rows from live 'ip -json route show' ($(echo "$resp" | sed -n 's/.*"count":\([0-9]*\).*/\1/p') rows)"
else fail "S3 GET route/current (code=$code) $resp"; fi

echo "== 4) POST /api/v1/multiwan/probe =="
chk; code=$(gpost /api/v1/multiwan/probe '{bad' "${OUT}/s4"); resp=$(cat "${OUT}/s4")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10367"'; then
  pass "S4a POST multiwan/probe invalid json -> 422/10367"
else fail "S4a POST multiwan/probe invalid json (code=$code) $resp"; fi

chk; code=$(gpost /api/v1/multiwan/probe '{"success":true}' "${OUT}/s4b"); resp=$(cat "${OUT}/s4b")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10368"'; then
  pass "S4b POST multiwan/probe missing member -> 422/10368"
else fail "S4b POST multiwan/probe missing member (code=$code) $resp"; fi

# A member that exists in no config/member list: state machine records the
# failure honestly (up=false + last_error) and the kernel flip path is not taken.
chk; code=$(gpost /api/v1/multiwan/probe '{"member":"e2e-w13-probe","success":false,"error":"unreachable 203.0.113.1:9"}' "${OUT}/s4c"); resp=$(cat "${OUT}/s4c")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"up":false' &&
   echo "$resp" | grep -q '"last_error":"unreachable 203.0.113.1:9"' &&
   echo "$resp" | grep -q '"fail_count":1' &&
   echo "$resp" | grep -q '"usable_count":0'; then
  pass "S4c POST multiwan/probe unreachable -> 200, up=false fail_count=1 (no faked success)"
else fail "S4c POST multiwan/probe unreachable (code=$code) $resp"; fi

echo "== 5) POST /api/v1/radius/test =="
chk; code=$(gpost /api/v1/radius/test '{bad' "${OUT}/s5"); resp=$(cat "${OUT}/s5")
if [ "$code" = "400" ] && echo "$resp" | grep -q '"code":"10007"'; then
  pass "S5a POST radius/test invalid json -> 400/10007"
else fail "S5a POST radius/test invalid json (code=$code) $resp"; fi

chk; code=$(gpost /api/v1/radius/test '{"username":"e2e","password":"x"}' "${OUT}/s5b"); resp=$(cat "${OUT}/s5b")
if [ "$code" = "400" ] && echo "$resp" | grep -q '"code":"10044"' && echo "$resp" | grep -q 'radius not configured'; then
  pass "S5b POST radius/test unconfigured -> 400/10044"
else fail "S5b POST radius/test unconfigured (code=$code) $resp"; fi

# Point RADIUS at a closed loopback UDP port with a 1s timeout.
chk; code=$(gpost /api/v1/radius/config '{"server":"127.0.0.1","port":19999,"secret":"e2e-secret","timeout_sec":1}' "${OUT}/s5c"); resp=$(cat "${OUT}/s5c")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"server":"127.0.0.1"' && echo "$resp" | grep -q '"secret_set":true'; then
  pass "S5c POST radius/config -> 200 (pointed at closed 127.0.0.1:19999)"
else fail "S5c POST radius/config (code=$code) $resp"; fi

chk; code=$(gpost /api/v1/radius/test '{"username":"e2e","password":"e2epass1"}' "${OUT}/s5d"); resp=$(cat "${OUT}/s5d")
if [ "$code" = "500" ] && echo "$resp" | grep -q '"code":"10045"' && echo "$resp" | grep -q 'radius auth failed'; then
  pass "S5d POST radius/test unreachable server -> 500/10045 honest failure (no fabricated accept)"
else fail "S5d POST radius/test unreachable server (code=$code) $resp"; fi

echo "== 6) POST /api/v1/users/{username}/password =="
TMPUSER="w13tmp"
OLDPW="Oldpass123"
NEWPW="Newpass456"
chk; code=$(gpost /api/v1/users "{\"username\":\"${TMPUSER}\",\"password\":\"${OLDPW}\",\"role\":\"viewer\"}" "${OUT}/s6a"); resp=$(cat "${OUT}/s6a")
if [ "$code" = "201" ] && echo "$resp" | grep -q "\"username\":\"${TMPUSER}\"" && ! echo "$resp" | grep -q 'PasswordHash'; then
  pass "S6a POST users -> 201 temp user ${TMPUSER} (no hash echoed)"
else fail "S6a POST users (code=$code) $resp"; fi

chk; code=$(login "$TMPUSER" "$OLDPW" "${OUT}/s6b"); resp=$(cat "${OUT}/s6b"); tok_old=$(token_of "${OUT}/s6b")
if [ "$code" = "200" ] && [ -n "$tok_old" ]; then
  pass "S6b login ${TMPUSER} with initial password -> 200"
else fail "S6b login ${TMPUSER} initial password (code=$code) $resp"; fi

chk; code=$(gpost "/api/v1/users/${TMPUSER}/password" '{"password":"short"}' "${OUT}/s6c"); resp=$(cat "${OUT}/s6c")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10219"'; then
  pass "S6c POST users/{u}/password weak -> 422/10219"
else fail "S6c POST users/{u}/password weak (code=$code) $resp"; fi

chk; code=$(gpost "/api/v1/users/${TMPUSER}/password" "{\"password\":\"${NEWPW}\"}" "${OUT}/s6d"); resp=$(cat "${OUT}/s6d")
if [ "$code" = "200" ] && echo "$resp" | grep -q "\"changed\":\"${TMPUSER}\""; then
  pass "S6d POST users/{u}/password -> 200 changed=${TMPUSER}"
else fail "S6d POST users/{u}/password (code=$code) $resp"; fi

chk; code=$(login "$TMPUSER" "$OLDPW" "${OUT}/s6e"); resp=$(cat "${OUT}/s6e")
if [ "$code" = "401" ] && ! echo "$resp" | grep -q '"token"'; then
  pass "S6e login with OLD password after change -> 401 (old credential dead)"
else fail "S6e login old password after change (code=$code) $resp"; fi

chk; code=$(login "$TMPUSER" "$NEWPW" "${OUT}/s6f"); resp=$(cat "${OUT}/s6f"); tok_new=$(token_of "${OUT}/s6f")
if [ "$code" = "200" ] && [ -n "$tok_new" ] && [ "$tok_new" != "$tok_old" ]; then
  pass "S6f login with NEW password -> 200 (new credential live)"
else fail "S6f login new password (code=$code) $resp"; fi

chk; code=$(gpost "/api/v1/users/w13-ghost-user/password" '{"password":"Whatever123"}' "${OUT}/s6g"); resp=$(cat "${OUT}/s6g")
if [ "$code" = "409" ] && echo "$resp" | grep -q '"code":"10220"' && echo "$resp" | grep -q 'not found'; then
  pass "S6g POST users/ghost/password -> 409/10220 honest not-found"
else fail "S6g POST users/ghost/password (code=$code) $resp"; fi

chk; code=$(gdel "/api/v1/users/${TMPUSER}" "${OUT}/s6h"); resp=$(cat "${OUT}/s6h")
code2=$(login "$TMPUSER" "$NEWPW" "${OUT}/s6i")
if [ "$code" = "200" ] && [ "$code2" = "401" ]; then
  pass "S6h DELETE temp user -> 200, login afterwards 401 (reclaimed)"
else fail "S6h DELETE temp user (code=$code / relogin=$code2) $resp"; fi

echo "== 7) POST /api/v1/tasks/{id}/cancel =="
# Non-empty body is required: the empty-body guard (422/10528) sits in front of
# every write endpoint, and this handler ignores the body.
chk; code=$(gpost /api/v1/tasks/w13-no-such-task/cancel '{"reason":"e2e"}' "${OUT}/s7a"); resp=$(cat "${OUT}/s7a")
if [ "$code" = "409" ] && echo "$resp" | grep -q '"code":"10517"' && echo "$resp" | grep -q 'not found'; then
  pass "S7a POST tasks/{unknown}/cancel -> 409/10517 honest not-found"
else fail "S7a POST tasks/{unknown}/cancel (code=$code) $resp"; fi

chk; code=$(gget /api/v1/tasks "${OUT}/s7b"); resp=$(cat "${OUT}/s7b")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"tasks"'; then
  pass "S7b GET tasks -> 200 (queue readable, id space real)"
else fail "S7b GET tasks (code=$code) $resp"; fi

# Restore radius config to empty so nothing lingers even if the instance were reused.
gpost /api/v1/radius/config '{"server":"","port":0,"secret":"","timeout_sec":0}' "${OUT}/reset" >/dev/null || true

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
