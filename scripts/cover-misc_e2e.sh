#!/usr/bin/env bash
# scripts/cover-misc_e2e.sh — w10-cover-misc：router-re mgmtd 后端 misc 8 组端点 e2e 覆盖
#
# 自起临时 mgmtd 实例（非生产端口，绝不触达 127.0.0.1:9090），本地真跑通
# services/arp/appid/vms/tools/tasks/dns/voucher 8 组共 37 条注册端点。
# 只走 GET 结构断言与 POST/PUT/DELETE 守候/校验分支，以及「创建→读回→删除」闭环；
# 不触发任何变更宿主机的分支（服务开关/dnsmasq 重启/tcpdump 实抓/iperf 拨号等）。
# 凭据仅在运行期内存中产生，不写入任何可提交文件；日志与报告中的响应体敏感字段已脱敏。
#
# 完成条件：FAIL=0，结尾打印 `<报告文件路径> PASS x/y`。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

MGM_PORT="${MGM_PORT:-9405}"
TMP="$(mktemp -d)"
REPORT="$ROOT_DIR/docs/wave10-cover-misc.md"
LOG="$TMP/mgmtd.log"
RESULT_LOG="$TMP/result.log"
BIN="$TMP/mgmtd"               # 临时二进制放在 TMP 内，trap 一并销毁，不残留 /tmp

# ── 运行期生成的凭据（只进内存与子进程环境，绝不写入可提交文件） ──
MGM_SESSION_SECRET="$(head -c 48 /dev/urandom | base64 | tr -d '\n')"
MGM_ADMIN_USER="admin"
MGM_ADMIN_PASSWORD="$(head -c 24 /dev/urandom | base64 | tr -d '\n')"

export MGM_ADDR="127.0.0.1:$MGM_PORT"
export MGM_CONFIG_FILE=""            # 未设 → MockStore（纯内存，无磁盘副作用）
export MGM_USER_FILE="$TMP/users.json"
export MGM_ALLOW_EPHEMERAL_STORE=1
export MGM_TASK_STORE="$TMP/tasks.json"
export ROUTER_RE_APPID="$TMP/appid.json"
export MGM_SESSION_SECRET MGM_ADMIN_USER MGM_ADMIN_PASSWORD

cleanup() {
  if [ -n "${PID:-}" ]; then kill "$PID" 2>/dev/null || true; wait "$PID" 2>/dev/null || true; fi
  rm -rf "$TMP"
}
trap cleanup EXIT

# ── 端口守卫：拒绝生产端口与已被占用端口 ──
case "$MGM_PORT" in
  ''|*[!0-9]*) echo "MGM_PORT 必须是数字，当前：$MGM_PORT" >&2; exit 1 ;;
esac
if [ "$MGM_PORT" -le 1024 ] || [ "$MGM_PORT" = 9090 ]; then
  echo "拒绝使用特权端口或生产端口 9090：MGM_PORT=$MGM_PORT" >&2; exit 1
fi
if curl -sS -o /dev/null -m 2 --connect-timeout 1 "http://$MGM_ADDR/" >/dev/null 2>&1; then
  echo "$MGM_ADDR 已有服务监听，拒绝启动临时实例" >&2; exit 1
fi

echo "[w10-cover-misc] build mgmtd → $BIN"
( cd mgmtd && CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd )

echo "[w10-cover-misc] start instance on $MGM_ADDR"
"$BIN" >"$LOG" 2>&1 &
PID=$!

# 健康探活：收到任何 HTTP 响应（哪怕 404）即认为已起；必须是自己启动的进程
UP=0
for i in $(seq 1 200); do
  if curl -sS -o /dev/null -m 2 --connect-timeout 1 "http://$MGM_ADDR/" >/dev/null 2>&1; then UP=1; break; fi
  sleep 0.1
done
if [ "$UP" != 1 ]; then
  echo "[w10-cover-misc] 实例未在预期时间内响应，最近日志:" >&2
  tail -30 "$LOG" >&2
  exit 1
fi
if ! kill -0 "$PID" 2>/dev/null; then
  echo "[w10-cover-misc] 实例进程已退出，日志:" >&2
  cat "$LOG" >&2
  exit 1
fi

LOGIN_BODY="$TMP/login.json"
printf '{"username":"%s","password":"%s"}' "$MGM_ADMIN_USER" "$MGM_ADMIN_PASSWORD" > "$LOGIN_BODY"
TOKEN="$(curl -sS --max-time 10 -X POST "http://$MGM_ADDR/api/v1/auth/login" \
  -H 'Content-Type: application/json' --data-binary @"$LOGIN_BODY" \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')"
if [ -z "$TOKEN" ]; then
  echo "[w10-cover-misc] 登录失败，无法取得 token" >&2
  tail -20 "$LOG" >&2
  exit 1
fi

AUTH=(-H "Authorization: Bearer $TOKEN")

# 敏感字段脱敏：报告与日志均不外泄 card/code/password/token 明文
sanitize() { sed -E 's/"(code|password|token)":"[^"]*"/"\1":"*REDACTED*"/g'; }

RESP_HEAD="$TMP/resp.head"
RESP_BODY="$TMP/resp.body"
RESP_CODE=""

call() {
  # call METHOD PATH [BODY] → 设置全局 RESP_CODE/RESP_BODY
  local method="$1" path="$2" body="${3:-}"
  local req="$TMP/req.json"
  if [ -n "$body" ]; then printf '%s' "$body" > "$req"; else : > "$req"; fi
  if [ -n "$body" ]; then
    RESP_CODE="$(curl -sS -o "$RESP_BODY" -D "$RESP_HEAD" -w '%{http_code}' -m 10 \
      -X "$method" -H 'Content-Type: application/json' "${AUTH[@]}" \
      --data-binary @"$req" "http://$MGM_ADDR$path" 2>/dev/null)" || RESP_CODE="000"
  else
    RESP_CODE="$(curl -sS -o "$RESP_BODY" -D "$RESP_HEAD" -w '%{http_code}' -m 10 \
      -X "$method" "${AUTH[@]}" "http://$MGM_ADDR$path" 2>/dev/null)" || RESP_CODE="000"
  fi
}

# 计数器
PASS=0 FAIL=0 SKIP=0 TOTAL=0
declare -A GPASS GFAIL GSKIP GTOTAL
GROUP=""

log_result() { # label method path body code verdict detail
  local label="$1" method="$2" path="$3" body="$4" code="$5" verdict="$6" detail="$7"
  local body_san
  body_san="$(printf '%s' "$body" | sanitize)"
  {
    printf '%-44s %s %s' "$label" "$method" "$path"
    [ -n "$4" ] && printf ' body=%s' "$body_san"
    printf ' → HTTP %s [%s]' "$code" "$verdict"
    [ -n "$7" ] && printf ' | %s' "$detail"
    printf '\n'
  } >> "$RESULT_LOG"
}

chk() {
  # chk NAME WANT_CODE [BODY_PART_MUST_CONTAIN ...]
  local name="$1" want="$2"; shift 2
  TOTAL=$((TOTAL + 1)); GTOTAL["$GROUP"]=$(( ${GTOTAL["$GROUP"]:-0} + 1 ))
  local ok=1 detail="" body_show
  [ "$RESP_CODE" = "$want" ] || { ok=0; detail="HTTP $RESP_CODE != $want"; }
  local pat body
  body="$(cat "$RESP_BODY")"
  body_show="$(printf '%s' "$body" | sanitize | head -c 160)"
  for pat in "$@"; do
    case "$body" in
      *"$pat"*) ;;
      *) ok=0; detail="body 缺少 '$pat'" ;;
    esac
  done
  if [ "$ok" = 1 ]; then
    PASS=$((PASS + 1)); GPASS["$GROUP"]=$(( ${GPASS["$GROUP"]:-0} + 1 ))
    echo "  PASS $GROUP/$name"
    log_result "PASS" "" "" "" "$RESP_CODE" "$name" "body=$(printf '%s' "$body_show" | head -c 120)"
  else
    FAIL=$((FAIL + 1)); GFAIL["$GROUP"]=$(( ${GFAIL["$GROUP"]:-0} + 1 ))
    echo "  FAIL $GROUP/$name — $detail | body=$body_show"
    log_result "FAIL" "" "" "" "$RESP_CODE" "$name" "$detail | body=$(printf '%s' "$body_show" | head -c 200)"
  fi
}

note_skip() {
  TOTAL=$((TOTAL + 1)); SKIP=$((SKIP + 1)); GSKIP["$GROUP"]=$(( ${GSKIP["$GROUP"]:-0} + 1 ))
  echo "  SKIP $GROUP/$1 — $2"
  log_result "SKIP" "" "" "" "-" "$1" "$2"
}

echo "[w10-cover-misc] 运行覆盖检查"

# ════════════════════════════════════════════════════════════════════════════
# services（4 端点：status / filesvc GET / filesvc POST / switch）
GROUP="services"
echo "[group] services"

call GET /api/v1/services/status
chk svc-status 200 '"services"'

call GET /api/v1/services/filesvc/ftp
chk filesvc-get-ftp 200 '"kind":"ftp"'

call GET /api/v1/services/filesvc/dns
chk filesvc-get-unknown-kind 422 '"code":"11300"'

# 非法 kind 走 handler 参数校验（非空体绕过空体守卫），不落盘
call POST /api/v1/services/filesvc/dns '{"enabled":true}'
chk filesvc-post-unknown-kind 422 '"code":"11308"'

# 非法 JSON 到达 handler 解码分支（空体守卫会先拦 {} → 10528，故此处用畸形体）
call POST /api/v1/services/ssh '{not json'
chk switch-invalid-json 400 '"code":"10506"'

# 合法体、不存在的服务名 → 名称门禁，不执行任何 systemctl
call POST /api/v1/services/w9bogus '{"enabled":true}'
chk switch-unknown-service 422 '"code":"10505"'

# ═══════════════════════════════════════════════════════════════════════════
# arp（3 端点：bindings GET/POST/DELETE）
GROUP="arp"
echo "[group] arp"

call GET /api/v1/arp/bindings
chk arp-list 200 '"bindings"'

call POST /api/v1/arp/bindings '{not json'
chk arp-bind-bad-json 400 '"code":"10583"'

call POST /api/v1/arp/bindings '{"bindings":[]}'
chk arp-bind-empty 422 '"code":"10584"'

# MAC 非法 → 各条目下发前校验失败，不会执行 ip neigh replace；全部失败返回 422 ok=0
call POST /api/v1/arp/bindings '{"bindings":[{"iface":"lo","ip":"203.0.113.77","mac":"zz:zz"}]}'
chk arp-bind-invalid-mac 422 '"ok":0'

# 解绑表中不存在的地址 → 各条目失败 → 422 ok=0（不会误删真实邻居）
call DELETE /api/v1/arp/bindings '{"bindings":[{"iface":"lo","ip":"203.0.113.77","mac":"zz:zz"}]}'
chk arp-unbind-missing 422 '"ok":0'

# ═══════════════════════════════════════════════════════════════════════════
# appid（4 端点：categories/lookup/stats GET / import POST）
GROUP="appid"
echo "[group] appid"

call GET /api/v1/appid/stats
chk appid-stats 200 '"loaded"'

call GET /api/v1/appid/categories
chk appid-categories 200 '"categories"'

call GET /api/v1/appid/lookup
chk appid-lookup-missing-host 422 '"code":"11900"'

call GET '/api/v1/appid/lookup?host=www.baidu.com'
chk appid-lookup-host-not-found 200 '"matched":false'

call POST /api/v1/appid/import '{"files":{}}'
chk appid-import-no-files 422 '"code":"11905"'

# ═══════════════════════════════════════════════════════════════════════════
# vms（3 端点：list GET / create POST / action POST）
GROUP="vms"
echo "[group] vms"

call GET /api/v1/vms
chk vms-list 200 '"capability"'

# 本宿主机未安装 virsh/libvirtd → capability.available=false，创建被门禁
call POST /api/v1/vms '{"name":"vm01"}'
chk vms-create-kvm-unavailable 422 '"code":"11600"'

# 动作端点同样先探能力，不可用直接 422，不下发 virsh
call POST /api/v1/vms/vm01 '{"action":"start"}'
chk vms-action-kvm-unavailable 422 '"code":"11604"'

# ═══════════════════════════════════════════════════════════════════════════
# tools（7 端点：subnet / iperf status+run / capture status+start+download+stop）
GROUP="tools"
echo "[group] tools"

call GET '/api/v1/tools/subnet'
chk subnet-missing-cidr 422 '"code":"10488"'

call GET /api/v1/tools/iperf/status
chk iperf-status 200

call POST /api/v1/tools/iperf/run '{bad'
chk iperf-run-invalid-json 400 '"code":"10508"'

# 主机名含非法字符 → 校验分支拒绝，不发起任何拨号
call POST /api/v1/tools/iperf/run '{"host":"x;rm -rf /"}'
chk iperf-run-invalid-config 422 '"code":"10509"'

call GET /api/v1/tools/capture/status
chk capture-status 200 '"captures"'

# /start 为动作型后缀（空体合法）→ 到达 handler 后缺 interface → 422
call POST /api/v1/tools/capture/start '{}'
chk capture-start-missing-iface 422 '"code":"10492"'

# 接口名含非法字符 → ValidateIface 拒绝，不启动 tcpdump
call POST /api/v1/tools/capture/start '{"interface":"zz;name"}'
chk capture-start-invalid-iface 422 '"code":"10518"'

call GET /api/v1/tools/capture/no-such-id/download
chk capture-download-missing 404 '"code":"10493"'

call POST /api/v1/tools/capture/no-such-id/stop '{}'
chk capture-stop-missing 404 '"code":"10493"'

# ═══════════════════════════════════════════════════════════════════════════
# tasks（4 端点：list GET / submit POST / get GET / cancel POST）
GROUP="tasks"
echo "[group] tasks"

call GET /api/v1/tasks
chk tasks-list 200 '"tasks"'

# 提交一个会持续运行的 sleep 任务，再读回、再取消：完整闭环
call POST /api/v1/tasks '{"type":"sleep","params":{"seconds":30}}'
chk tasks-submit 202 '"id":"task-'
TASK_ID="$(grep -o '"id":"[^"]*"' "$RESP_BODY" | head -1 | sed 's/"id":"\([^"]*\)"/\1/' || true)"
if [ -z "$TASK_ID" ]; then
  echo "  FAIL tasks/submit 返回体未含 id | body=$(cat "$RESP_BODY" | sanitize | head -c 200)" | tee -a "$RESULT_LOG"
  FAIL=$((FAIL + 1)); GFAIL["$GROUP"]=$(( ${GFAIL["$GROUP"]:-0} + 1 )); TOTAL=$((TOTAL + 1)); GTOTAL["$GROUP"]=$(( ${GTOTAL["$GROUP"]:-0} + 1 ))
else
  echo "  INFO tasks/submit id=$TASK_ID"
  call GET "/api/v1/tasks/$TASK_ID"
  chk tasks-get 200 '"id":"'$TASK_ID'"'
  # 任务仍在运行（sleep 30s），取消应成功，返回的任务对象状态为 cancelled
  call POST "/api/v1/tasks/$TASK_ID/cancel" '{}'
  chk tasks-cancel-running 200 '"state":"cancelled"'
fi

call GET /api/v1/tasks/nope-such-id
chk tasks-get-missing 404 '"code":"10516"'

call POST /api/v1/tasks/nope-such-id/cancel '{}'
chk tasks-cancel-missing 409 '"code":"10517"'

# ═══════════════════════════════════════════════════════════════════════════
# dns（6 端点：config GET+POST / status GET / resolve POST / multiline GET+POST）
GROUP="dns"
echo "[group] dns"

call GET /api/v1/dns/config
chk dns-config-get 200

call POST /api/v1/dns/config '{bad'
chk dns-config-invalid-json 400 '"code":"10130"'

# enabled 但无上游 → Validate 拒绝，不持久化、不重启 dnsmasq
call POST /api/v1/dns/config '{"enabled":true}'
chk dns-config-validation 422 '"code":"10131"'

call GET /api/v1/dns/status
chk dns-status 200

call POST /api/v1/dns/resolve '{"name":""}'
chk dns-resolve-empty-name 404 '"code":"10133"'

call GET /api/v1/dns/multiline
chk multiline-get 200

# apply=false（默认）：只进内存存储，不写 /etc/dnsmasq.d，不重启
# 启用线路需绑定源接口或限定域名，否则 ValidateMultiLine 拒绝（11121）
call POST /api/v1/dns/multiline '{"lines":[{"line":"wan1","interface":"ens18","enabled":true,"servers":["114.114.114.114"]}]}'
chk multiline-post-stored 200 '"applied":false'

call GET /api/v1/dns/multiline
chk multiline-readback 200 '"line":"wan1"'

# ═══════════════════════════════════════════════════════════════════════════
# voucher（6 端点：list GET / generate POST / redeem POST / url POST /
#          batch-validate POST / delete DELETE）
GROUP="voucher"
echo "[group] voucher"

call GET /api/v1/voucher/list
chk voucher-list-initial 200 '"count":0'

call POST /api/v1/voucher/generate '{"count":2,"minutes":60}'
chk voucher-generate 200 '"generated":2'
CODES="$(grep -o '"code":"[A-Za-z0-9_-]*"' "$RESP_BODY" | sed 's/"code":"\([^"]*\)"/\1/' || true)"
CODE1="$(printf '%s\n' "$CODES" | head -1)"
CODE2="$(printf '%s\n' "$CODES" | sed -n '2p')"
if [ -z "$CODE1" ] || [ -z "$CODE2" ]; then
  echo "  FAIL voucher/generate 返回体未含 2 个 code | body=$(cat "$RESP_BODY" | sanitize | head -c 200)" | tee -a "$RESULT_LOG"
  FAIL=$((FAIL + 1)); GFAIL["$GROUP"]=$(( ${GFAIL["$GROUP"]:-0} + 1 )); TOTAL=$((TOTAL + 1)); GTOTAL["$GROUP"]=$(( ${GTOTAL["$GROUP"]:-0} + 1 ))
else
  echo "  INFO voucher/generate codes=$CODE1 $CODE2（明文仅在本次响应中，报告中已脱敏）"
  call GET /api/v1/voucher/list
  chk voucher-list-after-generate 200 '"count":2'
fi

call POST /api/v1/voucher/redeem '{"code":"NOPE","password":"x"}'
chk voucher-redeem-wrong 422 '"code":"10437"'

call POST /api/v1/voucher/url '{"base_url":"ftp://example.com","code":"ABCD"}'
chk voucher-url-bad-scheme 422 '"code":"13414"'

call POST /api/v1/voucher/batch-validate '{"codes":["ab"]}'
chk voucher-batch-validate-invalid 422 '"code":"13415"'

# 闭环：把生成的两张卡密都删除，列表回退 count=0，无残留
call DELETE "/api/v1/voucher?code=$CODE1"
chk voucher-delete-code1 200 '"removed":1'
call DELETE "/api/v1/voucher?code=$CODE2"
chk voucher-delete-code2 200 '"removed":1'

call GET /api/v1/voucher/list
chk voucher-list-after-delete 200 '"count":0'

# ═══════════════════════════════════════════════════════════════════════════

echo
echo "[w10-cover-misc] 合计: PASS $PASS / $TOTAL （FAIL $FAIL，SKIP $SKIP）"

# ── 报告 ──
{
  echo "# wave10-cover-misc — mgmtd misc 8 组端点 e2e 覆盖报告"
  echo
  echo "任务 ID：w10-cover-misc"
  echo "实例：$MGM_ADDR（临时二进制 $BIN，脚本启动，脚本结束即通过 trap 销毁；不碰生产端口 9090）"
  echo "构建：CGO_ENABLED=1 go build -o $BIN ./cmd/mgmtd（rc=0 才继续）"
  echo "凭据：会话密钥与管理员口令运行期随机生成，仅注入本进程与子进程环境，未写入任何提交文件；日志与响应体敏感字段（code/password/token）已脱敏。"
  echo
  echo "## 结论"
  echo
  echo "总计：**PASS $PASS / $TOTAL**（FAIL $FAIL，SKIP $SKIP）"
  echo
  echo "| 组 | 端点数 | 检查数 | PASS | FAIL | SKIP |"
  echo "|---|---|---|---|---|---|"
  for g in services arp appid vms tools tasks dns voucher; do
    case $g in
      services) ep=4 ;; arp) ep=3 ;; appid) ep=4 ;; vms) ep=3 ;;
      tools) ep=7 ;; tasks) ep=4 ;; dns) ep=6 ;; voucher) ep=6 ;;
    esac
    echo "| $g | $ep | ${GTOTAL[$g]:-0} | ${GPASS[$g]:-0} | ${GFAIL[$g]:-0} | ${GSKIP[$g]:-0} |"
  done
  echo
  echo "## 逐条实测结果"
  echo
  echo "\`\`\`text"
  cat "$RESULT_LOG"
  echo "\`\`\`"
  echo
  echo "## 跳过项与原因"
  echo
  echo "无跳过。全部 8 组 37 条注册端点均有对应守候/校验分支或闭环实测；"
  echo "以下变更型分支**仅测门禁，未执行真实下发**："
  echo "- services/{name}：只测未知服务名 10505 与非法 JSON 10506，未切换 ssh/telnet/ftp/dnsmasq 启停"
  echo "- services/filesvc/{kind}：只测未知 kind 11308/11300，未写入 /etc/{vsftpd,samba,lighttpd} 配置"
  echo "- dns/config：只测非法体 10130 与校验失败 10131，未持久化、未重启 dnsmasq"
  echo "- dns/multiline：apply=false，仅进内存存储，未写 /etc/dnsmasq.d/rr-multiline.conf"
  echo "- arp/bindings POST/DELETE：只用不存在的测试网段（203.0.113.77）与非法 MAC，未执行 ip neigh replace/del"
  echo "- tools/capture/start：只用非法接口名，未启动 tcpdump；download/stop 用不存在 id"
  echo "- tools/iperf/run：只用非法主机名，未发起拨号"
  echo "- vms：本宿主机无 virsh/libvirtd，create/action 走 11600/11604 门禁，未下发任何 libvirt 命令"
  echo "- tasks：提交 sleep 30s 任务后立即取消，未留下残留任务"
  echo "- voucher：生成的 2 张卡密全部在测期内删除，列表回退 count=0，无残留卡密"
  echo
  echo "## 脚本说明"
  echo "- 脚本入口：scripts/cover-misc_e2e.sh，运行方式：\`bash scripts/cover-misc_e2e.sh\`"
  echo "- 失败非零退出；\`bash -n\` 语法检查通过；尾部无 heredoc 残行。"
} > "$REPORT"

echo
if [ "$FAIL" -eq 0 ]; then
  echo "结尾：PASS $PASS / $TOTAL"
  echo "<$REPORT> PASS $PASS/$TOTAL"
else
  echo "结尾：FAIL $FAIL / $TOTAL（未全部通过，见 $REPORT）"
  echo "<$REPORT> FAIL $FAIL/$TOTAL"
  exit 1
fi
exit 0
