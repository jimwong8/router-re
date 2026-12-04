#!/usr/bin/env bash
# Does a GRE tunnel built through the API actually carry packets?
#
# GRE needs no daemon on the far end — the kernel does it — so a network
# namespace is a faithful peer: its own routing table, its own interfaces,
# nothing shared with the host. That avoids touching a production router.
#
#   host 10.99.1.2  <--veth-->  ns 10.99.1.1        (underlay)
#   host 10.30.1.1/30  ===== GRE =====  10.30.1.2/30 (tunnel)
#   host 10.40.1.1/24                    10.40.2.1/24 (private networks)
#
# Usage: sudo bash scripts/gre-e2e.sh
#
# Run as root: it creates a namespace, links, and routes.
set -u
NS=ns-gre
BIN=${BIN:-/tmp/mgmtd-ui}
PORT=${PORT:-18097}
GRE_IF=gre-e2e

cleanup() {
  echo "--- cleanup"
  pkill -x mgmtd-ui 2>/dev/null
  ip link del "$GRE_IF" 2>/dev/null
  ip link del veth-gre-host 2>/dev/null
  ip netns del "$NS" 2>/dev/null
  ip addr del 10.40.1.1/24 dev lo 2>/dev/null
  ip rule del to 10.40.2.0/24 lookup main priority 5 2>/dev/null
  rm -f /tmp/e2e-gre-cfg.json /tmp/e2e-gre-users.json /tmp/e2e-gre-tasks.json
}
trap cleanup EXIT

echo "=== 1. veth + namespace"
ip netns add "$NS"
ip link add veth-gre-host type veth peer name veth-gre-ns
ip link set veth-gre-ns netns "$NS"
ip addr replace 10.99.1.2/24 dev veth-gre-host
ip link set veth-gre-host up
ip netns exec "$NS" ip addr replace 10.99.1.1/24 dev veth-gre-ns
ip netns exec "$NS" ip link set veth-gre-ns up
ip netns exec "$NS" ip link set lo up
ip netns exec "$NS" ping -c 1 -W 1 10.99.1.2 >/dev/null && echo "underlay OK"

echo "=== 2. 对端手工建 GRE（模拟另一台 router-re）"
ip netns exec "$NS" ip tunnel add "$GRE_IF" mode gre local 10.99.1.1 remote 10.99.1.2
ip netns exec "$NS" ip addr add 10.30.1.2/30 dev "$GRE_IF"
ip netns exec "$NS" ip link set "$GRE_IF" up
ip netns exec "$NS" ip addr add 10.40.2.1/24 dev lo
ip netns exec "$NS" ip route add 10.40.1.0/24 dev "$GRE_IF" src 10.40.2.1
ip -n "$NS" -o link show "$GRE_IF" | head -1

echo "=== 3. 本机私有网段"
ip addr replace 10.40.1.1/24 dev lo

# Tailscale installs ip rules pointing several private ranges at table 52,
# with priority above main. The test subnets fall inside them, so without
# this the packets leave via tailscale0 and the tunnel looks broken.
ip rule add to 10.40.2.0/24 lookup main priority 5 2>/dev/null

echo "=== 4. 启动 mgmtd 并通 API 建隧道（注意：不传 enabled）"
MGM_ADDR=":$PORT" MGM_SESSION_SECRET="gre-e2e-secret-0123456789" \
MGM_ADMIN_PASSWORD="test12345" MGM_CONFIG_FILE=/tmp/e2e-gre-cfg.json \
MGM_USER_FILE=/tmp/e2e-gre-users.json MGM_TASK_STORE=/tmp/e2e-gre-tasks.json \
  "$BIN" > /tmp/e2e-gre.log 2>&1 &
sleep 3
TOK=$(curl -s -m 8 -X POST "http://127.0.0.1:$PORT/api/v1/auth/login" \
  -H 'content-type: application/json' -d '{"username":"admin","password":"test12345"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin).get("token",""))')
if [ -z "$TOK" ]; then echo "FATAL: 拿不到 token"; exit 1; fi

# Deliberately omits "enabled". An absent field must mean on: a plain bool
# would decode to false, apply would delete the link instead of creating it,
# and nothing would report a problem.
curl -s -m 10 -X POST "http://127.0.0.1:$PORT/api/v1/tunnel/gre" \
  -H "Authorization: Bearer $TOK" -H 'content-type: application/json' \
  -d "[{\"name\":\"$GRE_IF\",\"local\":\"10.99.1.2\",\"remote\":\"10.99.1.1\",
        \"address\":\"10.30.1.1/30\",\"ttl\":64}]"; echo

echo "=== 5. apply"
curl -s -m 20 -X POST "http://127.0.0.1:$PORT/api/v1/tunnel/gre/apply" \
  -H "Authorization: Bearer $TOK"; echo
sleep 2

echo "=== 6. 内核里的接口"
ip -o link show "$GRE_IF" 2>&1 | head -1
ip -o addr show "$GRE_IF" 2>&1 | head -1

echo "=== 7. 隧道内地址互通"
ping -c 2 -W 2 -I 10.30.1.1 10.30.1.2 2>&1 | tail -2

echo "=== 8. 去往对端私有网段的路由（mesh 会自动做这一步）"
ip route replace 10.40.2.0/24 dev "$GRE_IF" src 10.40.1.1
ip route get 10.40.2.1 from 10.40.1.1 2>&1 | head -1

echo "=== 9. 穿隧道 ping 10.40.1.1 -> 10.40.2.1"
ping -c 3 -W 2 -I 10.40.1.1 10.40.2.1 2>&1 | tail -2

echo "=== 10. 反向 ping"
ip netns exec "$NS" ping -c 3 -W 2 -I 10.40.2.1 10.40.1.1 2>&1 | tail -2

echo "=== 11. GRE 封装确认（proto 47）"
timeout 5 tcpdump -i veth-gre-host -c 1 -n proto 47 2>/dev/null | tail -1 || echo "(tcpdump 不可用)"

echo "=== 12. 接口计数器"
ip -s link show "$GRE_IF" 2>/dev/null | tail -3

echo
echo "判据：第 5 步 applied 要等于隧道数（disabled 应为 0），第 6 步接口要存在，"
echo "第 9/10 步要 0% 丢包，第 11 步要看到 GREv0。"
