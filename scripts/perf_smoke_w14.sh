#!/usr/bin/env bash
# wave14 / w14-perf-smoke
# 轻量性能冒烟基线：自起临时 mgmtd（端口 9432，独立二进制/配置/用户库，不碰 9090），
# 用 scripts/perf_smoke_w14.py（纯标准库）测登录/轻量列表 1/10/50 并发/health 连打。
# 总请求 550 < 2000；只读测量，不改任何代码；结束精确清理（kill + rm -rf TMPD）。
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MGM_PORT="${MGM_PORT:-9432}"
TMPD="$(mktemp -d "${TMPDIR:-/tmp}/w14perf.XXXXXX")"
BIN="$TMPD/mgmtd"
CFG="$TMPD/config.json"
USERFILE="$TMPD/users.json"
LOG="$TMPD/mgmtd.log"
RESULT_JSON="$TMPD/result.json"

cleanup() {
  if [ -n "${SERVER_PID:-}" ] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMPD"
}
trap cleanup EXIT

echo "== 环境快照 =="
echo "date: $(date '+%F %T %Z')"
echo "kernel: $(uname -r)  virt: $(systemd-detect-virt 2>/dev/null || echo unknown)"
echo "cpu: $(nproc) vCPU  mem: $(free -h | awk 'NR==2{print $2" total / "$7" avail"}')"
echo "load: $(uptime | sed 's/.*load average/load average/')"
echo "go: $(go version | awk '{print $3}')"

echo "== building mgmtd =="
( cd "$REPO_ROOT/mgmtd" && CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd )
echo "binary_md5: $(md5sum "$BIN" | cut -d' ' -f1)"

printf '{}' > "$CFG"
export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$CFG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-w14p!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="$USERFILE"
export MGM_ALLOW_EPHEMERAL_STORE=1

BASE="http://127.0.0.1:${MGM_PORT}"

"$BIN" >"$LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w '%{http_code}' "${BASE}/api/v1/health" 2>/dev/null || true)
  if [ "$code" = "200" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "FATAL: 临时 mgmtd 未就绪"; tail -n 30 "$LOG"; exit 1
fi

TOKEN=$(curl -s -X POST "$BASE/api/v1/auth/login" -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FATAL: 预热登录失败"; tail -n 30 "$LOG"; exit 1; fi

echo "== 测量（登录50 + ssids 3档×100 + health 200 = 550 请求）=="
python3 "$REPO_ROOT/scripts/perf_smoke_w14.py" "$BASE" "$TOKEN" "$RESULT_JSON"
