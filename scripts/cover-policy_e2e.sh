#!/usr/bin/env bash
set -u

# w10-cover-policy E2E coverage script
# Covers: policyroute + behavior + policy + l3-apps groups
# Port: 9402 (temporary instance)
# Does NOT modify server.go or git commit

MGM_PORT="${MGM_PORT:-9402}"
MGM_CONFIG="${MGM_CONFIG:-$(mktemp)}"
BIN="${TMPDIR:-/tmp}/mgmtd-cover-policy-$$"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="${TMPDIR:-/tmp}/users-cover-policy-$$.json"
export MGM_ALLOW_EPHEMERAL_STORE=1

"$BIN" >"${TMPDIR:-/tmp}/mgmtd-cover-policy-$$.log" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$MGM_CONFIG" "$BIN" "$MGM_USER_FILE" "${TMPDIR:-/tmp}/mgmtd-cover-policy-$$.log" /tmp/cr_py_* 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for i in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/ipv6/wan" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat "${TMPDIR:-/tmp}/mgmtd-cover-policy-$$.log"; exit 1; fi

TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)\".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); SKIPS+=("$1"); }
chk() { TOTAL=$((TOTAL+1)); }

check_get_structure() {
  local label="$1" url="$2" fields="$3"
  local code resp body
  code=$(curl -s -o /tmp/cr_gh -w "%{http_code}" "${BASE}${url}" -H "$AUTH") || true
  resp=$(cat /tmp/cr_gh)
  if [ "$code" != "200" ]; then
    fail "${label} (HTTP ${code})"; return
  fi
  # fields is a comma-separated list of JSON keys we expect to see
  if [ -n "$fields" ]; then
    for f in $(echo "$fields" | tr ',' ' '); do
      echo "$resp" | grep -q "\"${f}\"" || { fail "${label} missing JSON key: ${f}"; return; }
    done
  fi
  pass "${label}"
}

check_post_guard() {
  local label="$1" url="$2" body="$3" expect_code="$4"
  local code resp
  code=$(curl -s -o /tmp/cr_gh -w "%{http_code}" -X POST "${BASE}${url}" -H "$AUTH" -H 'Content-Type: application/json' -d "$body") || true
  resp=$(cat /tmp/cr_gh)
  if [ "$code" = "$expect_code" ]; then
    pass "${label} (HTTP ${code})"
  else
    fail "${label} (got HTTP ${code}, expected ${expect_code}) body=[$resp]"
  fi
}

# ====== policyroute group ======
# From server.go: 2 endpoints; from policy_routes_ext.go: 4 more

# GET /api/v1/policyroute/iface-band
chk; check_get_structure "policyroute/iface-band GET" "/api/v1/policyroute/iface-band" "iface_band,detail"

# POST /api/v1/policyroute/iface-band with {} -> 422
chk; check_post_guard "policyroute/iface-band POST {}" "/api/v1/policyroute/iface-band" "{}" "422"

# POST /api/v1/policyroute/iface-band with valid -> 200
chk; check_post_guard "policyroute/iface-band POST valid" "/api/v1/policyroute/iface-band" '{"iface_band":true}' "200"

# GET /api/v1/policyroute/hits (from policy_routes_ext.go)
chk; check_get_structure "policyroute/hits GET" "/api/v1/policyroute/hits" "hits,count"

# GET /api/v1/policyroute/rules (from policy_routes_ext.go)
chk; check_get_structure "policyroute/rules GET" "/api/v1/policyroute/rules" "rules"

# POST /api/v1/policyroute/rules with {} -> 422 (missing iface_band field)
chk; check_post_guard "policyroute/rules POST {}" "/api/v1/policyroute/rules" "{}" "422"

# ====== behavior group (5 endpoints) ======
# From policy_ext.go

# GET /api/v1/behavior/records
chk; check_get_structure "behavior/records GET" "/api/v1/behavior/records" "records,total"

# POST /api/v1/behavior/records with empty records -> 422
chk; check_post_guard "behavior/records POST empty" "/api/v1/behavior/records" '{"records":[]}' "422"

# GET /api/v1/behavior/stats
chk; check_get_structure "behavior/stats GET" "/api/v1/behavior/stats" "stats,exempts,online"

# GET /api/v1/behavior/exempt
chk; check_get_structure "behavior/exempt GET" "/api/v1/behavior/exempt" "exempts"

# POST /api/v1/behavior/exempt with valid -> 200
chk; check_post_guard "behavior/exempt POST valid" "/api/v1/behavior/exempt" '{"exempts":[]}' "200"

# ====== policy group (2 endpoints) ======
# From server.go

# GET /api/v1/policy/domain-rules
chk; check_get_structure "policy/domain-rules GET" "/api/v1/policy/domain-rules" "rules,count"

# POST /api/v1/policy/domain-rules with bad JSON -> 400
chk; check_post_guard "policy/domain-rules POST bad json" "/api/v1/policy/domain-rules" 'not valid json' "400"

# ====== l3-apps group (2 endpoints) ======
# From l3apps.go

# GET /api/v1/l3-apps
chk; check_get_structure "l3-apps GET" "/api/v1/l3-apps" "config,local_nets,max_subnets,note"

# POST /api/v1/l3-apps with valid config -> 200, then read back, then declare SKIP for full recycle
# (Creating/Deleting L3 apps requires real network state; we test guard branches only)
cfg='{"enabled":true,"subnets":[{"name":"w9probe","cidr":"192.168.100.0/24"}]}'
code=$(curl -s -o /tmp/cr_l3_cre -w "%{http_code}" -X POST "${BASE}/api/v1/l3-apps" -H "$AUTH" -H 'Content-Type: application/json' -d "$cfg") || true
if [ "$code" = "200" ]; then
  code2=$(curl -s -o /tmp/cr_l3_rd -w "%{http_code}" "${BASE}/api/v1/l3-apps" -H "$AUTH") || true
  resp2=$(cat /tmp/cr_l3_rd)
  if [ "$code2" = "200" ] && echo "$resp2" | grep -q '"cidr":"192.168.100.0/24"'; then
    # Readback succeeded（服务端不保留 subnet name，按 cidr 断言；note 为预期行为说明）
    pass "l3-apps create/readback (config persisted in-store)"
  else
    fail "l3-apps readback failed (code=$code2) $resp2"
  fi
else
  fail "l3-apps POST create failed (code=$code)"
fi

# ====== summary ======
echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0