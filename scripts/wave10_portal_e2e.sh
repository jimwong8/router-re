#!/usr/bin/env bash
# w10-portal E2E：自起临时 mgmtd，验证现有 Portal 只读端点未回归。
# 说明：本任务被禁止改 server.go，短信/微信网关尚未注册 HTTP 端点，
# 因此这里不断言新端点可访问；网关行为由 internal/portalauth 单测覆盖。
set -u

PORT="${MGM_PORT:-19118}"
TMP="$(mktemp -d)"
BIN="$TMP/mgmtd-w10"
CONF="$TMP/config.json"
USERS="$TMP/users.json"
LOG="$TMP/mgmtd.log"
PID=""

cleanup() {
  [ -n "$PID" ] && kill "$PID" 2>/dev/null || true
  [ -n "$PID" ] && wait "$PID" 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

cd /home/jimwong/projects/router-re/mgmtd || exit 1
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "FAIL: build"; exit 1; }

MGM_ADDR="127.0.0.1:${PORT}" \
MGM_CONFIG_FILE="$CONF" \
MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!" \
MGM_ADMIN_USER="admin" \
MGM_ADMIN_PASSWORD="admin123" \
MGM_USER_FILE="$USERS" \
MGM_ALLOW_EPHEMERAL_STORE=1 \
"$BIN" >"$LOG" 2>&1 &
PID=$!

BASE="http://127.0.0.1:${PORT}"
ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/api/v1/portal/config" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat "$LOG"; exit 1; fi

TOKEN=$(curl -s -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer $TOKEN"

PASS=0; FAIL=0
chk() { # name expected_code path [grep]
  local name="$1" want="$2" path="$3" grep_pat="${4:-}"
  local out code
  out=$(curl -s -o "$TMP/body" -w '%{http_code}' "$BASE$path" -H "$AUTH")
  code="$out"
  if [ "$code" != "$want" ]; then
    echo "FAIL: $name (code=$code want=$want) $(cat "$TMP/body")"; FAIL=$((FAIL+1)); return
  fi
  if [ -n "$grep_pat" ] && ! grep -q "$grep_pat" "$TMP/body"; then
    echo "FAIL: $name (missing $grep_pat) $(cat "$TMP/body")"; FAIL=$((FAIL+1)); return
  fi
  echo "PASS: $name"; PASS=$((PASS+1))
}

chk "GET portal/config" 200 "/api/v1/portal/config" '"portal_port"'
chk "GET portal/templates" 200 "/api/v1/portal/templates" '"builtin"'
chk "GET portal/preview" 200 "/api/v1/portal/preview?kind=sms&title=t" '<!DOCTYPE html>'

# 新网关端点尚未注册（本任务禁止改 server.go），必须仍是 mux 404；
# 若这里变成 200，说明主控已接线，需同步更新报告。
chk "pending: /portal/sms/send not registered" 404 "/api/v1/portal/sms/send" "404 page not found"

echo "RESULT: PASS $PASS/$((PASS+FAIL))"
[ "$FAIL" -eq 0 ]
