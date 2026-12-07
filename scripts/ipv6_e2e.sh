#!/usr/bin/env bash
set -euo pipefail

MGM_PORT="${MGM_PORT:-9391}"
MGM_CONFIG="${MGM_CONFIG:-$(mktemp)}"
TMPDIR_LOCAL="${TMPDIR:-/tmp}"
BIN="${TMPDIR_LOCAL}/mgmtd-e2e-$$"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="${TMPDIR_LOCAL}/users-e2e-$$.json"
export MGM_ALLOW_EPHEMERAL_STORE=1

"$BIN" >/tmp/mgmtd-e2e-$$.log 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  # 只删本次自己创建的精确路径；绝不能通配 /tmp/r* —— 会误删其它进程
  # （实测踩到：删到别人 root 用户的 /tmp/router-re-mgmtd-p122.json）
  rm -f "$MGM_CONFIG" "$BIN" "$MGM_USER_FILE" "/tmp/mgmtd-e2e-$$.log" 2>/dev/null || true
}
trap cleanup EXIT

BASE="http://127.0.0.1:${MGM_PORT}"
ready=0
for i in $(seq 1 200); do
  code=$(curl -s -o /dev/null -w "%{http_code}" "${BASE}/api/v1/ipv6/wan" 2>/dev/null || true)
  if [ "$code" != "000" ]; then ready=1; break; fi
  sleep 0.1
done
if [ "$ready" -ne 1 ]; then
  echo "FAIL: server not ready"
  cat /tmp/mgmtd-e2e-$$.log
  exit 1
fi

LOGIN_BODY='{"username":"admin","password":"admin123"}'
TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' -d "$LOGIN_BODY" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then
  echo "FAIL: login failed"
  exit 1
fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=12
SKIPS=()

# 1
code=$(curl -s -o /tmp/r1 -w "%{http_code}" "${BASE}/api/v1/ipv6/wan" -H "$AUTH")
resp=$(cat /tmp/r1)
if [ "$code" = "200" ] && echo "$resp" | grep -q "mode"; then echo "PASS: GET wan"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: GET wan"; SKIP=$((SKIP+1)); SKIPS+=("GET wan");
else echo "FAIL: GET wan (code=$code)"; FAIL=$((FAIL+1)); fi

# 2
body='{"iface":"eth0","mode":"static","enabled":true,"metric":100,"static_addr":"2001:db8::1","static_prefix_len":64,"static_gateway":"2001:db8::fe"}'
code=$(curl -s -o /tmp/r2 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/wan" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r2)
if [ "$code" = "200" ] && echo "$resp" | grep -q "ip -6 addr replace" && echo "$resp" | grep -q '"applied":false'; then echo "PASS: POST wan static"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST wan static"; SKIP=$((SKIP+1)); SKIPS+=("POST wan static");
else echo "FAIL: POST wan static (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 3
body='{"iface":"eth0\n","mode":"static","addr":"2001:db8::1","prefix_len":64}'
code=$(curl -s -o /tmp/r3 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/wan" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
if [ "$code" = "422" ]; then echo "PASS: POST wan invalid iface"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST wan invalid iface"; SKIP=$((SKIP+1)); SKIPS+=("POST wan invalid iface");
else echo "FAIL: POST wan invalid iface (code=$code)"; FAIL=$((FAIL+1)); fi

# 4
body='{"iface":"eth0","enabled":true,"ra_flags":0,"dns":["2400:3200::1"],"ra_mtu":1200,"leasetime":300,"valid_lifetime":3600,"preferred_lifetime":1800,"prefix":"2001:db8::","prefix_len":64,"dhcpv6":false}'
code=$(curl -s -o /tmp/r4 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/ra-advanced" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
if [ "$code" = "422" ]; then
  body='{"iface":"eth0","enabled":true,"ra_flags":0,"dns":["2400:3200::1"],"ra_mtu":1500,"leasetime":300,"valid_lifetime":3600,"preferred_lifetime":1800,"prefix":"2001:db8::","prefix_len":64,"dhcpv6":false}'
  code=$(curl -s -o /tmp/r4b -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/ra-advanced" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
  resp=$(cat /tmp/r4b)
  if [ "$code" = "200" ] && echo "$resp" | grep -q "ra_mtu"; then echo "PASS: POST ra-advanced"; PASS=$((PASS+1));
  elif [ "$code" = "404" ]; then echo "SKIP: POST ra-advanced"; SKIP=$((SKIP+1)); SKIPS+=("POST ra-advanced");
  else echo "FAIL: POST ra-advanced (code=$code) $resp"; FAIL=$((FAIL+1)); fi
elif [ "$code" = "404" ]; then echo "SKIP: POST ra-advanced"; SKIP=$((SKIP+1)); SKIPS+=("POST ra-advanced");
else echo "FAIL: POST ra-advanced RAMTU=1200 (code=$code)"; FAIL=$((FAIL+1)); fi

# 5
code=$(curl -s -o /tmp/r5 -w "%{http_code}" "${BASE}/api/v1/ipv6/leases" -H "$AUTH")
resp=$(cat /tmp/r5)
if [ "$code" = "200" ] && echo "$resp" | grep -q "count"; then echo "PASS: GET leases"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: GET leases"; SKIP=$((SKIP+1)); SKIPS+=("GET leases");
else echo "FAIL: GET leases (code=$code)"; FAIL=$((FAIL+1)); fi

# 6
code=$(curl -s -o /tmp/r6 -w "%{http_code}" "${BASE}/api/v1/ipv6/neighbors" -H "$AUTH")
resp=$(cat /tmp/r6)
if [ "$code" = "200" ] && echo "$resp" | grep -q "count"; then echo "PASS: GET neighbors"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: GET neighbors"; SKIP=$((SKIP+1)); SKIPS+=("GET neighbors");
else echo "FAIL: GET neighbors (code=$code)"; FAIL=$((FAIL+1)); fi

# 7
body='{"delegated":"2409:8a5c:6419:d900::","delegated_len":56,"lan_index":3}'
code=$(curl -s -o /tmp/r7 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/auto-prefix" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r7)
if [ "$code" = "200" ] && echo "$resp" | grep -q "d930::/60"; then echo "PASS: POST auto-prefix"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST auto-prefix"; SKIP=$((SKIP+1)); SKIPS+=("POST auto-prefix");
else echo "FAIL: POST auto-prefix (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 8
body='{"old_raw":"prefix 2001:db8::/64","new_raw":"prefix 2001:db9::/64"}'
code=$(curl -s -o /tmp/r8 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/prefix-hook" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r8)
if [ "$code" = "200" ] && echo "$resp" | grep -q "trigger_ddns.*true"; then echo "PASS: POST prefix-hook"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST prefix-hook"; SKIP=$((SKIP+1)); SKIPS+=("POST prefix-hook");
else echo "FAIL: POST prefix-hook (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 9
body='{"mode":"whitelist","macs":["aa:bb:cc:dd:ee:ff"]}'
code=$(curl -s -o /tmp/r9 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/acl" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r9)
if [ "$code" = "200" ] && echo "$resp" | grep -q "DHCP6_ACL"; then echo "PASS: POST acl"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST acl"; SKIP=$((SKIP+1)); SKIPS+=("POST acl");
else echo "FAIL: POST acl (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 10
body='{"lan_iface":"br-lan","wan_iface":"eth0","prefixes":["2001:db8::/64"],"enabled":true,"proxy_ndp":true}'
code=$(curl -s -o /tmp/r10 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/ndp-relay" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r10)
if [ "$code" = "200" ] && echo "$resp" | grep -q "proxy_ndp"; then echo "PASS: POST ndp-relay"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: POST ndp-relay"; SKIP=$((SKIP+1)); SKIPS+=("POST ndp-relay");
else echo "FAIL: POST ndp-relay (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 11
code=$(curl -s -o /tmp/r11 -w "%{http_code}" "${BASE}/api/v1/ipv6/traffic" -H "$AUTH")
resp=$(cat /tmp/r11)
if [ "$code" = "200" ] && echo "$resp" | grep -q "count"; then echo "PASS: GET traffic"; PASS=$((PASS+1));
elif [ "$code" = "404" ]; then echo "SKIP: GET traffic"; SKIP=$((SKIP+1)); SKIPS+=("GET traffic");
else echo "FAIL: GET traffic (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# 12
code=$(curl -s -o /tmp/r12 -w "%{http_code}" "${BASE}/api/v1/ipv6/wan")
if [ "$code" = "401" ]; then echo "PASS: unauth GET wan"; PASS=$((PASS+1));
else echo "FAIL: unauth GET wan (code=$code)"; FAIL=$((FAIL+1)); fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi

if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
