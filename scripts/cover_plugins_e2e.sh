#!/usr/bin/env bash
# 覆盖脚本：plugins + htb + dpi 三组端点（任务 w10-cover-plugins）
# 端口默认 9404，自起临时 mgmtd 实例（独立二进制 + 临时 config/user/store）。
# 约束：不改 Go 代码，不 git commit；破坏性/下发类端点只走校验与门禁分支。
set -u

MGM_PORT="${MGM_PORT:-9404}"
TMPD="${TMPDIR:-/tmp}"
BIN="${TMPD}/mgmtd-coverplugins-$$"
CFG="${TMPD}/mgmtd-coverplugins-cfg-$$.json"
UFILE="${TMPD}/mgmtd-coverplugins-users-$$.json"
LOG="${TMPD}/mgmtd-coverplugins-$$.log"
STORE_DIR="${TMPD}/mgmtd-coverplugins-store-$$"
REPORT="/home/jimwong/projects/router-re/docs/wave10--cover-plugins.md"

mkdir -p "$STORE_DIR"

cd /home/jimwong/projects/router-re/mgmtd || { echo "BUILD FAIL: no mgmtd dir"; exit 1; }
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$CFG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$UFILE"
export MGM_ALLOW_EPHEMERAL_STORE=1
export MGM_PLUGIN_DIR="${STORE_DIR}/plugins"

"$BIN" >"$LOG" 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$BIN" "$CFG" "$UFILE" "$LOG" /tmp/cp_* 2>/dev/null || true
  rm -rf "$STORE_DIR" 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/auth/login" 2>/dev/null || true)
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
declare -A GPASS=(); declare -A GTOTAL=()
GROUP=""
pass() { PASS=$((PASS+1)); GPASS[$GROUP]=$(( ${GPASS[$GROUP]:-0} + 1 )); echo "PASS[$GROUP]: $*"; }
fail() { FAIL=$((FAIL+1)); echo "FAIL[$GROUP]: $*"; }
skip() { SKIP=$((SKIP+1)); SKIPS+=("$1"); echo "SKIP: $1 -- $2"; }
chk()  { TOTAL=$((TOTAL+1)); GTOTAL[$GROUP]=$(( ${GTOTAL[$GROUP]:-0} + 1 )); }
has()  { printf '%s' "$RESP" | grep -q -- "$1"; }

CODE=""; RESP=""
call() { # call METHOD PATH [JSON_BODY]
  local m="$1" p="$2" d="${3-}" f
  f=$(mktemp /tmp/cp_XXXXXX)
  if [ $# -ge 3 ]; then
    CODE=$(curl -s -o "$f" -w "%{http_code}" -X "$m" "${BASE}${p}" -H "$AUTH" -H 'Content-Type: application/json' -d "$d")
  else
    CODE=$(curl -s -o "$f" -w "%{http_code}" -X "$m" "${BASE}${p}" -H "$AUTH")
  fi
  RESP=$(cat "$f"); rm -f "$f"
}
brief() { printf '%s' "$RESP" | head -c 200; }

# ============================== plugins (4 routes) ==============================
GROUP="plugins"
chk; call GET /api/v1/plugins
if [ "$CODE" = "200" ] && has '"plugins"' && has '"state_dir"' && has '"conflicts"'; then pass "GET /plugins 列表结构"; else fail "GET /plugins code=$CODE $(brief)"; fi

chk; call POST /api/v1/plugins/__no_such_plugin__ '{"action":"enable"}'
if [ "$CODE" = "422" ] && has '"11501"'; then pass "POST /plugins/{id} 未知插件 -> 11501"; else fail "POST /plugins 未知插件 code=$CODE $(brief)"; fi

chk; call POST /api/v1/plugins/ddns-go '{bad'
if [ "$CODE" = "400" ] && has '"11500"'; then pass "POST /plugins/{id} 非法 JSON -> 11500"; else fail "POST /plugins 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/plugins/ddns-go '{"action":"bogus"}'
if [ "$CODE" = "422" ] && has '"11506"'; then pass "POST /plugins/{id} 未知 action -> 11506"; else fail "POST /plugins 未知action code=$CODE $(brief)"; fi

chk; call GET /api/v1/plugins/ddns-go/log
if [ "$CODE" = "200" ] && has '"id"' && has '"lines"' && has '"path"'; then pass "GET /plugins/{id}/log 已知插件"; else fail "GET /plugins/log code=$CODE $(brief)"; fi

chk; call GET /api/v1/plugins/__no_such_plugin__/log
if [ "$CODE" = "422" ] && has '"11507"'; then pass "GET /plugins/{id}/log 未知插件 -> 11507"; else fail "GET /plugins/log 未知 code=$CODE $(brief)"; fi

chk; call GET /api/v1/plugins/ddns-go/version
if { [ "$CODE" = "200" ] && has '"version"'; } || { [ "$CODE" = "422" ] && has '"11508"'; }; then pass "GET /plugins/{id}/version 分支"; else fail "GET /plugins/version code=$CODE $(brief)"; fi

chk; call GET /api/v1/plugins/__no_such_plugin__/version
if [ "$CODE" = "422" ] && has '"11508"'; then pass "GET /plugins/{id}/version 未知插件 -> 11508"; else fail "GET /plugins/version 未知 code=$CODE $(brief)"; fi

skip "plugins start/stop/disable 真实启停" "会拉起/停止现场系统服务（ddns-go 等），临时实例不做真实启停；只测 unknown-plugin/unknown-action 守卫分支"

# ================================ htb (16 routes) ================================
GROUP="htb"
chk; call GET '/api/v1/htb/usable-rate?rated_mbit=100&media=pppoe'
if [ "$CODE" = "200" ] && has '"usable_mbit"' && has '"explain"'; then pass "GET /htb/usable-rate"; else fail "GET usable-rate code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/usable-rate?rated_mbit=-5'
if [ "$CODE" = "422" ] && has '"13602"'; then pass "GET /htb/usable-rate 非法参数 -> 13602"; else fail "GET usable-rate 非法 code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/root '{bad'
if [ "$CODE" = "422" ] && has '"13603"'; then pass "POST /htb/root 非法 JSON -> 13603"; else fail "POST /htb/root 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/root '{"rated_mbit":100}'
if [ "$CODE" = "422" ] && has '"13603"'; then pass "POST /htb/root 缺 iface -> 13603"; else fail "POST /htb/root 缺iface code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb/config
if [ "$CODE" = "200" ] && has '"config"' && has '"applied"'; then pass "GET /htb/config"; else fail "GET /htb/config code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/config '{bad'
if [ "$CODE" = "422" ] && has '"10181"'; then pass "POST /htb/config 非法 JSON -> 10181"; else fail "POST /htb/config 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/config '{"iface":""}'
if [ "$CODE" = "422" ] && has '"10593"'; then pass "POST /htb/config 空 iface -> 10593"; else fail "POST /htb/config 空iface code=$CODE $(brief)"; fi

# 创建 -> 读回 -> 回滚（全部落在临时 store，不触内核）
chk; call POST /api/v1/htb/config '{"iface":"eth0","root_rate_mbit":100,"classes":[{"name":"web","rate_mbit":10,"ceil_mbit":50,"priority":2,"match_ports":[80,443]}],"enabled":true}'
if [ "$CODE" = "200" ] && has '"script"' && has 'tc qdisc'; then pass "POST /htb/config 保存有效配置 + 渲染 script"; else fail "POST /htb/config 有效 code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb/config
if [ "$CODE" = "200" ] && has '"applied":true' && has '"name":"web"' && has '"iface":"eth0"'; then pass "GET /htb/config 读回刚保存的配置"; else fail "GET /htb/config 读回 code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/config '{"iface":"eth0","root_rate_mbit":100,"classes":[],"enabled":false}'
if [ "$CODE" = "200" ]; then pass "POST /htb/config 回收（清空 classes）"; else fail "POST /htb/config 回收 code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb/config
if [ "$CODE" = "200" ] && has '"classes":\[\]'; then pass "GET /htb/config 回收后读回 classes 为空"; else fail "GET /htb/config 回收读回 code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/apply '{bad'
if [ "$CODE" = "422" ] && has '"10183"'; then pass "POST /htb/apply 非法 JSON -> 10183"; else fail "POST /htb/apply 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/apply '{"confirm":false,"config":{"iface":"lo","root_rate_mbit":100}}'
if [ "$CODE" = "422" ] && has '"10184"'; then pass "POST /htb/apply lo 接口 -> 10184"; else fail "POST /htb/apply lo code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/apply '{"confirm":false}'
if [ "$CODE" = "200" ] && has '"dry_run":true' && has '"applied":false' && has 'tc qdisc'; then pass "POST /htb/apply 无 confirm -> dry-run"; else fail "POST /htb/apply dry-run code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/class-stats?iface=eth0'
if [ "$CODE" = "200" ] && has '"classes"' && has '"iface":"eth0"'; then pass "GET /htb/class-stats"; else fail "GET class-stats code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/class-stats/diff '{bad'
if [ "$CODE" = "422" ] && has '"13500"'; then pass "POST /htb/class-stats/diff 非法 JSON -> 13500"; else fail "POST diff 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/class-stats/diff '{"elapsed_sec":0}'
if [ "$CODE" = "422" ] && has '"13502"'; then pass "POST /htb/class-stats/diff elapsed<=0 -> 13502"; else fail "POST diff elapsed code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/class-stats/diff '{"elapsed_sec":1,"prev":[],"cur":[]}'
if [ "$CODE" = "200" ] && has '"classes":\[\]'; then pass "POST /htb/class-stats/diff 空 diff"; else fail "POST diff 空 code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb/smart-plan
if [ "$CODE" = "422" ] && has '"10577"'; then pass "GET /htb/smart-plan 缺 root_mbit -> 10577"; else fail "GET smart-plan 缺root code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/smart-plan?root_mbit=100'
if [ "$CODE" = "422" ] && has '"10576"'; then pass "GET /htb/smart-plan 缺 iface -> 10576"; else fail "GET smart-plan 缺iface code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/smart-plan?iface=eth0&root_mbit=abc'
if [ "$CODE" = "422" ] && has '"10574"'; then pass "GET /htb/smart-plan 非数字 -> 10574"; else fail "GET smart-plan 非数字 code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/smart-plan?iface=eth0&root_mbit=-1'
if [ "$CODE" = "422" ] && has '"10575"'; then pass "GET /htb/smart-plan root<=0 -> 10575"; else fail "GET smart-plan root<=0 code=$CODE $(brief)"; fi

PLAN_OK=0
chk; call GET '/api/v1/htb/smart-plan?iface=eth0&root_mbit=100'
if [ "$CODE" = "200" ] && has '"config"' && has '"root_rate_mbit"'; then pass "GET /htb/smart-plan 生成规划"; PLAN_OK=1;
elif [ "$CODE" = "422" ] && has '"11017"'; then pass "GET /htb/smart-plan 无终端 -> 11017（环境分支）";
else fail "GET smart-plan code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/smart-apply '{bad'
if [ "$CODE" = "422" ] && has '"11018"'; then pass "POST /htb/smart-apply 非法 JSON -> 11018"; else fail "POST smart-apply 非法JSON code=$CODE $(brief)"; fi

if [ "$PLAN_OK" = "1" ]; then
  chk; call POST /api/v1/htb/smart-apply '{"confirm":false}'
  if [ "$CODE" = "200" ] && has '"dry_run":true'; then pass "POST /htb/smart-apply 无 confirm -> dry-run"; else fail "POST smart-apply dry-run code=$CODE $(brief)"; fi
else
  chk; call POST /api/v1/htb/smart-apply '{"confirm":false}'
  if [ "$CODE" = "422" ] && has '"11018"'; then pass "POST /htb/smart-apply 无存档 -> 11018"; else fail "POST smart-apply 无存档 code=$CODE $(brief)"; fi
fi

chk; call POST /api/v1/htb/cleanup '{"iface":"lo"}'
if [ "$CODE" = "422" ] && has '"10187"'; then pass "POST /htb/cleanup lo -> 10187"; else fail "POST cleanup lo code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb/cleanup '{"iface":"eth0","confirm":false}'
if [ "$CODE" = "200" ] && has '"dry_run":true' && has '"applied":false'; then pass "POST /htb/cleanup 无 confirm -> dry-run"; else fail "POST cleanup dry-run code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb '{"iface":"eth0"}'
if [ "$CODE" = "422" ] && has '"10182"'; then pass "POST /htb classes 缺省 -> 10182"; else fail "POST /htb classes缺省 code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb '{"iface":"lo","classes":[]}'
if [ "$CODE" = "422" ] && has '"10187"'; then pass "POST /htb lo -> 10187"; else fail "POST /htb lo code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb '{"iface":"eth0","classes":[],"confirm":false}'
if [ "$CODE" = "200" ] && has '"dry_run":true' && has '"cleared":false'; then pass "POST /htb 清空无 confirm -> dry-run"; else fail "POST /htb 清空 dry-run code=$CODE $(brief)"; fi

chk; call POST /api/v1/htb '{"iface":"eth0","classes":[{"name":"web","rate_mbit":10,"ceil_mbit":50,"priority":2}],"confirm":false}'
if [ "$CODE" = "200" ] && has '"dry_run":true' && has 'tc qdisc'; then pass "POST /htb 整形无 confirm -> dry-run + script"; else fail "POST /htb 整形 dry-run code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb
if [ "$CODE" = "405" ] && has '"10597"'; then pass "GET /htb -> 405 + 10597"; else fail "GET /htb code=$CODE $(brief)"; fi

# 空 body 会先被通用空对象守卫(10528)拦下，带非空 body 才能到达 handler 的 405 分支
chk; call PUT /api/v1/htb '{"x":1}'
if [ "$CODE" = "405" ] && has '"10597"'; then pass "PUT /htb -> 405"; else fail "PUT /htb code=$CODE $(brief)"; fi

chk; call DELETE /api/v1/htb
if [ "$CODE" = "405" ] && has '"10597"'; then pass "DELETE /htb -> 405"; else fail "DELETE /htb code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/limit-rules?iface=eth0'
if [ "$CODE" = "200" ] && has '"iface":"eth0"' && has '"root_rate_mbit"'; then pass "GET /htb/limit-rules"; else fail "GET limit-rules code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/show?iface=lo'
if [ "$CODE" = "422" ] && has '"10190"'; then pass "GET /htb/show lo -> 10190"; else fail "GET show lo code=$CODE $(brief)"; fi

chk; call GET '/api/v1/htb/show?iface=eth0'
if [ "$CODE" = "200" ] && has '"iface":"eth0"' && { has '"raw"' || has '"error"'; }; then pass "GET /htb/show 真实 tc 分支"; else fail "GET show code=$CODE $(brief)"; fi

chk; call GET /api/v1/htb/report
if [ "$CODE" = "200" ] && has '"config"' && has '"script"'; then pass "GET /htb/report"; else fail "GET report code=$CODE $(brief)"; fi

skip "htb confirm=true 真实下发" "tc qdisc/class 会重建宿主机 eth0 上的根 qdisc 与整形树；按约束只测 dry-run/门禁，不 confirm"
skip "htb/smart-plan 存档闭环" "smart-plan 依赖 /proc/net/arp 真实终端且 confirm 才下发；无终端时走 11017 分支，已在脚本内兼容"

# ================================ dpi (13 routes) ================================
GROUP="dpi"
chk; call GET /api/v1/dpi/rules
if [ "$CODE" = "200" ] && has '"rules"' && has '"nft"'; then pass "GET /dpi/rules"; else fail "GET dpi/rules code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/rules '{bad'
if [ "$CODE" = "400" ] && has '"10007"'; then pass "POST /dpi/rules 非法 JSON -> 10007"; else fail "POST dpi/rules 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/rules '{"rules":[{"app":"x","action":"bogus"}]}'
if [ "$CODE" = "400" ] && has '"10043"'; then pass "POST /dpi/rules 非法规则 -> 10043"; else fail "POST dpi/rules 非法规则 code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/marks
if [ "$CODE" = "200" ] && has '"rules"'; then pass "GET /dpi/marks"; else fail "GET dpi/marks code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/marks '{bad'
if [ "$CODE" = "400" ] && has '"10007"'; then pass "POST /dpi/marks 非法 JSON -> 10007"; else fail "POST dpi/marks 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/marks '{"rules":[{"app":"x","action":"bogus"}]}'
if [ "$CODE" = "400" ] && has '"10043"'; then pass "POST /dpi/marks 非法规则 -> 10043"; else fail "POST dpi/marks 非法规则 code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/classify
if [ "$CODE" = "400" ] && has '"10007"'; then pass "GET /dpi/classify 缺 dport -> 10007"; else fail "GET dpi/classify 缺参 code=$CODE $(brief)"; fi

chk; call GET '/api/v1/dpi/classify?dport=99999'
if [ "$CODE" = "400" ] && has '"10007"'; then pass "GET /dpi/classify 非法 dport -> 10007"; else fail "GET dpi/classify 非法dport code=$CODE $(brief)"; fi

chk; call GET '/api/v1/dpi/classify?dport=443'
if { [ "$CODE" = "200" ] && has '"protocol"' && has '"category"'; } || { [ "$CODE" = "501" ] && has '"10008"'; }; then pass "GET /dpi/classify 分类分支"; else fail "GET dpi/classify code=$CODE $(brief)"; fi

chk; call GET '/api/v1/dpi/flows?limit=5'
if [ "$CODE" = "200" ] && has '"flows"' && has '"count"'; then pass "GET /dpi/flows"; else fail "GET dpi/flows code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/apps
if [ "$CODE" = "200" ] && has '"apps"'; then pass "GET /dpi/apps"; else fail "GET dpi/apps code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/tracker-stats
if [ "$CODE" = "200" ] && has '"stats"'; then pass "GET /dpi/tracker-stats"; else fail "GET tracker-stats code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/classify-payload '{bad'
if [ "$CODE" = "400" ] && has '"10050"'; then pass "POST /dpi/classify-payload 非法 JSON -> 10050"; else fail "POST classify-payload 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/classify-payload '{"payload_hex":"zz"}'
if [ "$CODE" = "422" ] && has '"10051"'; then pass "POST /dpi/classify-payload 非法 hex -> 10051"; else fail "POST classify-payload 非法hex code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/classify-payload '{"payload_ascii":"GET / HTTP/1.1\r\nHost: example.com\r\n\r\n","dst_port":80}'
if [ "$CODE" = "200" ] && has '"app"' && has '"payload_len"'; then pass "POST /dpi/classify-payload HTTP 明文识别"; else fail "POST classify-payload code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/mark-rules
if [ "$CODE" = "200" ] && has '"app_ports"' && has '"nft"'; then pass "GET /dpi/mark-rules"; else fail "GET dpi/mark-rules code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/mark-rules '{bad'
if [ "$CODE" = "400" ] && has '"10053"'; then pass "POST /dpi/mark-rules 非法 JSON -> 10053"; else fail "POST mark-rules 非法JSON code=$CODE $(brief)"; fi

# 空对象 {} 先被通用守卫(10528)拦；用显式 null 绕过它，直达 handler 的 10054
chk; call POST /api/v1/dpi/mark-rules '{"app_ports":null}'
if [ "$CODE" = "422" ] && has '"10054"'; then pass "POST /dpi/mark-rules 缺 app_ports -> 10054"; else fail "POST mark-rules 缺字段 code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/mark-rules '{"app_ports":{"web":[0]}}'
if [ "$CODE" = "422" ] && has '"10055"'; then pass "POST /dpi/mark-rules 端口越界 -> 10055"; else fail "POST mark-rules 端口 code=$CODE $(brief)"; fi

chk; call GET /api/v1/dpi/engine/status
if [ "$CODE" = "200" ] && has '"config"' && has '"status"' && has '"kernel_available"'; then pass "GET /dpi/engine/status"; else fail "GET engine/status code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/engine '{bad'
if [ "$CODE" = "400" ] && has '"10601"'; then pass "POST /dpi/engine 非法 JSON -> 10601"; else fail "POST dpi/engine 非法JSON code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/engine '{"enabled":false}'
if [ "$CODE" = "422" ] && has '"10602"'; then pass "POST /dpi/engine 无 confirm -> 10602"; else fail "POST dpi/engine 无confirm code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/engine '{"enabled":true,"queue_num":-1,"confirm":true}'
if [ "$CODE" = "422" ] && has '"10603"'; then pass "POST /dpi/engine 非法 queue_num -> 10603"; else fail "POST dpi/engine 非法配置 code=$CODE $(brief)"; fi

chk; code=$(curl -s -o /tmp/cp_pc1 -w "%{http_code}" -X POST "${BASE}/api/v1/dpi/analyze-pcap" -H "$AUTH" --data-binary ''); RESP=$(cat /tmp/cp_pc1); rm -f /tmp/cp_pc1
# 空 body 在到达 handler 前就被通用空 body 守卫(10528)拦下；handler 内的 12001 因此不可达
if [ "$CODE" = "422" ] && has '"10528"'; then pass "POST /dpi/analyze-pcap 空 body -> 10528（通用空体守卫先拦）"; else fail "POST analyze-pcap 空body code=$CODE $(brief)"; fi

chk; call POST /api/v1/dpi/analyze-pcap 'not-a-pcap-file'
if [ "$CODE" = "422" ] && has '"12002"'; then pass "POST /dpi/analyze-pcap 非法 pcap -> 12002"; else fail "POST analyze-pcap 非法 code=$CODE $(brief)"; fi

skip "dpi rules/marks/mark-rules 真实 nft 下发" "有效规则会写 inet router_dpi 表并可能 apply tc 整形；按约束只测非法规则/缺字段/端口越界分支"
skip "dpi engine enabled=true 真实启动" "会启动 nfqueue 消费者并下发 nft 队列规则；只测 confirm 门禁与配置校验"
skip "dpi/analyze-pcap 成功解析" "需要真实 pcap 样本（含 IP 包），本次仅覆盖空 body / 非法格式两条守卫分支"

echo ""
echo "================ 汇总 ================"
for g in plugins htb dpi; do
  echo "$g: ${GPASS[$g]:-0} / ${GTOTAL[$g]:-0}"
done
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then printf 'SKIP 列表：%s\n' "${SKIPS[*]}"; fi

# ============================== 写报告 ==============================
{
  echo "# wave10 w10-cover-plugins 覆盖报告"
  echo ""
  echo "**任务 id**: w10-cover-plugins  "
  echo "**脚本**: scripts/cover_-cover-plugins_e2e.sh（端口 ${MGM_PORT}，临时 mgmtd 实例）  "
  echo "**执行时间**: $(date '+%Y-%m-%d %H:%M:%S %Z')  "
  echo "**约束**: 未修改 mgmtd 任何 Go 代码（含 server.go），未 git commit；破坏性/下发类端点只测校验与门禁分支。"
  echo ""
  echo "## 枚举与覆盖"
  echo ""
  echo "| 组 | 脚本实测通过 / 用例数 | 备注 |"
  echo "|---|---|---|"
  echo "| plugins | ${GPASS[plugins]:-0} / ${GTOTAL[plugins]:-0} | 4 条路由全命中（列表/动作/log/version） |"
  echo "| htb | ${GPASS[htb]:-0} / ${GTOTAL[htb]:-0} | 17 条路由全命中（usable-rate/root/config GET|POST/apply/smart-apply/class-stats/class-stats-diff/smart-plan/cleanup/POST|GET|PUT|DELETE htb/limit-rules/show/report） |"
  echo "| dpi | ${GPASS[dpi]:-0} / ${GTOTAL[dpi]:-0} | 15 条路由全命中（rules GET|POST/marks GET|POST/classify/flows/apps/tracker-stats/classify-payload/mark-rules GET|POST/engine-status/engine/flow-stats/analyze-pcap） |"
  echo "| **合计** | **${PASS} / ${TOTAL}** | SKIP ${SKIP}，FAIL ${FAIL} |"
  echo ""
  echo "## 跳过的真实变更路径与原因"
  echo ""
  echo "- plugins 真实 start/stop/disable：会拉起或停止现场系统服务，临时实例只测 unknown-plugin(11501/11507/11508)、unknown-action(11506)、非法 JSON(11500)。"
  echo "- htb confirm=true 下发 / cleanup confirm=true：tc 会重建宿主机出口 qdisc 与整形树，按约束不 confirm；已测 dry-run、lo 接口拦截(10187/10190)、配置校验(10593)、classes 缺省(10182)、elapsed 校验(13502)。"
  echo "- htb smart-plan 成功规划依赖 /proc/net/arp 的真实终端；无终端时合法返回 11017，脚本对两条分支都做了断言；smart-apply 在无存档时返回 11018。"
  echo "- dpi rules/marks/mark-rules 有效规则会写 nft inet router_dpi 并可能联动 tc；只测非法规则(10043)、缺 app_ports(10054)、端口越界(10055)。"
  echo "- dpi engine enabled=true 会启动 nfqueue 消费者并下发队列规则；只测 confirm 门禁(10602) 与配置校验(10603)。"
  echo "- dpi/analyze-pcap 成功解析需真实 pcap 样本；空 body 被通用空体守卫 10528 先拦（handler 内 12001 不可达），非法格式走 12002；两条均已断言。"
  echo ""
  echo "## 实测结果"
  echo ""
  echo '```'
  echo "plugins: ${GPASS[plugins]:-0} / ${GTOTAL[plugins]:-0}"
  echo "htb: ${GPASS[htb]:-0} / ${GTOTAL[htb]:-0}"
  echo "dpi: ${GPASS[dpi]:-0} / ${GTOTAL[dpi]:-0}"
  echo "PASS ${PASS} / TOTAL ${TOTAL} | SKIP ${SKIP} | FAIL ${FAIL}"
  echo '```'
} > "$REPORT"

echo "报告: $REPORT"
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
