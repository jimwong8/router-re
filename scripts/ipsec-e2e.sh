#!/usr/bin/env bash
# End-to-end proof that the IPsec module negotiates, not just renders config.
#
# Two mgmtd instances drive two strongSwan daemons through the product's own
# API. Then this asks the kernel whether an SA exists and whether a packet
# crosses it — the part that "config loaded successfully" never answers.
#
# Usage:  sudo bash scripts/ipsec-e2e.sh <peer-ip>
#
# Requirements on the peer: mgmtd binary at $BIN, strongswan-starter running,
# libndpi present (the binary links it), root SSH key auth.
#
# What it does, in order:
#   1. puts 10.20.1.1/24 on this host's lo and 10.20.2.1/24 on the peer's lo —
#      these stand in for the two private networks being joined
#   2. starts mgmtd on both ends (18095 / 18096)
#   3. POSTs an initiator conn here and a responder conn there, via the API
#   4. applies on both ends
#   5. waits, then checks SA, xfrm state, and pings across the tunnel
#
# Everything it changes is scoped: lo addresses, /etc/swanctl/conf.d/router-re.conf
# (written by the module itself), and two mgmtd processes it starts.
set -u

PEER=${1:-10.100.1.15}
PORT_LOCAL=${PORT_LOCAL:-18095}
PORT_PEER=${PORT_PEER:-18096}
PSK=${PSK:-routerre-e2e-psk-2026}
LOCAL_TS=10.20.1.0/24
PEER_TS=10.20.2.0/24
BIN=${BIN:-/tmp/mgmtd-ui}
SSH_OPTS="-i /home/jimwong/.ssh/id_ed25519 -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null"

login() {  # $1=baseurl -> token
  curl -s -m 8 -X POST "$1/api/v1/auth/login" -H 'content-type: application/json' \
    -d '{"username":"admin","password":"test12345"}' \
    | python3 -c 'import sys,json;print(json.load(sys.stdin).get("token",""))'
}

echo "=== 1. 两端待互通网段"
ip addr replace 10.20.1.1/24 dev lo
ip -o addr show lo | grep 10.20
ssh $SSH_OPTS root@$PEER 'ip addr replace 10.20.2.1/24 dev lo; ip -o addr show lo | grep 10.20'

echo "=== 2. 启动两端 mgmtd"
MGM_ADDR=":$PORT_LOCAL" MGM_SESSION_SECRET="e2e-local-secret-0123456789" \
MGM_ADMIN_PASSWORD="test12345" MGM_CONFIG_FILE=/tmp/e2e-local-cfg.json \
MGM_USER_FILE=/tmp/e2e-local-users.json MGM_TASK_STORE=/tmp/e2e-local-tasks.json \
  "$BIN" > /tmp/e2e-local.log 2>&1 &
echo $! > /tmp/e2e-local.pid
sleep 3
ssh $SSH_OPTS root@$PEER \
  "MGM_ADDR=:$PORT_PEER MGM_SESSION_SECRET=e2e-peer-secret-0123456789 \
   MGM_ADMIN_PASSWORD=test12345 MGM_CONFIG_FILE=/tmp/e2e-peer-cfg.json \
   MGM_USER_FILE=/tmp/e2e-peer-users.json MGM_TASK_STORE=/tmp/e2e-peer-tasks.json \
   nohup $BIN > /tmp/e2e-peer.log 2>&1 & sleep 3"
sleep 2
echo "local health: $(curl -s -m 5 http://127.0.0.1:$PORT_LOCAL/api/v1/health)"
echo "peer  health: $(curl -s -m 5 http://$PEER:$PORT_PEER/api/v1/health)"

TL=$(login "http://127.0.0.1:$PORT_LOCAL")
TP=$(login "http://$PEER:$PORT_PEER")
if [ -z "$TL" ] || [ -z "$TP" ]; then echo "FATAL: 取不到 token"; exit 1; fi

# The endpoint takes a bare array. An object wrapper is rejected with
# "cannot unmarshal object into Go value of type []ipsec.Conn".
echo "=== 3. API 写入本机连接（发起方）"
curl -s -m 10 -X POST "http://127.0.0.1:$PORT_LOCAL/api/v1/tunnel/ipsec" \
  -H "Authorization: Bearer $TL" -H 'content-type: application/json' -d "[{
    \"name\":\"e2e\",\"role\":\"initiator\",
    \"local\":\"$(ip -4 -o addr show scope global | awk '{print $4}' | cut -d/ -f1 | head -1)\",
    \"remote\":\"$PEER\",
    \"local_ts\":[\"$LOCAL_TS\"],\"remote_ts\":[\"$PEER_TS\"],
    \"psk\":\"$PSK\",\"enabled\":true}]"; echo

echo "=== 4. API 写入对端连接（响应方）"
curl -s -m 10 -X POST "http://$PEER:$PORT_PEER/api/v1/tunnel/ipsec" \
  -H "Authorization: Bearer $TP" -H 'content-type: application/json' -d "[{
    \"name\":\"e2e\",\"role\":\"responder\",
    \"local\":\"$PEER\",\"remote\":\"$(ip -4 -o addr show scope global | awk '{print $4}' | cut -d/ -f1 | head -1)\",
    \"local_ts\":[\"$PEER_TS\"],\"remote_ts\":[\"$LOCAL_TS\"],
    \"psk\":\"$PSK\",\"enabled\":true}]"; echo

echo "=== 5. 两端 apply"
curl -s -m 20 -X POST "http://$PEER:$PORT_PEER/api/v1/tunnel/ipsec/apply" \
  -H "Authorization: Bearer $TP"; echo
curl -s -m 20 -X POST "http://127.0.0.1:$PORT_LOCAL/api/v1/tunnel/ipsec/apply" \
  -H "Authorization: Bearer $TL"; echo

echo "=== 6. 等协商"
sleep 8

echo "=== 7. SA 状态（本机）"
swanctl --list-sas 2>/dev/null | grep -vE 'agent plugin|test-vectors' | head -14

echo "=== 8. ESP 计数器（本机，两个方向都应有非零字节）"
ip -s xfrm state 2>/dev/null | grep -E 'proto esp spi|bytes\b' | head -6

echo "=== 9. 穿隧道 ping 10.20.1.1 -> 10.20.2.1"
ping -c 3 -W 2 -I 10.20.1.1 10.20.2.1 2>&1 | tail -3

echo "=== 10. 反向 ping"
ssh $SSH_OPTS root@$PEER 'ping -c 3 -W 2 -I 10.20.2.1 10.20.1.1 2>&1 | tail -3'

echo "=== 11. 计数器是否随 ping 增长"
ip -s xfrm state 2>/dev/null | grep -A4 'proto esp spi' | grep -E '[0-9]+\(bytes\)' | head -4

echo
echo "判据：第 7 步要有 ESTABLISHED + INSTALLED，第 9/10 步要有回包，"
echo "第 11 步字节数要大于第 8 步。三者同时成立才叫隧道通了。"
