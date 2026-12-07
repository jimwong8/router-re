#!/usr/bin/env bash
# 配置备份恢复演练：写入标记配置 -> 导出 -> 在空实例 B 上真正恢复 -> 逐项回读比对。
#
# 此前版本只做了 import/validate（不写 store），对空备份也判成功——演练是空的。
# 本版要求：每一步写入都查 HTTP 状态、导出条目数必须 >0、恢复后在 B 上回读核对，
# 任一步对不上就停在那一步报错，绝不汇总成假成功。
set -euo pipefail

fail() { echo "FAIL: $*" >&2; exit 1; }

MGM_PORT_A="${MGM_PORT_A:-9411}"
MGM_PORT_B="${MGM_PORT_B:-9412}"
TMPDIR_LOCAL="${TMPDIR:-/tmp}"
BIN_A="${TMPDIR_LOCAL}/mgmtd-drill-a-$$"
BIN_B="${TMPDIR_LOCAL}/mgmtd-drill-b-$$"
CFG_A="${TMPDIR_LOCAL}/cfg-drill-a-$$"
CFG_B="${TMPDIR_LOCAL}/cfg-drill-b-$$"
LOG_A="${TMPDIR_LOCAL}/drill-a-$$.log"
LOG_B="${TMPDIR_LOCAL}/drill-b-$$.log"
BACKUP="${TMPDIR_LOCAL}/drill-backup-$$.json"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN_A" ./cmd/mgmtd || fail "build failed"
cp "$BIN_A" "$BIN_B"

start_instance() {
  local port=$1 bin=$2 cfg=$3 log=$4
  MGM_ADDR=":${port}" MGM_CONFIG_FILE="$cfg" \
  MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!" \
  MGM_ADMIN_USER="admin" MGM_ADMIN_PASSWORD="admin123" \
  MGM_ALLOW_EPHEMERAL_STORE=1 \
  nohup "$bin" >"$log" 2>&1 &
  echo $!
}

cleanup() {
  kill "$PID_A" "$PID_B" 2>/dev/null || true
  wait "$PID_A" "$PID_B" 2>/dev/null || true
  rm -f "$BIN_A" "$BIN_B" "$CFG_A" "$CFG_B" "$LOG_A" "$LOG_B" "$BACKUP" 2>/dev/null || true
}
trap cleanup EXIT

wait_ready() {
  local port=$1 log=$2
  for _ in $(seq 1 200); do
    code=$(curl -s -o /dev/null -w "%{http_code}" --noproxy '*' "http://127.0.0.1:${port}/api/v1/health" 2>/dev/null || true)
    [ "$code" = "200" ] && return 0
    sleep 0.1
  done
  echo "server on port $port not ready"; cat "$log"; return 1
}

PID_A=$(start_instance "$MGM_PORT_A" "$BIN_A" "$CFG_A" "$LOG_A")
PID_B=$(start_instance "$MGM_PORT_B" "$BIN_B" "$CFG_B" "$LOG_B")
wait_ready "$MGM_PORT_A" "$LOG_A" || fail "instance A not ready"
wait_ready "$MGM_PORT_B" "$LOG_B" || fail "instance B not ready"

BASE_A="http://127.0.0.1:${MGM_PORT_A}"
BASE_B="http://127.0.0.1:${MGM_PORT_B}"

login() {
  curl -s --noproxy '*' -X POST "$1/api/v1/auth/login" -H 'Content-Type: application/json' \
    -d '{"username":"admin","password":"admin123"}' \
    | sed -n 's/.*"token":"\([^"]*\)".*/\1/p'
}
TOKEN_A=$(login "$BASE_A"); [ -n "$TOKEN_A" ] || fail "login A failed"
TOKEN_B=$(login "$BASE_B"); [ -n "$TOKEN_B" ] || fail "login B failed"
AUTH_A="Authorization: Bearer ${TOKEN_A}"
AUTH_B="Authorization: Bearer ${TOKEN_B}"

# 带状态码的调用；非期望状态立刻停（此前版本把响应全丢进 /dev/null，写失败无人知晓）
call() { # $1=期望状态 $2=方法 $3=url $4=auth $5=body（可空）
  local want=$1 method=$2 url=$3 auth=$4 body=${5:-}
  local out code
  if [ -n "$body" ]; then
    out=$(curl -s --noproxy '*' -w "\n%{http_code}" -X "$method" "$url" -H "$auth" -H 'Content-Type: application/json' -d "$body")
  else
    out=$(curl -s --noproxy '*' -w "\n%{http_code}" -X "$method" "$url" -H "$auth")
  fi
  code=$(printf '%s' "$out" | tail -n1)
  printf '%s' "$out" | sed '$d'
  [ "$code" = "$want" ] || fail "$method $url -> $code (want $want): $(printf '%s' "$out" | head -c 300)"
}

echo "=== STEP 0: 未鉴权导出必须被拒（401）==="
code=$(curl -s -o /dev/null -w "%{http_code}" --noproxy '*' -X POST "$BASE_A/api/v1/backup/export" \
  -H 'Content-Type: application/json' -d '{"modules":["firewall"]}')
[ "$code" = "401" ] || fail "unauthenticated export -> $code (want 401)"
echo "OK unauthenticated export rejected (401)"

echo "=== STEP 1: 在实例 A 写入标记配置 ==="
call 200 POST "$BASE_A/api/v1/firewall/rules" "$AUTH_A" \
  '{"rules":[{"chain":"input","proto":"tcp","src":"fd00:200:200::/64","dst":"","dport":"9999","action":"accept","comment":"DRILL-MARKER-FW"}]}' >/dev/null
call 200 POST "$BASE_A/api/v1/alerting/rules" "$AUTH_A" \
  '{"name":"DRILL-MARKER-ALERT","metric":"cpu","op":">","threshold":95,"duration_sec":0,"severity":"crit","enabled":true}' >/dev/null
echo "config written (firewall + alert rule)"

echo "=== STEP 2: 从 A 导出备份（必须非空）==="
RESP=$(call 200 POST "$BASE_A/api/v1/backup/export" "$AUTH_A" '{"modules":["firewall","alerting"]}')
printf '%s' "$RESP" > "$BACKUP"
HASH=$(sha256sum "$BACKUP" | awk '{print $1}')
echo "export sha256=$HASH"
python3 - "$BACKUP" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
b = d["bundle"]
m = b.get("manifest", {}) or {}
print("manifest:", json.dumps(m, ensure_ascii=False)[:220])
if not (m.get("payload_sha256") or m.get("hash") or m.get("sha256") or m.get("checksum")):
    print("FAIL: bundle manifest 缺完整性哈希", file=sys.stderr); sys.exit(1)
PY
[ $? -eq 0 ] || fail "export bundle invalid"

echo "=== STEP 3: 在 B 上只校验（不得写入）==="
python3 - "$BACKUP" "$BASE_B" "$TOKEN_B" <<'PY'
import json, sys, urllib.request, urllib.error
backup, base, tok = sys.argv[1], sys.argv[2], sys.argv[3]
bundle = json.load(open(backup))["bundle"]

def post(path, body):
    req = urllib.request.Request(base + path, data=json.dumps(body).encode(), method="POST",
                                 headers={"Content-Type": "application/json", "Authorization": "Bearer " + tok})
    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            return r.status, json.loads(r.read())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read())

def get(path):
    req = urllib.request.Request(base + path, headers={"Authorization": "Bearer " + tok})
    with urllib.request.urlopen(req, timeout=15) as r:
        return json.loads(r.read())

st, d = post("/api/v1/backup/import/validate", {"bundle": bundle})
print("validate:", st, json.dumps(d, ensure_ascii=False)[:200])
assert st == 200 and d.get("validated") and d.get("applied") is False, "validate 语义不对"
assert d.get("entries", 0) > 0, f"备份条目数为 0，演练无意义: {d}"
assert "firewall" in d.get("modules", []), f"备份不含 firewall 模块: {d}"

fw = get("/api/v1/firewall/rules")
rules = fw.get("rules") or []
assert not any(r.get("src") == "fd00:200:200::/64" for r in rules), "validate 居然写了 store！"
print("B firewall 仍为空（validate 未写入）OK")
PY
[ $? -eq 0 ] || fail "validate step failed"

echo "=== STEP 4: 在 B 上真正恢复（confirm=true）==="
python3 - "$BACKUP" "$BASE_B" "$TOKEN_B" <<'PY'
import json, sys, urllib.request, urllib.error
backup, base, tok = sys.argv[1], sys.argv[2], sys.argv[3]
bundle = json.load(open(backup))["bundle"]

def post(path, body):
    req = urllib.request.Request(base + path, data=json.dumps(body).encode(), method="POST",
                                 headers={"Content-Type": "application/json", "Authorization": "Bearer " + tok})
    try:
        with urllib.request.urlopen(req, timeout=15) as r:
            return r.status, json.loads(r.read())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read())

def get(path):
    req = urllib.request.Request(base + path, headers={"Authorization": "Bearer " + tok})
    with urllib.request.urlopen(req, timeout=15) as r:
        return json.loads(r.read())

st, d = post("/api/v1/backup/import/apply", {"bundle": bundle})
print("apply w/o confirm:", st, json.dumps(d, ensure_ascii=False)[:160])
assert st == 422 and "13305" in json.dumps(d), "没带 confirm 必须 422/13305"

st, d = post("/api/v1/backup/import/apply", {"bundle": bundle, "confirm": True})
print("apply:", st, json.dumps(d, ensure_ascii=False)[:200])
assert st == 200 and d.get("applied") is True, "apply 未生效"

fw = get("/api/v1/firewall/rules")
rules = fw.get("rules") or []
print("B firewall rules:", json.dumps(rules, ensure_ascii=False)[:300])
def _g(r, *names):
    for n in names:
        if r.get(n) not in (None,):
            return r[n]
    return None
assert any(_g(r, "Src", "src") == "fd00:200:200::/64" and _g(r, "Comment", "comment") == "DRILL-MARKER-FW" for r in rules), \
    "恢复后防火墙规则对不上（src/comment）"

ar = get("/api/v1/alerting/rules")
names = [r.get("name") for r in (ar.get("rules") or [])]
print("B alert rules:", names)
assert "DRILL-MARKER-ALERT" in names, "恢复后告警规则对不上"
print("ROUNDTRIP OK")
PY
[ $? -eq 0 ] || fail "apply/verify step failed"

echo ""
echo "=== DRILL PASSED ==="
echo "backup sha256=$HASH (含真实标记配置，已在空实例 B 上恢复并回读核对)"
