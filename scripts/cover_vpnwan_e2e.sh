#!/usr/bin/env bash
# w10-cover-vpnwan: vpn(8) + wan(5) 组未覆盖端点的真实 e2e 覆盖。
# 自起临时 mgmtd（端口 9401，临时 config/user 文件），只走安全分支：
#   GET 断言结构；POST 只测校验/门禁/干跑，不写 /etc、不拨号、不启停服务。
set -u

MGM_PORT="${MGM_PORT:-9401}"
SCRATCH="${TMPDIR:-/tmp}"
BIN="${SCRATCH}/mgmtd-covervpnwan-$$"
MGM_CONFIG="${SCRATCH}/covervpnwan-config-$$.json"
MGM_USER_FILE="${SCRATCH}/covervpnwan-users-$$.json"
LOG="${SCRATCH}/mgmtd-covervpnwan-$$.log"
OUTDIR="${SCRATCH}/covervpnwan-out-$$"

cd /home/jimwong/projects/router-re/mgmtd || exit 1
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }
mkdir -p "$OUTDIR"

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$MGM_USER_FILE"
export MGM_ALLOW_EPHEMERAL_STORE=1

"$BIN" >"$LOG" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$MGM_CONFIG" "$MGM_USER_FILE" "$BIN" "$LOG"
  rm -rf "$OUTDIR"
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/system/info" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat "$LOG"; exit 1; fi

TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; cat "$LOG"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); SKIPS+=("$1"); }
chk() { TOTAL=$((TOTAL+1)); }

# req METHOD PATH [BODY] -> sets $code (http) and $body
req() {
  local method="$1" path="$2" data="${3-}"
  local out="$OUTDIR/body.$$"
  if [ -n "$data" ]; then
    code=$(curl -s -o "$out" -w "%{http_code}" -X "$method" "${BASE}${path}" \
      -H "$AUTH" -H 'Content-Type: application/json' -d "$data")
  else
    code=$(curl -s -o "$out" -w "%{http_code}" -X "$method" "${BASE}${path}" -H "$AUTH")
  fi
  body=$(cat "$out" 2>/dev/null)
}

has() { echo "$body" | grep -q -- "$1"; }

# ================= vpn 组（8 条） =================

# V1 GET /api/v1/vpn/pptp/services
chk; req GET /api/v1/vpn/pptp/services
if [ "$code" = "200" ] && has '"config"' && has '"status"' && has '"writable"'; then
  pass "V1 vpn/pptp/services GET"; else fail "V1 vpn/pptp/services GET (code=$code) $body"; fi

# V2 POST /api/v1/vpn/pptp/services —— 非法 server_ip 校验分支(11001)，校验先于落盘
chk; req POST /api/v1/vpn/pptp/services '{"enabled":false,"server_ip":"not-an-ip","addr_pool":"192.168.20.10-192.168.20.20"}'
if [ "$code" = "422" ] && has '"11001"'; then
  pass "V2 vpn/pptp/services POST invalid server_ip -> 422/11001"
else fail "V2 vpn/pptp/services POST (code=$code) $body"; fi

# V3 GET /api/v1/vpn/l2tp/services
chk; req GET /api/v1/vpn/l2tp/services
if [ "$code" = "200" ] && has '"config"' && has '"psk_set"' && has '"status"'; then
  pass "V3 vpn/l2tp/services GET"; else fail "V3 vpn/l2tp/services GET (code=$code) $body"; fi

# V4 POST /api/v1/vpn/l2tp/services —— 非法 body 解码分支(11005)，不碰 /etc
chk; req POST /api/v1/vpn/l2tp/services '{bad'
if [ "$code" = "400" ] && has '"11005"'; then
  pass "V4 vpn/l2tp/services POST malformed body -> 400/11005"
else fail "V4 vpn/l2tp/services POST malformed (code=$code) $body"; fi

# V5 GET /api/v1/vpn/openvpn/services
chk; req GET /api/v1/vpn/openvpn/services
if [ "$code" = "200" ] && has '"config"' && has '"status"' && has '"tun"'; then
  pass "V5 vpn/openvpn/services GET"; else fail "V5 vpn/openvpn/services GET (code=$code) $body"; fi

# V6 POST /api/v1/vpn/openvpn/services —— 非法 proto 校验分支(11013)，校验先于 PKI/落盘
chk; req POST /api/v1/vpn/openvpn/services '{"subnet":"10.8.0.0","mask":"255.255.255.0","proto":"icmp","port":1194}'
if [ "$code" = "422" ] && has '"11013"'; then
  pass "V6 vpn/openvpn/services POST invalid proto -> 422/11013"
else fail "V6 vpn/openvpn/services POST (code=$code) $body"; fi

# V7 POST /api/v1/vpn/openvpn/client-conf —— 缺 remote 守卫(11016)
chk; req POST /api/v1/vpn/openvpn/client-conf '{"name":"bob"}'
if [ "$code" = "422" ] && has '"11016"'; then
  pass "V7 vpn/openvpn/client-conf missing remote -> 422/11016"
else fail "V7 vpn/openvpn/client-conf missing remote (code=$code) $body"; fi

# V8 GET /api/v1/vpn/openvpn/status —— 喂合法管理端口文本，断言真的解析出客户端
chk; req GET "/api/v1/vpn/openvpn/status?text=$(python3 -c 'import urllib.parse;print(urllib.parse.quote("HEADER,CLIENT_LIST,Common Name,Real Address,Virtual Address,Bytes Received,Bytes Sent,Connected Since\nCLIENT_LIST,alice,1.2.3.4:5555,10.8.0.2,100,200,2026-12-08 10:00:00"))')"
if [ "$code" = "200" ] && has '"clients"' && has '"common_name":"alice"' && has '"virtual_address"'; then
  pass "V8 vpn/openvpn/status GET parsed 1 client"
else fail "V8 vpn/openvpn/status GET (code=$code) $body"; fi

# ================= wan 组（5 条） =================

# W1 GET /api/v1/wan/links/candidates
chk; req GET /api/v1/wan/links/candidates
if [ "$code" = "200" ] && has '"candidates"'; then
  pass "W1 wan/links/candidates GET"; else fail "W1 wan/links/candidates GET (code=$code) $body"; fi

# W2 GET /api/v1/wan/access/list
chk; req GET /api/v1/wan/access/list
if [ "$code" = "200" ] && has '"interfaces"' && has '"summary"' && has '"default_iface"'; then
  pass "W2 wan/access/list GET"; else fail "W2 wan/access/list GET (code=$code) $body"; fi

# W3 GET /api/v1/wan/access/log —— 默认 iface=net1，只读日志
chk; req GET /api/v1/wan/access/log
if [ "$code" = "200" ] && has '"source"' && has '"log"' && has '"lines"'; then
  pass "W3 wan/access/log GET"; else fail "W3 wan/access/log GET (code=$code) $body"; fi

# W4 POST /api/v1/wan/access/preview —— 合法 PPPoE 干跑：返回渲染内容且密码打码，不落盘
chk; req POST /api/v1/wan/access/preview \
  '{"iface":"net1","type":"pppoe","pppoe":{"username":"u1","password":"s3cret-pw"}}'
if [ "$code" = "200" ] && has '"peers_content"' && has '"chap_line"' && has 'u1' \
   && ! has 's3cret-pw' && has '\*\*\*'; then
  pass "W4 wan/access/preview dry-run (password masked)"
else fail "W4 wan/access/preview (code=$code) $body"; fi

# W5 POST /api/v1/wan/dial —— 非法 iface 门禁(10552)，绝不触发真实拨号
chk; req POST /api/v1/wan/dial '{"iface":"bad name!","action":"up"}'
if [ "$code" = "422" ] && has '"10552"'; then
  pass "W5 wan/dial invalid iface -> 422/10552"
else fail "W5 wan/dial invalid iface (code=$code) $body"; fi

# 真实启停/拨号/下发硬件端点只测校验与门禁：
skip "WAN_DIAL_REAL" ; echo "SKIP: wan/dial up|down 的真实拨号/挂断会操作宿主机 pppd，仅测 iface 门禁 -> SKIP (WAN_DIAL_REAL)"
skip "VPN_SERVICE_APPLY" ; echo "SKIP: pptp/l2tp/openvpn 合法配置的真实下发写 /etc 并启停服务，仅测校验分支 -> SKIP (VPN_SERVICE_APPLY)"
skip "OPENVPN_CLIENT_CONF_ISSUE" ; echo "SKIP: client-conf 合法请求需 CA 签证书并写 PKI 目录，仅测守卫分支 -> SKIP (OPENVPN_CLIENT_CONF_ISSUE)"

# 回收检查：临时实例与临时文件由 trap 清理；确认配置库没有被写脏
chk
if [ ! -s "$MGM_CONFIG" ] || ! grep -q '"vpn\.' "$MGM_CONFIG" 2>/dev/null; then
  pass "CLEANUP 临时 store 未被 vpn 写脏"
else
  fail "CLEANUP 临时 store 出现 vpn 键：$(cat "$MGM_CONFIG")"
fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
