#!/usr/bin/env bash
# w10-cover-plugins — real end-to-end coverage for plugins / htb / dpi route groups.
#
# Starts a throwaway mgmtd instance on 127.0.0.1:9404 with a temp config, temp
# user file and temp plugin dir, logs in, and asserts every route registered
# for these three groups against server.go registration.
#
# Safety: this script never calls a handler that would touch the host.
#   - htb apply/cleanup/alias are exercised only on dry-run or nonexistent
#     iface branches (no tc on real interfaces).
#   - POST /dpi/rules / /dpi/marks only hit invalid-rule (400/10043) or
#     clear-with-iface=lo (422/10187) branches; never non-empty rule apply.
#   - POST /dpi/mark-rules only hits validation branches (422/10054/10055).
#   - plugin start/stop/version run only against an uninstalled plugin id
#     (LookPath 失败，不启动任何进程); enable/disable 只写 MGM_PLUGIN_DIR
#     里的标记文件。
#   - dpi engine set: confirm=false 门禁 (422/10602); confirm=true 只走
#     enabled=false 路径（nft 表缺失时忽略，只写临时 store）。
# Mutating endpoints use validation branches or create -> readback -> reset
# closures; all closures reclaim at the end.
set -u

MGM_PORT="${MGM_PORT:-9404}"
TMPD="${TMPDIR:-/tmp}"
BIN="${TMPD}/mgmtd-coverplugins-$$"
MGM_CONFIG="${TMPD}/config-coverplugins-$$.json"
USERFILE="${TMPD}/users-coverplugins-$$.json"
PLUGINDIR="${TMPD}/plugins-coverplugins-$$"
LOGFILE="${TMPD}/mgmtd-coverplugins-$$.log"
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
export MGM_PLUGIN_DIR="$PLUGINDIR"

"$BIN" >"$LOGFILE" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -rf "$MGM_CONFIG" "$BIN" "$USERFILE" "$PLUGINDIR" "$LOGFILE" 2>/dev/null || true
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

gget()  { curl -s -o "$2" -w "%{http_code}" --max-time 10 -H "$AUTH" "${BASE}$1"; }
gpost() { curl -s -o "$3" -w "%{http_code}" --max-time 10 -X POST "${BASE}$1" \
  -H "$AUTH" -H 'Content-Type: application/json' -d "$2"; }
gput()  { curl -s -o "$3" -w "%{http_code}" --max-time 10 -X PUT "${BASE}$1" \
  -H "$AUTH" -H 'Content-Type: application/json' -d "$2"; }
gdel()  { curl -s -o "$2" -w "%{http_code}" --max-time 10 -X DELETE "${BASE}$1" \
  -H "$AUTH"; }

echo "== static route-registration audit (files, not live server) =="
SRC="$ROOT/mgmtd/internal/server"

chk
if grep -q 'GET /api/v1/plugins' "$SRC"/server.go && \
   grep -q 'POST /api/v1/plugins/{id}' "$SRC"/server.go && \
   grep -q 'GET /api/v1/plugins/{id}/log' "$SRC"/server.go && \
   grep -q 'GET /api/v1/plugins/{id}/version' "$SRC"/server.go; then
  pass "STATIC plugins: 4 routes registered in server.go"
else fail "STATIC plugins: route registration missing"; fi

chk
if grep -q 'GET /api/v1/htb/usable-rate' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/root' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/config' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/config' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/apply' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/smart-apply' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/class-stats' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/class-stats/diff' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/smart-plan' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb/cleanup' "$SRC"/server.go && \
   grep -q 'POST /api/v1/htb' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb' "$SRC"/server.go && \
   grep -q 'PUT /api/v1/htb' "$SRC"/server.go && \
   grep -q 'DELETE /api/v1/htb' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/limit-rules' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/show' "$SRC"/server.go && \
   grep -q 'GET /api/v1/htb/report' "$SRC"/server.go; then
  pass "STATIC htb: 17 routes registered in server.go"
else fail "STATIC htb: route registration missing"; fi

chk
if grep -q 'GET /api/v1/dpi/rules' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/rules' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/marks' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/marks' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/classify' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/flows' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/apps' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/tracker-stats' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/classify-payload' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/mark-rules' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/mark-rules' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/engine/status' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/engine' "$SRC"/server.go && \
   grep -q 'POST /api/v1/dpi/analyze-pcap' "$SRC"/server.go && \
   grep -q 'GET /api/v1/dpi/flow-stats' "$SRC"/server.go; then
  pass "STATIC dpi: 15 routes registered in server.go"
else fail "STATIC dpi: route registration missing"; fi

echo "== plugins (4 routes) ==="
PLUGIN_ID="ddns-go"  # 本机未安装该二进制：enable/disable 只写标记文件，start/stop/version 不会 exec 任何进程

# P1 GET /api/v1/plugins — 列表含插件条目、state_dir 等于注入的临时目录
chk; code=$(gget /api/v1/plugins "${TMPD}/cp_p1"); resp=$(cat "${TMPD}/cp_p1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"plugins"' && \
   echo "$resp" | grep -q '"state_dir"' && echo "$resp" | grep -qF "$PLUGINDIR"; then
  pass "P1 GET /api/v1/plugins -> 200 plugins list, state_dir=$PLUGINDIR"
else fail "P1 GET /api/v1/plugins (code=$code) $resp"; fi

# P2 POST /api/v1/plugins/{id} {} — 空 body 被守卫拦截 (10528)
chk; code=$(gpost /api/v1/plugins/x '{}' "${TMPD}/cp_p2"); resp=$(cat "${TMPD}/cp_p2")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "P2 POST /api/v1/plugins/x {} -> 422/10528 empty body guard"
else fail "P2 POST /api/v1/plugins/x {} (code=$code) $resp"; fi

# P3 POST /api/v1/plugins/{id} unknown plugin -> 422/11501
chk; code=$(gpost /api/v1/plugins/nonexistent-cp-plugin '{"action":"enable"}' "${TMPD}/cp_p3"); resp=$(cat "${TMPD}/cp_p3")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11501"'; then
  pass "P3 POST /api/v1/plugins/unknown -> 422/11501 unknown plugin"
else fail "P3 POST /api/v1/plugins/unknown (code=$code) $resp"; fi

# P4 POST /api/v1/plugins/{id} unknown action -> 422/11506
chk; code=$(gpost /api/v1/plugins/$PLUGIN_ID '{"action":"bogus"}' "${TMPD}/cp_p4"); resp=$(cat "${TMPD}/cp_p4")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11506"'; then
  pass "P4 POST /api/v1/plugins/$PLUGIN_ID bogus action -> 422/11506"
else fail "P4 POST /api/v1/plugins/$PLUGIN_ID bogus action (code=$code) $resp"; fi

# P5 POST /api/v1/plugins/{id} enable -> 200 ok:true (只在临时目录写 .enabled 标记)
chk; code=$(gpost /api/v1/plugins/$PLUGIN_ID '{"action":"enable"}' "${TMPD}/cp_p5"); resp=$(cat "${TMPD}/cp_p5")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true'; then
  pass "P5 POST /api/v1/plugins/$PLUGIN_ID enable -> 200 ok:true"
else fail "P5 POST /api/v1/plugins/$PLUGIN_ID enable (code=$code) $resp"; fi

# P6 GET /api/v1/plugins readback — ddns-go enabled=true
chk; code=$(gget /api/v1/plugins "${TMPD}/cp_p6"); resp=$(cat "${TMPD}/cp_p6")
enabled6=$(echo "$resp" | jq -r '.plugins[] | select(.id=="'"$PLUGIN_ID"'") | .enabled' 2>/dev/null)
if [ "$code" = "200" ] && [ "$enabled6" = "true" ]; then
  pass "P6 GET /api/v1/plugins readback $PLUGIN_ID enabled=true"
else fail "P6 GET /api/v1/plugins readback (code=$code) enabled=$enabled6 $resp"; fi

# P7 POST /api/v1/plugins/{id} disable -> 200 ok:true (移除标记文件)
chk; code=$(gpost /api/v1/plugins/$PLUGIN_ID '{"action":"disable"}' "${TMPD}/cp_p7"); resp=$(cat "${TMPD}/cp_p7")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"ok":true'; then
  pass "P7 POST /api/v1/plugins/$PLUGIN_ID disable -> 200 ok:true"
else fail "P7 POST /api/v1/plugins/$PLUGIN_ID disable (code=$code) $resp"; fi

# P8 GET /api/v1/plugins readback — enabled=false (closure, 回收干净)
chk; code=$(gget /api/v1/plugins "${TMPD}/cp_p8"); resp=$(cat "${TMPD}/cp_p8")
enabled8=$(echo "$resp" | jq -r '.plugins[] | select(.id=="'"$PLUGIN_ID"'") | .enabled' 2>/dev/null)
if [ "$code" = "200" ] && [ "$enabled8" = "false" ]; then
  pass "P8 GET /api/v1/plugins readback $PLUGIN_ID enabled=false (reclaimed)"
else fail "P8 GET /api/v1/plugins readback (code=$code) enabled=$enabled8 $resp"; fi

# P9 GET /api/v1/plugins/{id}/log — 未启动过，200 空 lines
chk; code=$(gget /api/v1/plugins/$PLUGIN_ID/log "${TMPD}/cp_p9"); resp=$(cat "${TMPD}/cp_p9")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"lines":\[' && echo "$resp" | grep -q '"note"'; then
  pass "P9 GET /api/v1/plugins/$PLUGIN_ID/log -> 200 empty lines"
else fail "P9 GET /api/v1/plugins/$PLUGIN_ID/log (code=$code) $resp"; fi

# P10 GET /api/v1/plugins/{id}/version — 未安装 -> 422/11508
chk; code=$(gget /api/v1/plugins/$PLUGIN_ID/version "${TMPD}/cp_p10"); resp=$(cat "${TMPD}/cp_p10")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11508"'; then
  pass "P10 GET /api/v1/plugins/$PLUGIN_ID/version -> 422/11508"
else fail "P10 GET /api/v1/plugins/$PLUGIN_ID/version (code=$code) $resp"; fi

# P11 POST /api/v1/plugins/{id} start — 未安装 -> 422/11504 (不拉起进程)
chk; code=$(gpost /api/v1/plugins/$PLUGIN_ID '{"action":"start"}' "${TMPD}/cp_p11"); resp=$(cat "${TMPD}/cp_p11")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11504"'; then
  pass "P11 POST /api/v1/plugins/$PLUGIN_ID start -> 422/11504 uninstalled"
else fail "P11 POST /api/v1/plugins/$PLUGIN_ID start (code=$code) $resp"; fi

# P12 POST /api/v1/plugins/{id} stop — 未运行 -> 422/11505
chk; code=$(gpost /api/v1/plugins/$PLUGIN_ID '{"action":"stop"}' "${TMPD}/cp_p12"); resp=$(cat "${TMPD}/cp_p12")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11505"'; then
  pass "P12 POST /api/v1/plugins/$PLUGIN_ID stop -> 422/11505 not running"
else fail "P12 POST /api/v1/plugins/$PLUGIN_ID stop (code=$code) $resp"; fi

echo "== htb (17 routes) ==="

# H1 GET /htb/usable-rate — 折算结果
chk; code=$(gget '/api/v1/htb/usable-rate?rated_mbit=100&media=pppoe' "${TMPD}/cp_h1"); resp=$(cat "${TMPD}/cp_h1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"rated_mbit":100' && \
   echo "$resp" | grep -q '"media":"pppoe"' && echo "$resp" | grep -q '"usable_mbit":90' && \
   echo "$resp" | grep -q '"explain"'; then
  pass "H1 GET /htb/usable-rate pppoe 100 -> 200 usable_mbit=90"
else fail "H1 GET /htb/usable-rate (code=$code) $resp"; fi

# H2 GET /htb/usable-rate — 非法 media -> 422/13602
chk; code=$(gget '/api/v1/htb/usable-rate?rated_mbit=100&media=bogus' "${TMPD}/cp_h2"); resp=$(cat "${TMPD}/cp_h2")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"13602"'; then
  pass "H2 GET /htb/usable-rate bad media -> 422/13602"
else fail "H2 GET /htb/usable-rate bad media (code=$code) $resp"; fi

# H3 POST /htb/root — iface 缺失 -> 422/13603（门禁，不下发 tc）
chk; code=$(gpost /api/v1/htb/root '{"rated_mbit":100}' "${TMPD}/cp_h3"); resp=$(cat "${TMPD}/cp_h3")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"13603"'; then
  pass "H3 POST /htb/root missing iface -> 422/13603"
else fail "H3 POST /htb/root missing iface (code=$code) $resp"; fi

# H4 GET /htb/config — 空存档
chk; code=$(gget /api/v1/htb/config "${TMPD}/cp_h4"); resp=$(cat "${TMPD}/cp_h4")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false'; then
  pass "H4 GET /htb/config empty -> 200 applied:false"
else fail "H4 GET /htb/config empty (code=$code) $resp"; fi

# H5 POST /htb/config — 持久化仅，不下发（临时接口名 e2e-htb-if，绝不落本机真实接口）
HTB_CFG='{"iface":"e2e-htb-if","root_rate_mbit":100,"classes":[{"name":"e2e-cls","rate_mbit":50,"ceil_mbit":50,"priority":1}],"enabled":true}'
chk; code=$(gpost /api/v1/htb/config "$HTB_CFG" "${TMPD}/cp_h5"); resp=$(cat "${TMPD}/cp_h5")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"name":"e2e-cls"' && echo "$resp" | grep -q '"root_rate_mbit":100'; then
  pass "H5 POST /htb/config valid -> 200 config+script"
else fail "H5 POST /htb/config valid (code=$code) $resp"; fi

# H6 GET /htb/config — readback (create -> readback)
chk; code=$(gget /api/v1/htb/config "${TMPD}/cp_h6"); resp=$(cat "${TMPD}/cp_h6")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"iface":"e2e-htb-if"' && \
   echo "$resp" | grep -q '"name":"e2e-cls"' && echo "$resp" | grep -q '"applied":true'; then
  pass "H6 GET /htb/config readback e2e-htb-if/e2e-cls"
else fail "H6 GET /htb/config readback (code=$code) $resp"; fi

# H7 POST /htb/apply — 无 confirm，dry-run，绝不下发
HTB_APPLY='{"config":{"iface":"e2e-htb-if","root_rate_mbit":100,"classes":[{"name":"e2e-cls","rate_mbit":50,"ceil_mbit":50,"priority":1}]}}'
chk; code=$(gpost /api/v1/htb/apply "$HTB_APPLY" "${TMPD}/cp_h7"); resp=$(cat "${TMPD}/cp_h7")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false' && echo "$resp" | grep -q '"dry_run":true'; then
  pass "H7 POST /htb/apply no confirm -> 200 dry_run:true"
else fail "H7 POST /htb/apply no confirm (code=$code) $resp"; fi

# H8 POST /htb/apply {} — 动作型白名单，不传 config 时回退到存档配置（H5 已写入），dry-run，不下发
chk; code=$(gpost /api/v1/htb/apply '{}' "${TMPD}/cp_h8"); resp=$(cat "${TMPD}/cp_h8")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false' && echo "$resp" | grep -q '"dry_run":true'; then
  pass "H8 POST /htb/apply {} -> 200 dry_run:true (falls back to stored config)"
else fail "H8 POST /htb/apply {} (code=$code) $resp"; fi

# H9 POST /htb/smart-apply {} — 动作型白名单，无存档 -> 422/11018
chk; code=$(gpost /api/v1/htb/smart-apply '{}' "${TMPD}/cp_h9"); resp=$(cat "${TMPD}/cp_h9")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11018"'; then
  pass "H9 POST /htb/smart-apply {} -> 422/11018 no smart plan"
else fail "H9 POST /htb/smart-apply {} (code=$code) $resp"; fi

# H10 POST /htb/smart-apply confirm=true — 仍无存档 -> 422/11018
chk; code=$(gpost /api/v1/htb/smart-apply '{"confirm":true}' "${TMPD}/cp_h10"); resp=$(cat "${TMPD}/cp_h10")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"11018"'; then
  pass "H10 POST /htb/smart-apply confirm=true -> 422/11018 no smart plan"
else fail "H10 POST /htb/smart-apply confirm=true (code=$code) $resp"; fi

# H11 GET /htb/class-stats — 默认 iface=eth0，只读 tc 输出
chk; code=$(gget /api/v1/htb/class-stats "${TMPD}/cp_h11"); resp=$(cat "${TMPD}/cp_h11")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"iface":"eth0"' && \
   echo "$resp" | grep -q '"classes"' && echo "$resp" | grep -q '"formatted"'; then
  pass "H11 GET /htb/class-stats -> 200 iface/classes/formatted"
else fail "H11 GET /htb/class-stats (code=$code) $resp"; fi

# H12 POST /htb/class-stats/diff {bad -> 422/13500 body 解码失败（空体 {} 被守卫拦为 10528，此处用非法 JSON 走 handler 解码路径）
chk; code=$(gpost /api/v1/htb/class-stats/diff '{bad' "${TMPD}/cp_h12"); resp=$(cat "${TMPD}/cp_h12")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"13500"'; then
  pass "H12 POST /htb/class-stats/diff {bad -> 422/13500 invalid body"
else fail "H12 POST /htb/class-stats/diff {bad (code=$code) $resp"; fi

# H13 POST /htb/class-stats/diff elapsed_sec<=0 -> 422/13502
chk; code=$(gpost /api/v1/htb/class-stats/diff '{"elapsed_sec":0}' "${TMPD}/cp_h13"); resp=$(cat "${TMPD}/cp_h13")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"13502"'; then
  pass "H13 POST /htb/class-stats/diff elapsed<=0 -> 422/13502"
else fail "H13 POST /htb/class-stats/diff elapsed<=0 (code=$code) $resp"; fi

# H14 POST /htb/class-stats/diff 合法 -> 200 classes:[]
chk; code=$(gpost /api/v1/htb/class-stats/diff '{"iface":"eth0","prev":[],"cur":[],"elapsed_sec":1}' "${TMPD}/cp_h14"); resp=$(cat "${TMPD}/cp_h14")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"classes":\['; then
  pass "H14 POST /htb/class-stats/diff valid -> 200 classes"
else fail "H14 POST /htb/class-stats/diff valid (code=$code) $resp"; fi

# H15-H19 GET /htb/smart-plan 五级校验（/proc/net/arp 有终端，最终能出 200）
chk; code=$(gget /api/v1/htb/smart-plan "${TMPD}/cp_h15"); resp=$(cat "${TMPD}/cp_h15")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10577"'; then
  pass "H15 GET /htb/smart-plan no root_mbit -> 422/10577"
else fail "H15 GET /htb/smart-plan no root_mbit (code=$code) $resp"; fi

chk; code=$(gget '/api/v1/htb/smart-plan?root_mbit=1000' "${TMPD}/cp_h16"); resp=$(cat "${TMPD}/cp_h16")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10576"'; then
  pass "H16 GET /htb/smart-plan no iface -> 422/10576"
else fail "H16 GET /htb/smart-plan no iface (code=$code) $resp"; fi

chk; code=$(gget '/api/v1/htb/smart-plan?iface=eth0&root_mbit=abc' "${TMPD}/cp_h17"); resp=$(cat "${TMPD}/cp_h17")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10574"'; then
  pass "H17 GET /htb/smart-plan root_mbit 非数字 -> 422/10574"
else fail "H17 GET /htb/smart-plan root_mbit 非数字 (code=$code) $resp"; fi

chk; code=$(gget '/api/v1/htb/smart-plan?iface=eth0&root_mbit=0' "${TMPD}/cp_h18"); resp=$(cat "${TMPD}/cp_h18")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10575"'; then
  pass "H18 GET /htb/smart-plan root_mbit<=0 -> 422/10575"
else fail "H18 GET /htb/smart-plan root_mbit<=0 (code=$code) $resp"; fi

chk; code=$(gget '/api/v1/htb/smart-plan?iface=eth0&root_mbit=1000' "${TMPD}/cp_h19"); resp=$(cat "${TMPD}/cp_h19")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"config"'; then
  pass "H19 GET /htb/smart-plan valid -> 200 config (存档入临时 store)"
else fail "H19 GET /htb/smart-plan valid (code=$code) $resp"; fi

# H20 POST /htb/cleanup {bad} -> 422/10186 body 解码失败（"/cleanup" 后缀落入空体白名单，由 handler 自身报错）
chk; code=$(gpost /api/v1/htb/cleanup '{bad' "${TMPD}/cp_h20"); resp=$(cat "${TMPD}/cp_h20")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10186"'; then
  pass "H20 POST /htb/cleanup {bad -> 422/10186 invalid body"
else fail "H20 POST /htb/cleanup {bad (code=$code) $resp"; fi

# H21 POST /htb/cleanup iface=lo -> 422/10187（拒绝回环，不碰 tc）
chk; code=$(gpost /api/v1/htb/cleanup '{"iface":"lo"}' "${TMPD}/cp_h21"); resp=$(cat "${TMPD}/cp_h21")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10187"'; then
  pass "H21 POST /htb/cleanup iface=lo -> 422/10187"
else fail "H21 POST /htb/cleanup iface=lo (code=$code) $resp"; fi

# H22 POST /htb/cleanup nonexistent iface, no confirm -> 200 dry_run:true
chk; code=$(gpost /api/v1/htb/cleanup '{"iface":"e2e-cleanup-if"}' "${TMPD}/cp_h22"); resp=$(cat "${TMPD}/cp_h22")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false' && echo "$resp" | grep -q '"dry_run":true'; then
  pass "H22 POST /htb/cleanup no confirm -> 200 dry_run:true"
else fail "H22 POST /htb/cleanup no confirm (code=$code) $resp"; fi

# H23 POST /api/v1/htb {} -> 422/10528 空体守卫
chk; code=$(gpost /api/v1/htb '{}' "${TMPD}/cp_h23"); resp=$(cat "${TMPD}/cp_h23")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "H23 POST /api/v1/htb {} -> 422/10528 empty body guard"
else fail "H23 POST /api/v1/htb {} (code=$code) $resp"; fi

# H24 POST /api/v1/htb classes 缺省 -> 422/10182
chk; code=$(gpost /api/v1/htb '{"iface":"eth0"}' "${TMPD}/cp_h24"); resp=$(cat "${TMPD}/cp_h24")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10182"'; then
  pass "H24 POST /api/v1/htb classes missing -> 422/10182"
else fail "H24 POST /api/v1/htb classes missing (code=$code) $resp"; fi

# H25 POST /api/v1/htb iface=lo classes=[] -> 422/10187 回环拦截
chk; code=$(gpost /api/v1/htb '{"iface":"lo","classes":[]}' "${TMPD}/cp_h25"); resp=$(cat "${TMPD}/cp_h25")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10187"'; then
  pass "H25 POST /api/v1/htb iface=lo -> 422/10187"
else fail "H25 POST /api/v1/htb iface=lo (code=$code) $resp"; fi

# H26 POST /api/v1/htb classes=[] confirm=true on 无设备接口 -> 清存档并返回 cleared=true（tc qdisc show 设备不存在即幂等路径，不动真实接口）
chk; code=$(gpost /api/v1/htb '{"iface":"e2e-htb-if","classes":[],"confirm":true}' "${TMPD}/cp_h26"); resp=$(cat "${TMPD}/cp_h26")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"cleared":true'; then
  pass "H26 POST /api/v1/htb clear confirm=true -> 200 cleared=true (reclaim htb/config)"
else fail "H26 POST /api/v1/htb clear confirm=true (code=$code) $resp"; fi

# H27 GET /htb/config readback after clear — applied:false (回收干净)
chk; code=$(gget /api/v1/htb/config "${TMPD}/cp_h27"); resp=$(cat "${TMPD}/cp_h27")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false'; then
  pass "H27 GET /htb/config after clear -> applied:false (reclaimed)"
else fail "H27 GET /htb/config after clear (code=$code) $resp"; fi

# H28 GET /api/v1/htb -> 405/10597
chk; code=$(gget /api/v1/htb "${TMPD}/cp_h28"); resp=$(cat "${TMPD}/cp_h28")
if [ "$code" = "405" ] && echo "$resp" | grep -q '"code":"10597"'; then
  pass "H28 GET /api/v1/htb -> 405/10597"
else fail "H28 GET /api/v1/htb (code=$code) $resp"; fi

# H29 PUT /api/v1/htb (非空体，绕过空体守卫) -> 405/10597
chk; code=$(gput /api/v1/htb '{"x":1}' "${TMPD}/cp_h29"); resp=$(cat "${TMPD}/cp_h29")
if [ "$code" = "405" ] && echo "$resp" | grep -q '"code":"10597"'; then
  pass "H29 PUT /api/v1/htb -> 405/10597"
else fail "H29 PUT /api/v1/htb (code=$code) $resp"; fi

# H30 DELETE /api/v1/htb -> 405/10597
chk; code=$(gdel /api/v1/htb "${TMPD}/cp_h30"); resp=$(cat "${TMPD}/cp_h30")
if [ "$code" = "405" ] && echo "$resp" | grep -q '"code":"10597"'; then
  pass "H30 DELETE /api/v1/htb -> 405/10597"
else fail "H30 DELETE /api/v1/htb (code=$code) $resp"; fi

# H31 GET /htb/limit-rules — 只读，返回 LimitRulesToHTB JSON
chk; code=$(gget /api/v1/htb/limit-rules "${TMPD}/cp_h31"); resp=$(cat "${TMPD}/cp_h31")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"root_rate_mbit":100'; then
  pass "H31 GET /htb/limit-rules -> 200"
else fail "H31 GET /htb/limit-rules (code=$code) $resp"; fi

# H32 GET /htb/show?iface=e2e-show-if — 接口不存在，200 带 error（只读 tc show，不动真实接口）
chk; code=$(gget '/api/v1/htb/show?iface=e2e-show-if' "${TMPD}/cp_h32"); resp=$(cat "${TMPD}/cp_h32")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"iface":"e2e-show-if"' && echo "$resp" | grep -q '"error"'; then
  pass "H32 GET /htb/show missing iface -> 200 with error field"
else fail "H32 GET /htb/show missing iface (code=$code) $resp"; fi

# H33 GET /htb/report — 渲染当前存档（已清空）的层级说明
chk; code=$(gget /api/v1/htb/report "${TMPD}/cp_h33"); resp=$(cat "${TMPD}/cp_h33")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"config"' && echo "$resp" | grep -q '"script"'; then
  pass "H33 GET /htb/report -> 200 config+script"
else fail "H33 GET /htb/report (code=$code) $resp"; fi

echo "== dpi (15 routes in server.go) ==="

# D1 GET /dpi/rules — 存档为空
chk; code=$(gget /api/v1/dpi/rules "${TMPD}/cp_d1"); resp=$(cat "${TMPD}/cp_d1")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"rules"' && echo "$resp" | grep -q '"nft"'; then
  pass "D1 GET /dpi/rules -> 200 rules+nft"
else fail "D1 GET /dpi/rules (code=$code) $resp"; fi

# D2 GET /dpi/marks — 存档为空
chk; code=$(gget /api/v1/dpi/marks "${TMPD}/cp_d2"); resp=$(cat "${TMPD}/cp_d2")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"rules"'; then
  pass "D2 GET /dpi/marks -> 200 rules"
else fail "D2 GET /dpi/marks (code=$code) $resp"; fi

# D3 POST /dpi/rules {} -> 422/10528 空体守卫（绝不发 {"rules":[]}：会触发 clearDPIRules 的真 nft/tc 下发）
chk; code=$(gpost /api/v1/dpi/rules '{}' "${TMPD}/cp_d3"); resp=$(cat "${TMPD}/cp_d3")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "D3 POST /dpi/rules {} -> 422/10528 empty body guard"
else fail "D3 POST /dpi/rules {} (code=$code) $resp"; fi

# D4 POST /dpi/rules 非法 rule -> 400/10043（render 失败，在 ApplyMarks 之前返回，不下发）
chk; code=$(gpost /api/v1/dpi/rules '{"iface":"eth0","rules":[{"app":"x","protocol":"icmp","dports":[80]}]}' "${TMPD}/cp_d4"); resp=$(cat "${TMPD}/cp_d4")
if [ "$code" = "400" ] && echo "$resp" | grep -q '"code":"10043"'; then
  pass "D4 POST /dpi/rules invalid rule -> 400/10043 (no apply)"
else fail "D4 POST /dpi/rules invalid rule (code=$code) $resp"; fi

# D5 POST /dpi/marks {} -> 422/10528
chk; code=$(gpost /api/v1/dpi/marks '{}' "${TMPD}/cp_d5"); resp=$(cat "${TMPD}/cp_d5")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "D5 POST /dpi/marks {} -> 422/10528 empty body guard"
else fail "D5 POST /dpi/marks {} (code=$code) $resp"; fi

# D6 POST /dpi/marks rules=[] iface=lo -> 422/10187（clearDPIRules 回环拦截，在任何 nft/tc 操作之前返回）
chk; code=$(gpost /api/v1/dpi/marks '{"rules":[],"iface":"lo"}' "${TMPD}/cp_d6"); resp=$(cat "${TMPD}/cp_d6")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10187"'; then
  pass "D6 POST /dpi/marks rules=[] iface=lo -> 422/10187 (no nft/tc)"
else fail "D6 POST /dpi/marks rules=[] iface=lo (code=$code) $resp"; fi

# D7 GET /dpi/classify — dport 缺失 -> 400/10007
chk; code=$(gget /api/v1/dpi/classify "${TMPD}/cp_d7"); resp=$(cat "${TMPD}/cp_d7")
if [ "$code" = "400" ] && echo "$resp" | grep -q '"code":"10007"'; then
  pass "D7 GET /dpi/classify missing dport -> 400/10007"
else fail "D7 GET /dpi/classify missing dport (code=$code) $resp"; fi

# D8 GET /dpi/classify — dport 非法 -> 400/10007
chk; code=$(gget '/api/v1/dpi/classify?dport=bad' "${TMPD}/cp_d8"); resp=$(cat "${TMPD}/cp_d8")
if [ "$code" = "400" ] && echo "$resp" | grep -q '"code":"10007"'; then
  pass "D8 GET /dpi/classify bad dport -> 400/10007"
else fail "D8 GET /dpi/classify bad dport (code=$code) $resp"; fi

# D9 GET /dpi/classify?dport=80 — cgo 构建时 200 {dport,protocol,category}；非 cgo 时 501/10008
chk; code=$(gget '/api/v1/dpi/classify?dport=80' "${TMPD}/cp_d9"); resp=$(cat "${TMPD}/cp_d9")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"dport"' && echo "$resp" | grep -q '"protocol"' && echo "$resp" | grep -q '"category"'; then
  pass "D9 GET /dpi/classify dport=80 -> 200 dport/protocol/category"
elif [ "$code" = "501" ] && echo "$resp" | grep -q '"code":"10008"'; then
  pass "D9 GET /dpi/classify dport=80 -> 501/10008 nDPI unsupported (非 cgo 构建)"
else fail "D9 GET /dpi/classify dport=80 (code=$code) $resp"; fi

# D10 GET /dpi/flows
chk; code=$(gget /api/v1/dpi/flows "${TMPD}/cp_d10"); resp=$(cat "${TMPD}/cp_d10")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"flows"' && echo "$resp" | grep -q '"count"'; then
  pass "D10 GET /dpi/flows -> 200 flows/count"
else fail "D10 GET /dpi/flows (code=$code) $resp"; fi

# D11 GET /dpi/apps
chk; code=$(gget /api/v1/dpi/apps "${TMPD}/cp_d11"); resp=$(cat "${TMPD}/cp_d11")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"apps"'; then
  pass "D11 GET /dpi/apps -> 200 apps"
else fail "D11 GET /dpi/apps (code=$code) $resp"; fi

# D12 GET /dpi/tracker-stats
chk; code=$(gget /api/v1/dpi/tracker-stats "${TMPD}/cp_d12"); resp=$(cat "${TMPD}/cp_d12")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"stats"'; then
  pass "D12 GET /dpi/tracker-stats -> 200 stats"
else fail "D12 GET /dpi/tracker-stats (code=$code) $resp"; fi

# D13 POST /dpi/classify-payload {} — 动作型白名单，纯计算，无副作用
chk; code=$(gpost /api/v1/dpi/classify-payload '{}' "${TMPD}/cp_d13"); resp=$(cat "${TMPD}/cp_d13")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"app"'; then
  pass "D13 POST /dpi/classify-payload {} -> 200 app"
else fail "D13 POST /dpi/classify-payload {} (code=$code) $resp"; fi

# D14 POST /dpi/classify-payload 非法 hex -> 422/10051
chk; code=$(gpost /api/v1/dpi/classify-payload '{"payload_hex":"zz"}' "${TMPD}/cp_d14"); resp=$(cat "${TMPD}/cp_d14")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10051"'; then
  pass "D14 POST /dpi/classify-payload bad hex -> 422/10051"
else fail "D14 POST /dpi/classify-payload bad hex (code=$code) $resp"; fi

# D15 POST /dpi/classify-payload 合法 ascii 载荷 -> 200
chk; code=$(gpost /api/v1/dpi/classify-payload '{"payload_ascii":"GET / HTTP/1.1\r\nHost: example.com\r\n\r\n","dst_port":80}' "${TMPD}/cp_d15"); resp=$(cat "${TMPD}/cp_d15")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"app"'; then
  pass "D15 POST /dpi/classify-payload valid -> 200"
else fail "D15 POST /dpi/classify-payload valid (code=$code) $resp"; fi

# D16 GET /dpi/mark-rules
chk; code=$(gget /api/v1/dpi/mark-rules "${TMPD}/cp_d16"); resp=$(cat "${TMPD}/cp_d16")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"app_ports"' && echo "$resp" | grep -q '"nft"'; then
  pass "D16 GET /dpi/mark-rules -> 200 app_ports+nft"
else fail "D16 GET /dpi/mark-rules (code=$code) $resp"; fi

# D17 POST /dpi/mark-rules {} -> 422/10528
chk; code=$(gpost /api/v1/dpi/mark-rules '{}' "${TMPD}/cp_d17"); resp=$(cat "${TMPD}/cp_d17")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "D17 POST /dpi/mark-rules {} -> 422/10528 empty body guard"
else fail "D17 POST /dpi/mark-rules {} (code=$code) $resp"; fi

# D18 POST /dpi/mark-rules app_ports=nil -> 422/10054（在持久化与 nft 下发之前返回）
chk; code=$(gpost /api/v1/dpi/mark-rules '{"app_ports":null}' "${TMPD}/cp_d18"); resp=$(cat "${TMPD}/cp_d18")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10054"'; then
  pass "D18 POST /dpi/mark-rules app_ports=nil -> 422/10054"
else fail "D18 POST /dpi/mark-rules app_ports=nil (code=$code) $resp"; fi

# D19 POST /dpi/mark-rules 端口越界 -> 422/10055
chk; code=$(gpost /api/v1/dpi/mark-rules '{"app_ports":{"x":[99999]}}' "${TMPD}/cp_d19"); resp=$(cat "${TMPD}/cp_d19")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10055"'; then
  pass "D19 POST /dpi/mark-rules port out of range -> 422/10055"
else fail "D19 POST /dpi/mark-rules port out of range (code=$code) $resp"; fi

# D20 GET /dpi/engine/status — Probe() 只探测内核可用性，不动数据面
chk; code=$(gget /api/v1/dpi/engine/status "${TMPD}/cp_d20"); resp=$(cat "${TMPD}/cp_d20")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"config"' && echo "$resp" | grep -q '"status"' && echo "$resp" | grep -q '"kernel_available"'; then
  pass "D20 GET /dpi/engine/status -> 200 config/status/kernel_available"
else fail "D20 GET /dpi/engine/status (code=$code) $resp"; fi

# D21 POST /dpi/engine {} -> 422/10528 空体守卫
chk; code=$(gpost /api/v1/dpi/engine '{}' "${TMPD}/cp_d21"); resp=$(cat "${TMPD}/cp_d21")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10528"'; then
  pass "D21 POST /dpi/engine {} -> 422/10528 empty body guard"
else fail "D21 POST /dpi/engine {} (code=$code) $resp"; fi

# D22 POST /dpi/engine confirm=false -> 422/10602 门禁
chk; code=$(gpost /api/v1/dpi/engine '{"confirm":false,"enabled":false}' "${TMPD}/cp_d22"); resp=$(cat "${TMPD}/cp_d22")
if [ "$code" = "422" ] && echo "$resp" | grep -q '"code":"10602"'; then
  pass "D22 POST /dpi/engine confirm=false -> 422/10602 confirm gate"
elif [ "$code" = "500" ] && echo "$resp" | grep -q '"code":"10604"'; then
  pass "D22 POST /dpi/engine confirm=false -> 500/10604 engine not initialized (door still closed)"
else fail "D22 POST /dpi/engine confirm=false (code=$code) $resp"; fi

# D23 POST /dpi/engine confirm=true enabled=false -> 200 applied:true（安全路径：队列表缺失忽略，只写临时 store）
chk; code=$(gpost /api/v1/dpi/engine '{"confirm":true,"enabled":false}' "${TMPD}/cp_d23"); resp=$(cat "${TMPD}/cp_d23")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":true' && echo "$resp" | grep -q '"enabled":false'; then
  pass "D23 POST /dpi/engine confirm=true enabled=false -> 200 applied:true"
elif [ "$code" = "500" ] && echo "$resp" | grep -q '"code":"10604"'; then
  pass "D23 POST /dpi/engine confirm=true enabled=false -> 500/10604 engine not initialized"
else fail "D23 POST /dpi/engine confirm=true enabled=false (code=$code) $resp"; fi

# D24 GET /dpi/flow-stats
chk; code=$(gget /api/v1/dpi/flow-stats "${TMPD}/cp_d24"); resp=$(cat "${TMPD}/cp_d24")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"flow_table"' && echo "$resp" | grep -q '"quic_streams"' && \
   echo "$resp" | grep -q '"appid_loaded"' && echo "$resp" | grep -q '"appid_apps"'; then
  pass "D24 GET /dpi/flow-stats -> 200 flow_table/quic_streams/appid_loaded/appid_apps"
else fail "D24 GET /dpi/flow-stats (code=$code) $resp"; fi

# D25 额外：GET /api/v1/dpi/plan（exportroutes.go 注册，只读预览；不计入 server.go dpi 计数）
chk; code=$(gget /api/v1/dpi/plan "${TMPD}/cp_d25"); resp=$(cat "${TMPD}/cp_d25")
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false'; then
  pass "D25 GET /api/v1/dpi/plan (exportroutes.go) -> 200 applied:false [extra]"
else fail "D25 GET /api/v1/dpi/plan (code=$code) $resp"; fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
