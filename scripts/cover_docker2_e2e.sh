#!/usr/bin/env bash
# wave13 / w13-cover-docker2
# 为 Docker 剩余 6 端点补真实覆盖（final-audit 列出的 6 条真未覆盖）：
#   GET  /api/v1/docker/containers/{id}/detail
#   GET  /api/v1/docker/containers/{id}/logs
#   GET  /api/v1/docker/containers/{id}/stats
#   POST /api/v1/docker/containers/{id}/exec
#   POST /api/v1/docker/networks/{id}/remove
#   POST /api/v1/docker/volumes/{id}/remove
# 规约（router-re-e2e-coverage skill）：
#   - 自起独立临时 mgmtd（端口 9397，独立二进制/配置/用户库），绝不触达 127.0.0.1:9090
#   - 本机 docker daemon 状态两种都断言：engine-off → ErrNotReady 诚实分支；
#     engine-on → 只对「经 docker inspect 预检确认不存在」的唯一 id 操作，绝不真删任何资源
#   - 错误码 code 是字符串，断言用 "code":"10694" 形式；空体守卫 10528 在 auth 中间件
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MGM_PORT="${MGM_PORT:-9397}"
TMPD="$(mktemp -d "${TMPDIR:-/tmp}/w13docker2.XXXXXX")"
BIN="$TMPD/mgmtd"
CFG="$TMPD/config.json"
USERFILE="$TMPD/users.json"
LOG="$TMPD/mgmtd.log"
BODY="$TMPD/body"

# 只用「确认不存在」的唯一 id；带 PID 防撞名。绝不创建/删除任何真实 docker 资源。
BADID='bad!id'   # 不满足 containerIDPattern（! 非法）
CTR_NOSUCH="nosuchctr-e2e13-$$"
NET_NOSUCH="nosuchnet-e2e13-$$"
VOL_NOSUCH="nosuchvol-e2e13-$$"

PASS=0; FAIL=0; SKIP=0; TOTAL=21
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMPD"
}
trap cleanup EXIT

pass_ep() { echo "PASS: $1"; PASS=$((PASS+1)); }
fail_ep() { echo "FAIL: $1${2:+ ($2)}"; FAIL=$((FAIL+1)); }

# ---------- 构建并启动临时实例 ----------
echo "== building mgmtd =="
( cd "$REPO_ROOT/mgmtd" && CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd )

printf '{}' > "$CFG"

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$CFG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-w13d2!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$USERFILE"
export MGM_ALLOW_EPHEMERAL_STORE=1

BASE="http://127.0.0.1:${MGM_PORT}"

"$BIN" >"$LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "${BASE}/api/v1/docker" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "FATAL: 临时 mgmtd 未就绪"; tail -n 30 "$LOG"; exit 1
fi

TOKEN=$(curl -s -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FATAL: 登录失败"; tail -n 30 "$LOG"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

CURL=(curl -sS -m 20 -o "$BODY" -w '%{http_code}')
api() { # api METHOD PATH [BODY] -> 打印状态码，响应写入 $BODY
  local method="$1" path="$2" data="${3:-}"
  if [ -n "$data" ]; then
    "${CURL[@]}" -X "$method" "$BASE$path" -H "$AUTH" -H 'Content-Type: application/json' -d "$data"
  else
    "${CURL[@]}" -X "$method" "$BASE$path" -H "$AUTH"
  fi
}

# ck LABEL WANT_HTTP WANT_CODE [DETAIL_ERE]  （HTTP/BODY 为上一条 api 调用结果；detail 用 -qiE）
ck() {
  local label="$1" wh="$2" wc="$3" wd="${4:-}"
  if [ "$HTTP" = "$wh" ] \
     && grep -q "\"code\":\"$wc\"" "$BODY" \
     && { [ -z "$wd" ] || grep -qiE "$wd" "$BODY"; }; then
    pass_ep "$label"
  else
    fail_ep "$label" "http=$HTTP want=$wh/$wc/$wd body=$(head -c 220 "$BODY")"
  fi
}

# ---------- 环境探测：docker daemon ----------
DAEMON_OK=1
if ! docker info >/dev/null 2>&1; then
  DAEMON_OK=0
  echo "== docker daemon 不可用：走 ErrNotReady 诚实分支断言 =="
fi

# engine-on 时的期望 detail；engine-off 时统一是 ErrNotReady
if [ "$DAEMON_OK" = 1 ]; then
  # docker CLI 对不存在资源的措辞不统一：not found / No such object / no such volume
  DETAIL_NOSUCH='no such|not found'
else
  DETAIL_NOSUCH='docker engine is not ready'
fi

# =====================================================================
# 1) GET /api/v1/docker/containers/{id}/detail
HTTP=$(api GET "/api/v1/docker/containers/${BADID}/detail")
ck "detail 非法id → 500/10694 invalid container id" 500 10694 'invalid container id'

HTTP=$(api GET "/api/v1/docker/containers/${CTR_NOSUCH}/detail")
ck "detail 不存在id → 诚实错误分支($DETAIL_NOSUCH)" 500 10694 "$DETAIL_NOSUCH"

# 2) GET /api/v1/docker/containers/{id}/logs
HTTP=$(api GET "/api/v1/docker/containers/${BADID}/logs")
ck "logs 非法id → 500/10694 invalid container id" 500 10694 'invalid container id'

HTTP=$(api GET "/api/v1/docker/containers/${CTR_NOSUCH}/logs?tail=5")
ck "logs 不存在id → 诚实错误分支($DETAIL_NOSUCH)" 500 10694 "$DETAIL_NOSUCH"

# 3) GET /api/v1/docker/containers/{id}/stats
HTTP=$(api GET "/api/v1/docker/containers/${BADID}/stats")
ck "stats 非法id → 500/10694 invalid container id" 500 10694 'invalid container id'

HTTP=$(api GET "/api/v1/docker/containers/${CTR_NOSUCH}/stats")
ck "stats 不存在id → 诚实错误分支($DETAIL_NOSUCH)" 500 10694 "$DETAIL_NOSUCH"

# 4) POST /api/v1/docker/containers/{id}/exec
HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{}')
ck "exec 空体 → 422/10528 auth空体守卫" 422 10528

HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{bad')
ck "exec 非法JSON → 400/10680" 400 10680

HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{"argv":["ls"]}')
ck "exec 缺confirm → 422/10707" 422 10707

HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{"argv":[],"confirm":true}')
ck "exec 空argv → 400/10705 invalid exec argv" 400 10705 'invalid exec argv'

HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{"argv":["curl"],"confirm":true}')
ck "exec 非白名单二进制 → 400/10706" 400 10706 'exec binary not allowed'

HTTP=$(api POST "/api/v1/docker/containers/${BADID}/exec" '{"argv":["ls"],"confirm":true}')
ck "exec 非法id → 500/10694 invalid container id(default分支)" 500 10694 'invalid container id'

HTTP=$(api POST "/api/v1/docker/containers/${CTR_NOSUCH}/exec" '{"argv":["ls"],"confirm":true}')
ck "exec 不存在id+confirm → 诚实错误分支($DETAIL_NOSUCH)" 500 10694 "$DETAIL_NOSUCH"

# 5) POST /api/v1/docker/networks/{id}/remove
HTTP=$(api POST "/api/v1/docker/networks/${NET_NOSUCH}/remove" '{}')
ck "net-remove 空体 → 422/10528 auth空体守卫" 422 10528

HTTP=$(api POST "/api/v1/docker/networks/${NET_NOSUCH}/remove" '{"confirm":false}')
ck "net-remove 缺confirm → 422/10699" 422 10699 'confirm required to remove network'

HTTP=$(api POST "/api/v1/docker/networks/${BADID}/remove" '{"confirm":true}')
ck "net-remove 非法id → 400/10703" 400 10703 'invalid network id'

# 安全门：engine-on 时先经 docker inspect 预检确认 id 确实不存在才允许调 remove
if [ "$DAEMON_OK" = 1 ]; then
  if docker network inspect "$NET_NOSUCH" >/dev/null 2>&1; then
    echo "FATAL: 预检发现 $NET_NOSUCH 竟然存在，拒绝继续以免误删"; exit 1
  fi
fi
HTTP=$(api POST "/api/v1/docker/networks/${NET_NOSUCH}/remove" '{"confirm":true}')
if [ "$DAEMON_OK" = 1 ]; then
  ck "net-remove 不存在id+confirm → 诚实错误分支(not found)" 500 10694 "$DETAIL_NOSUCH"
else
  if [ "$HTTP" = 200 ] && grep -q '"available":false' "$BODY" && grep -q '引擎未运行' "$BODY"; then
    pass_ep "net-remove 引擎未运行 → 200/available:false/引擎未运行"
  else
    fail_ep "net-remove 引擎未运行 → 200/available:false/引擎未运行" "http=$HTTP body=$(head -c 220 "$BODY")"
  fi
fi

# 6) POST /api/v1/docker/volumes/{id}/remove
HTTP=$(api POST "/api/v1/docker/volumes/${VOL_NOSUCH}/remove" '{}')
ck "vol-remove 空体 → 422/10528 auth空体守卫" 422 10528

HTTP=$(api POST "/api/v1/docker/volumes/${VOL_NOSUCH}/remove" '{"confirm":false}')
ck "vol-remove 缺confirm → 422/10701" 422 10701 'confirm required to remove volume'

HTTP=$(api POST "/api/v1/docker/volumes/${BADID}/remove" '{"confirm":true}')
ck "vol-remove 非法name → 400/10700" 400 10700 'invalid volume name'

if [ "$DAEMON_OK" = 1 ]; then
  if docker volume inspect "$VOL_NOSUCH" >/dev/null 2>&1; then
    echo "FATAL: 预检发现 $VOL_NOSUCH 竟然存在，拒绝继续以免误删"; exit 1
  fi
  HTTP=$(api POST "/api/v1/docker/volumes/${VOL_NOSUCH}/remove" '{"confirm":true}')
  ck "vol-remove 不存在name+confirm → 500/10694 No such volume" 500 10694 'No such volume'
else
  HTTP=$(api POST "/api/v1/docker/volumes/${VOL_NOSUCH}/remove" '{"confirm":true}')
  if [ "$HTTP" = 200 ] && grep -q '"available":false' "$BODY" && grep -q '引擎未运行' "$BODY"; then
    pass_ep "vol-remove 引擎未运行 → 200/available:false/引擎未运行"
  else
    fail_ep "vol-remove 引擎未运行 → 200/available:false/引擎未运行" "http=$HTTP body=$(head -c 220 "$BODY")"
  fi
fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ "$DAEMON_OK" = 1 ]; then
  echo "引擎态：docker daemon 运行中（不存在 id 分支 = No such*）"
else
  echo "引擎态：docker daemon 不可用（ErrNotReady 分支 = docker engine is not ready / available:false）"
fi
[ "$FAIL" -eq 0 ] || exit 1
exit 0
