#!/usr/bin/env bash
# system 组端点覆盖（wave09-cover-system）：19 个端点全覆盖。
# 安全红线：所有变更型 POST 只测「空 body 守卫 / confirm 门禁 / 不存在设备与单元」分支，
# 绝不发送 confirm:true，绝不触碰真实磁盘/服务/进程；reboot 只断言门禁拒绝。
set -u

MGM_PORT="${MGM_PORT:-9397}"
MGM_CONFIG="${MGM_CONFIG:-$(mktemp)}"
TMPDIR_LOCAL="${TMPDIR:-/tmp}"
BIN="${TMPDIR_LOCAL}/mgmtd-syscover-$$"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd || { echo "BUILD FAIL"; exit 1; }

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="${TMPDIR_LOCAL}/users-syscover-$$.json"
export MGM_ALLOW_EPHEMERAL_STORE=1

"$BIN" >/tmp/mgmtd-syscover-$$.log 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  rm -f "$MGM_CONFIG" "$BIN" "$MGM_USER_FILE" "/tmp/mgmtd-syscover-$$.log" /tmp/sys9c_* 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for i in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/ipv6/wan" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then echo "FAIL: server not ready"; cat /tmp/mgmtd-syscover-$$.log; exit 1; fi

TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=0
SKIPS=()
fail() { echo "FAIL: $*"; FAIL=$((FAIL+1)); TOTAL=$((TOTAL+1)); }
pass() { echo "PASS: $*"; PASS=$((PASS+1)); TOTAL=$((TOTAL+1)); }
skip() { echo "SKIP: $*"; SKIP=$((SKIP+1)); TOTAL=$((TOTAL+1)); SKIPS+=("$1"); }
chk() { :; }

getchk() { # $1=path $2=grep-needle $3=label
  chk; code=$(curl -s -o /tmp/sys9c_get -w "%{http_code}" "${BASE}$1" -H "$AUTH"); resp=$(cat /tmp/sys9c_get)
  if [ "$code" = "200" ] && echo "$resp" | grep -q "$2"; then pass "$3 GET $1"; else fail "$3 GET $1 (code=$code) $resp"; fi
}
postchk() { # $1=path $2=body $3=expect-code $4=expect-substr $5=label
  chk; code=$(curl -s -o /tmp/sys9c_post -w "%{http_code}" -X POST "${BASE}$1" -H "$AUTH" -H 'Content-Type: application/json' -d "$2"); resp=$(cat /tmp/sys9c_post)
  if [ "$code" = "$3" ] && echo "$resp" | grep -q "$4"; then pass "$5 POST $1"; else fail "$5 POST $1 (code=$code) $resp"; fi
}

# ---- GET 组（8）----
getchk "/api/v1/system/disks" '"disks"' "S1"
# files：存储根存在时 200，否则 11220（环境分支，两者皆为真实契约）
chk; code=$(curl -s -o /tmp/sys9c_files -w "%{http_code}" "${BASE}/api/v1/system/files" -H "$AUTH"); resp=$(cat /tmp/sys9c_files)
if { [ "$code" = "200" ] && echo "$resp" | grep -q '"files"'; } || { echo "$resp" | grep -q '"code":"11220"'; }; then pass "S2 system/files GET ($code)"; else fail "S2 system/files GET (code=$code) $resp"; fi
getchk "/api/v1/system/info" '"hostname"' "S3"
getchk "/api/v1/system/kernel-params" '"bbr"' "S4"
getchk "/api/v1/system/processes" '"top"' "S5"
getchk "/api/v1/system/services" '"units"' "S6"
getchk "/api/v1/system/time" '"config"' "S7"
getchk "/api/v1/system/timezones" '"timezones"' "S8"

# ---- POST 组（11 端点，只测安全分支）----
# reboot：空 body 守卫 10528 + confirm:false 门禁 10487（绝不发 confirm:true）
postchk "/api/v1/system/reboot" '{}' "422" '"code":"10528"' "S9a reboot empty-guard"
postchk "/api/v1/system/reboot" '{"confirm":false}' "422" '"code":"10487"' "S9b reboot confirm-gate"
# disks/format：不存在设备 -> 11206 计划拒绝（设备存在性先于任何写盘）
postchk "/api/v1/system/disks/format" '{"device":"/dev/w9probe-nonexistent"}' "422" '"code":"11206"' "S10 format nonexistent-device"
# disks/mount：不存在设备 -> 11202
postchk "/api/v1/system/disks/mount" '{"device":"/dev/w9probe-nonexistent","mountpoint":"/etc/disk/w9probe"}' "422" '"code":"11202"' "S11 mount nonexistent-device"
# disks/partition：空 body 守卫
postchk "/api/v1/system/disks/partition" '{}' "422" '"code":"10528"' "S12 partition empty-guard"
# disks/umount：挂载点不在 /etc/disk -> 11204
postchk "/api/v1/system/disks/umount" '{"device":"/dev/w9probe-nonexistent"}' "422" '"code":"11204"' "S13 umount outside-etc-disk"
# files POST：空 body 守卫
postchk "/api/v1/system/files" '{}' "422" '"code":"10528"' "S14 files empty-guard"
# kernel-params POST：空 body 守卫
postchk "/api/v1/system/kernel-params" '{}' "422" '"code":"10528"' "S15 kernel-params empty-guard"
# processes/kill：不存在 pid 也先过 confirm 门禁 10401（绝不发 confirm:true）
postchk "/api/v1/system/processes/kill" '{"pid":999999}' "422" '"code":"10401"' "S16 kill confirm-gate"
# services/action：非法 action -> 10382；不存在单元 -> applied:false + 真实 systemctl 错误
postchk "/api/v1/system/services/action" '{"unit":"cron.service","action":"bogusaction"}' "422" '"code":"10382"' "S17a action invalid"
postchk "/api/v1/system/services/action" '{"unit":"w9probe-nonexistent.service","action":"restart"}' "200" '"applied":false' "S17b action nonexistent-unit"
# time POST：空 body 守卫
postchk "/api/v1/system/time" '{}' "422" '"code":"10528"' "S18 time empty-guard"
# upgrade POST：空 body 守卫（绝不发真实升级参数）
postchk "/api/v1/system/upgrade" '{}' "422" '"code":"10528"' "S19 upgrade empty-guard"

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
[ "$FAIL" -eq 0 ]
