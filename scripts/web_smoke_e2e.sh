#!/usr/bin/env bash
# w14-web-smoke — mgmtd 双入口前端冒烟（自起临时实例，独立端口，绝不触达生产 9090）
#
# 断言：
#   1. GET /            200 且含主入口标记 id="app"
#   2. GET /cloud.html  200 且含云端入口标记（远程管理中心 / assets/cloud-*.js）
#   3. index.html 里引用的 /assets/* 静态资源（含主 JS bundle）逐个 200
#   4. GET /api/v1/health 200 且 status=ok
#   5. 登录拿 token 后 GET /api/v1/system/info 200（证明 token 契约与前端 api.js 一致）
#
# 用法：scripts/web_smoke_e2e.sh [端口，默认 9431]
# 退出码：0 全通过；1 有 FAIL；2 环境/启动失败
set -Eeuo pipefail

REPO_ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
PORT="${1:-${SMOKE_PORT:-9431}}"
BASE="http://127.0.0.1:${PORT}"
# 环回必须显式绕代理：本机 7890/10809 之类代理会把 127.0.0.1 也接走，导致假 502。
CURL=(curl -sS --noproxy '*' --max-time 10 --connect-timeout 3)

WORK=$(mktemp -d "${TMPDIR:-/tmp}/mgmtd-smoke.XXXXXX")
BIN="$WORK/mgmtd-smoke"
LOG="$WORK/mgmtd.log"
PID=""
PASS=0
FAIL=0
SKIP=0

ok()  { PASS=$((PASS + 1)); printf 'PASS  %s\n' "$1"; }
bad() { FAIL=$((FAIL + 1)); printf 'FAIL  %s\n' "$1"; }
skip() { SKIP=$((SKIP + 1)); printf 'SKIP  %s\n' "$1"; }

cleanup() {
  local rc=$?
  if [ -n "$PID" ] && kill -0 "$PID" 2>/dev/null; then
    kill -TERM "$PID" 2>/dev/null || true
    for _ in $(seq 1 50); do
      kill -0 "$PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -KILL "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
  return $rc
}
trap cleanup EXIT INT TERM

echo "== w14-web-smoke  temp=$WORK  port=$PORT  bin=$BIN"

# 端口必须空闲：绝不接管别人的实例（尤其生产 9090 绝不在候选里）。
code=$("${CURL[@]}" -o /dev/null -w '%{http_code}' "$BASE/api/v1/health" 2>/dev/null || true); code=${code:-000}
if [ "$code" != "000" ]; then
  echo "FATAL 端口 $PORT 已有服务在应答（HTTP $code），拒绝复用" >&2
  exit 2
fi

# 独立二进制：从仓库源码构建，不碰生产二进制与 /usr/local/bin。
echo "-- 构建（CGO_ENABLED=1 go build ./cmd/mgmtd）"
if ! ( cd "$REPO_ROOT/mgmtd" && CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd ); then
  echo "FATAL 构建失败" >&2
  exit 2
fi

# 独立配置/用户/插件/任务/审计文件，全部落在临时目录；不写 /etc、/var。
export MGM_ADDR="127.0.0.1:${PORT}"
export MGM_CONFIG_FILE="$WORK/config.json"
export MGM_USER_FILE="$WORK/users.json"
export MGM_SESSION_SECRET="w14-web-smoke-session-secret-0123456789abcdef"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_PLUGIN_DIR="$WORK/plugins"
export MGM_TASK_STORE="$WORK/tasks.json"
export MGM_AUDIT_LOG="$WORK/audit.jsonl"
export MGM_DHCP_LEASES_FILE="$WORK/dnsmasq.leases"
export MGM_WOL_TARGETS="$WORK/wol.json"
mkdir -p "$MGM_PLUGIN_DIR"

"$BIN" >"$LOG" 2>&1 &
PID=$!

ready=0
for _ in $(seq 1 150); do
  if ! kill -0 "$PID" 2>/dev/null; then break; fi
  c=$("${CURL[@]}" -o /dev/null -w '%{http_code}' "$BASE/api/v1/health" 2>/dev/null || true)
  if [ "${c:-000}" = "200" ]; then
    ready=1
    break
  fi
  sleep 0.2
done
if [ "$ready" != "1" ]; then
  echo "FATAL 临时实例未就绪（pid=$PID），日志尾部：" >&2
  tail -20 "$LOG" >&2 || true
  exit 2
fi
echo "-- 临时实例就绪 pid=$PID"

# fetch <path> <输出文件> <期望状态码>，回显状态码
fetch() {
  local c
  c=$("${CURL[@]}" -o "$2" -w '%{http_code}' "${BASE}$1" 2>/dev/null || true)
  printf '%s' "${c:-000}"
}

# --- 1. 主入口 ---
IDX="$WORK/index.html"
code=$(fetch / "$IDX")
if [ "$code" != "200" ]; then
  bad "GET / 期望 200 实得 $code"
elif ! grep -q 'id="app"' "$IDX"; then
  bad "GET / 200 但缺主入口标记 id=\"app\""
elif ! grep -q '/assets/main-[^"]*\.js' "$IDX"; then
  bad "GET / 200 但 index.html 未引用 main-*.js"
else
  ok "GET / 200 且含 id=\"app\" 与 main-*.js 引用"
fi

# --- 2. cloud 入口 ---
CLD="$WORK/cloud.html"
code=$(fetch /cloud.html "$CLD")
if [ "$code" != "200" ]; then
  bad "GET /cloud.html 期望 200 实得 $code"
elif ! grep -q '远程管理中心' "$CLD"; then
  bad "GET /cloud.html 200 但缺云端入口标记「远程管理中心」"
elif ! grep -q '/assets/cloud-[^"]*\.js' "$CLD"; then
  bad "GET /cloud.html 200 但未引用 cloud-*.js"
elif cmp -s "$IDX" "$CLD"; then
  bad "GET /cloud.html 返回内容与 index.html 完全相同（SPA 兜底把 entry 吞了）"
else
  ok "GET /cloud.html 200 且含「远程管理中心」与 cloud-*.js，且与 index.html 不同"
fi

# --- 3. 静态资源（含主 JS bundle） ---
ASSETS=$(grep -oE '(src|href)="/assets/[^"]+"' "$IDX" "$CLD" 2>/dev/null | sed -E 's/.*"(\/assets\/[^"]+)"/\1/' | sort -u || true)
if [ -z "$ASSETS" ]; then
  bad "未能从 index.html/cloud.html 解析出任何 /assets/ 引用"
else
  n=0
  while IFS= read -r a; do
    [ -n "$a" ] || continue
    n=$((n + 1))
    acode=$(fetch "$a" "$WORK/asset.bin")
    size=$(wc -c <"$WORK/asset.bin" | tr -d ' ')
    if [ "$acode" = "200" ] && [ "$size" -gt 0 ]; then
      ok "静态资源 $a 200（${size} 字节）"
    else
      bad "静态资源 $a 期望 200 且非空，实得 $acode/${size}B"
    fi
  done <<<"$ASSETS"
  echo "-- 共校验 $n 个 /assets/ 引用"
fi

MAIN=$(grep -oE '/assets/main-[^"]+\.js' "$IDX" | head -1 || true)
if [ -n "$MAIN" ]; then
  mcode=$(fetch "$MAIN" "$WORK/main.js")
  msize=$(wc -c <"$WORK/main.js" | tr -d ' ')
  if [ "$mcode" = "200" ] && [ "$msize" -gt 1000 ]; then
    ok "主 JS bundle $MAIN 200（${msize} 字节）"
  else
    bad "主 JS bundle $MAIN 期望 200 且 >1000 字节，实得 $mcode/${msize}B"
  fi
else
  bad "index.html 中找不到 main-*.js"
fi

# 缺失资源必须 404，不能被 SPA 兜底成 index.html（否则浏览器拿到 HTML 当 JS 用）。
MISS="$WORK/miss.bin"
mcode=$(fetch "/assets/does-not-exist-w14.js" "$MISS")
if [ "$mcode" = "404" ]; then
  ok "缺失 /assets/* 返回 404（未被 SPA 兜底吞掉）"
else
  bad "缺失 /assets/* 期望 404 实得 $mcode"
fi

# --- 4. health ---
HLT="$WORK/health.json"
code=$(fetch /api/v1/health "$HLT")
if [ "$code" = "200" ] && grep -q '"status":"ok"' "$HLT"; then
  ok "GET /api/v1/health 200 且 status=ok（$(cat "$HLT")）"
else
  bad "GET /api/v1/health 期望 200+status:ok，实得 $code $(cat "$HLT" 2>/dev/null | head -c 200)"
fi

# --- 5. 登录 + 带 token 的受保护 GET ---
LOGINBODY="$WORK/login.json"
lcode=$(curl -sS --noproxy '*' --max-time 10 -o "$LOGINBODY" -w '%{http_code}' \
  -X POST "$BASE/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' 2>/dev/null || true); lcode=${lcode:-000}
TOKEN=$(sed -n 's/.*"token":"\([^"]*\)".*/\1/p' "$LOGINBODY" 2>/dev/null || true)
if [ "$lcode" = "200" ] && [ -n "$TOKEN" ]; then
  ok "POST /api/v1/auth/login 200 且拿到 token（长度 ${#TOKEN}）"
else
  bad "POST /api/v1/auth/login 期望 200+token，实得 $lcode $(head -c 200 "$LOGINBODY" 2>/dev/null)"
fi

if [ -n "$TOKEN" ]; then
  INFO="$WORK/info.json"
  icode=$(curl -sS --noproxy '*' --max-time 10 -o "$INFO" -w '%{http_code}' \
    -H "Authorization: Bearer $TOKEN" "$BASE/api/v1/system/info" 2>/dev/null || true); icode=${icode:-000}
  # 真实契约（internal/system/info.go）：hostname/cpu_model/cpu_cores/mem_total_kb/
  # mem_avail_kb/os_version/go_version —— 没有 version 字段（版本在 /api/v1/health）。
  if [ "$icode" = "200" ] && grep -q '"hostname"' "$INFO" && grep -q '"go_version"' "$INFO"; then
    ok "GET /api/v1/system/info（带 token）200 且含 hostname/go_version"
  else
    bad "GET /api/v1/system/info 期望 200+hostname+go_version，实得 $icode $(head -c 200 "$INFO" 2>/dev/null)"
  fi
  # 无 token 必须 401，确认前端 401 跳登录的分支有真实来源。
  ucode=$("${CURL[@]}" -o /dev/null -w '%{http_code}' "$BASE/api/v1/system/info" 2>/dev/null || true); ucode=${ucode:-000}
  if [ "$ucode" = "401" ]; then
    ok "GET /api/v1/system/info（无 token）401"
  else
    bad "GET /api/v1/system/info（无 token）期望 401 实得 $ucode"
  fi
else
  skip "无 token，跳过受保护端点断言"
fi

TOTAL=$((PASS + FAIL + SKIP))
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）  端口 ${PORT}  临时目录已清理"
if [ "$FAIL" -ne 0 ]; then
  echo "-- 实例日志尾部：" >&2
  tail -20 "$LOG" >&2 || true
  exit 1
fi
exit 0
