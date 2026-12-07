#!/usr/bin/env bash
set -u

# w10-cover-misc E2E coverage script (fixed accounting)
# Covers: services + arp + appid + vms + tools + tasks + dns + voucher groups
# Port: 9405 (temporary instance)
# Does NOT modify server.go or git commit

MGM_PORT="${MGM_PORT:-9405}"
MGM_CONFIG="${MGM_CONFIG:-$(mktemp)}"
BIN="${TMPDIR:-/tmp}/mgmtd-cover-misc-$$"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="${TMPDIR:-/tmp}/users-cover-misc-$$.json"
export MGM_ALLOW_EPHEMERAL_STORE=1

"$BIN" >"${TMPDIR:-/tmp}/mgmtd-cover-misc-$$.log" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$MGM_CONFIG" "$BIN" "$MGM_USER_FILE" "${TMPDIR:-/tmp}/mgmtd-cover-misc-$$.log" /tmp/cr_py_* 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for i in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/ipv6/wan" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat "${TMPDIR:-/tmp}/mgmtd-cover-misc-$$.log"; exit 1; fi

TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)\".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); SKIPS+=("$1"); }
chk() { TOTAL=$((TOTAL+1)); }

check_get_200() {
  local label="$1" url="$2"
  local code
  chk
  code=$(curl -s -o /tmp/cr_gh -w "%{http_code}" "${BASE}${url}" -H "$AUTH") || true
  if [ "$code" = "200" ]; then
    pass "${label} (HTTP 200)"
  else
    fail "${label} (HTTP ${code})"
  fi
}

check_post_guard() {
  local label="$1" url="$2" body="$3" expect_code="$4"
  local code resp
  chk
  code=$(curl -s -o /tmp/cr_gh -w "%{http_code}" -X POST "${BASE}${url}" -H "$AUTH" -H 'Content-Type: application/json' -d "$body") || true
  resp=$(cat /tmp/cr_gh)
  if [ "$code" = "$expect_code" ]; then
    pass "${label} (HTTP ${code})"
  else
    fail "${label} (got HTTP ${code}, expected ${expect_code}) body=[$resp]"
  fi
}

# ====== services group (5 endpoints) ======
check_get_200 "services/filesvc GET" "/api/v1/services/filesvc/ftp"
check_get_200 "services/status GET" "/api/v1/services/status"
check_post_guard "services/switch POST unknown-name" "/api/v1/services/w9bogus" '{"enabled":true}' "422"
check_post_guard "services/switch POST bad-json" "/api/v1/services/ftp" 'notjson' "400"

# ====== arp group (5 endpoints) ======
check_get_200 "security/arp GET" "/api/v1/security/arp"
check_get_200 "security/arp/neighbors GET" "/api/v1/security/arp/neighbors"
check_get_200 "arp/bindings GET" "/api/v1/arp/bindings"
check_post_guard "security/arp POST {}" "/api/v1/security/arp" '{}' "422"
check_post_guard "arp/bindings POST {}" "/api/v1/arp/bindings" '{}' "422"

# ====== appid group (4 endpoints) ======
check_get_200 "appid/stats GET" "/api/v1/appid/stats"
check_get_200 "appid/categories GET" "/api/v1/appid/categories"
check_post_guard "appid/import POST {}" "/api/v1/appid/import" '{}' "422"

# ====== vms group (3 endpoints) ======
check_get_200 "vms GET" "/api/v1/vms"
check_post_guard "vms POST {}" "/api/v1/vms" '{}' "422"

# ====== tools group (7 endpoints) ======
check_get_200 "tools/subnet GET" "/api/v1/tools/subnet?cidr=10.0.0.0/24"
check_get_200 "tools/iperf/status GET" "/api/v1/tools/iperf/status"
check_post_guard "tools/iperf/run POST {}" "/api/v1/tools/iperf/run" '{}' "422"
check_post_guard "tools/capture/start POST {}" "/api/v1/tools/capture/start" '{}' "422"
check_post_guard "tools/capture/stop POST nonexistent-id" "/api/v1/tools/capture/w9probe-nonexistent/stop" '{}' "404"

# ====== tasks group (3 endpoints) ======
check_get_200 "tasks GET" "/api/v1/tasks"
check_post_guard "tasks/cancel POST {}" "/api/v1/tasks" '{}' "422"

# ====== dns group (6 endpoints) ======
check_get_200 "dns/config GET" "/api/v1/dns/config"
check_get_200 "dns/status GET" "/api/v1/dns/status"
check_post_guard "dns/config POST {}" "/api/v1/dns/config" '{}' "422"
check_post_guard "ddns/config POST {}" "/api/v1/ddns/config" '{}' "422"

# ====== voucher group (5 endpoints) ======
check_get_200 "voucher/list GET" "/api/v1/voucher/list"
check_post_guard "voucher/generate POST {}" "/api/v1/voucher/generate" '{}' "422"
check_post_guard "voucher/redeem POST {}" "/api/v1/voucher/redeem" '{}' "422"
check_post_guard "voucher/batch-validate POST {}" "/api/v1/voucher/batch-validate" '{}' "422"

# ====== summary ======
echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
EOF
chmod +x /home/jimwong/projects/router-re/scripts/cover-misc_e2e.sh