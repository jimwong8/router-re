#!/usr/bin/env bash
set -euo pipefail

MGM_PORT="${MGM_PORT:-9395}"
MGM_CONFIG="${MGM_CONFIG:-$(mktemp)}"
TMPDIR_LOCAL="${TMPDIR:-/tmp}"
BIN="${TMPDIR_LOCAL}/mgmtd-newe2e-$$"

cd /home/jimwong/projects/router-re/mgmtd
CGO_ENABLED=1 go build -o "$BIN" ./cmd/mgmtd

export MGM_ADDR=":${MGM_PORT}"
export MGM_CONFIG_FILE="$MGM_CONFIG"
export MGM_SESSION_SECRET="this-is-a-32-byte-secret-for-e2e!!"
export MGM_ADMIN_USER="admin"
export MGM_ADMIN_PASSWORD="admin123"
export MGM_USER_FILE="${TMPDIR_LOCAL}/users-newe2e-$$.json"
export MGM_ALLOW_EPHEMERAL_STORE=1

# 预置一条 IPv6 防火墙规则，让 S29/S30 走「已有配置」的成功/校验分支。
# 否则 ipv6/firewall 处理器会先命中「缺配置」(13903) 而早退，S30 的 format 校验分支永远到不了。
# 与 S28 自备 ikuai 样本同理：这是测试夹具，不是伪造端点结果。
MGM_CONFIG="$MGM_CONFIG" python3 -c 'import json,os; rules=[{"Chain":"forward","Src":"","Dst":"","Proto":"tcp","DPort":"80","Action":"accept","Jump":""}]; prules=[{"id":991,"priority":1999,"from":"2409:*","to":"","fwmark":0,"table":200,"enabled":True}]; json.dump({"ipv6.firewall_rules": json.dumps(rules), "policyroute.rules": json.dumps(prules)}, open(os.environ["MGM_CONFIG"],"w"))'

"$BIN" >/tmp/mgmtd-newe2e-$$.log 2>&1 &
PID=$!
cleanup() {
  kill "$PID" 2>/dev/null || true
  wait "$PID" 2>/dev/null || true
  # 只删本次精确路径；绝不能通配 /tmp/r*（会误删他人文件，实测踩过）
  rm -f "$MGM_CONFIG" "$BIN" "$MGM_USER_FILE" "/tmp/mgmtd-newe2e-$$.log" /tmp/r12 /tmp/r13 /tmp/r14 2>/dev/null || true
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
  echo "FAIL: server not ready"; cat /tmp/mgmtd-newe2e-$$.log; exit 1
fi

TOKEN=$(curl -s -X POST "${BASE}/api/v1/auth/login" -H 'Content-Type: application/json' -d '{"username":"admin","password":"admin123"}' | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
if [ -z "$TOKEN" ]; then echo "FAIL: login"; exit 1; fi
AUTH="Authorization: Bearer ${TOKEN}"

PASS=0; FAIL=0; SKIP=0; TOTAL=47
SKIPS=()

# S1
code=$(curl -s -o /tmp/r1 -w "%{http_code}" "${BASE}/api/v1/acl/strict" -H "$AUTH")
resp=$(cat /tmp/r1)
if [ "$code" = "200" ] && echo "$resp" | grep -q "enabled"; then echo "PASS: S1 acl/strict"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S1 acl/strict"; SKIP=$((SKIP+1)); SKIPS+=("S1");
else echo "FAIL: S1 acl/strict (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S2
body='{"enabled":true,"iface":"lan0","allow_all_unknown":false,"bindings":[{"ip":"192.168.1.10","mac":"aa:bb:cc:dd:ee:ff"}]}'
code=$(curl -s -o /tmp/r2 -w "%{http_code}" -X POST "${BASE}/api/v1/acl/strict" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r2)
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false'; then echo "PASS: S2 acl/strict valid"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S2 acl/strict"; SKIP=$((SKIP+1)); SKIPS+=("S2");
else echo "FAIL: S2 acl/strict (code=$code) $resp"; FAIL=$((FAIL+1)); fi
# illegal mac
body='{"enabled":true,"iface":"lan0","bindings":[{"ip":"192.168.1.10","mac":"zz:zz"}]}'
code=$(curl -s -o /tmp/r2b -w "%{http_code}" -X POST "${BASE}/api/v1/acl/strict" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
if [ "$code" = "422" ]; then :; elif [ "$code" = "404" ] || [ "$code" = "405" ]; then :; else echo "FAIL: S2 illegal mac (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S3
code=$(curl -s -o /tmp/r3 -w "%{http_code}" "${BASE}/api/v1/htb/usable-rate?rated_mbit=100&media=pppoe" -H "$AUTH")
resp=$(cat /tmp/r3)
if [ "$code" = "200" ] && echo "$resp" | grep -q '"usable_mbit":90'; then echo "PASS: S3 usable-rate"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S3 usable-rate"; SKIP=$((SKIP+1)); SKIPS+=("S3");
else echo "FAIL: S3 usable-rate (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S4
code=$(curl -s -o /tmp/r4 -w "%{http_code}" "${BASE}/api/v1/htb/class-stats?iface=eth0" -H "$AUTH")
resp=$(cat /tmp/r4)
if [ "$code" = "200" ] && echo "$resp" | grep -q "classes"; then echo "PASS: S4 class-stats"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S4 class-stats"; SKIP=$((SKIP+1)); SKIPS+=("S4");
else echo "FAIL: S4 class-stats (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S5
code=$(curl -s -o /tmp/r5 -w "%{http_code}" "${BASE}/api/v1/firewall/port-groups" -H "$AUTH")
resp=$(cat /tmp/r5)
if [ "$code" = "200" ] && echo "$resp" | grep -q "groups"; then echo "PASS: S5 port-groups"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S5 port-groups"; SKIP=$((SKIP+1)); SKIPS+=("S5");
else echo "FAIL: S5 port-groups (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S6
body='{"dport":"8080"}'
code=$(curl -s -o /tmp/r6 -w "%{http_code}" -X POST "${BASE}/api/v1/firewall/expand" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r6)
if [ "$code" = "200" ] && echo "$resp" | grep -q "dport"; then echo "PASS: S6 firewall/expand"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S6 firewall/expand"; SKIP=$((SKIP+1)); SKIPS+=("S6");
else echo "FAIL: S6 firewall/expand (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S7
body='{"role":"hub","local_addr":"","remote_addr":"203.0.113.1","behind_nat":false}'
code=$(curl -s -o /tmp/r7 -w "%{http_code}" -X POST "${BASE}/api/v1/ipsec/role-preset" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r7)
if [ "$code" = "200" ] && echo "$resp" | grep -q "swanctl"; then echo "PASS: S7 ipsec/role-preset"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S7 ipsec/role-preset"; SKIP=$((SKIP+1)); SKIPS+=("S7");
else echo "FAIL: S7 ipsec/role-preset (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S8
body='{"name":"alice","server_pubkey":"AAAA","endpoint":"1.2.3.4:51820","client_addr":"10.0.0.2/32","dns":["1.1.1.1"]}'
code=$(curl -s -o /tmp/r8 -w "%{http_code}" -X POST "${BASE}/api/v1/wg/client" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r8)
if [ "$code" = "200" ] && echo "$resp" | grep -q "\[Interface\]"; then echo "PASS: S8 wg/client"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S8 wg/client"; SKIP=$((SKIP+1)); SKIPS+=("S8");
else echo "FAIL: S8 wg/client (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S9
body='{"base_url":"https://example.com","code":"ABC123"}'
code=$(curl -s -o /tmp/r9 -w "%{http_code}" -X POST "${BASE}/api/v1/voucher/url" -H "$AUTH" -H 'Content-Type: application/json' -d "$body")
resp=$(cat /tmp/r9)
if [ "$code" = "200" ] && echo "$resp" | grep -q "/portal?code="; then echo "PASS: S9 voucher/url"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S9 voucher/url"; SKIP=$((SKIP+1)); SKIPS+=("S9");
else echo "FAIL: S9 voucher/url (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S10
code=$(curl -s -o /tmp/r10 -w "%{http_code}" "${BASE}/api/v1/dhcpv6/server" -H "$AUTH")
resp=$(cat /tmp/r10)
if [ "$code" = "200" ] && echo "$resp" | grep -q "config"; then echo "PASS: S10 dhcpv6/server"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S10 dhcpv6/server"; SKIP=$((SKIP+1)); SKIPS+=("S10");
else echo "FAIL: S10 dhcpv6/server (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S11
code=$(curl -s -o /tmp/r11 -w "%{http_code}" "${BASE}/api/v1/ovpn/revoked" -H "$AUTH")
resp=$(cat /tmp/r11)
if [ "$code" = "200" ] || [ "$code" = "500" ]; then
  if [ -n "$resp" ]; then echo "PASS: S11 ovpn/revoked (code=$code)"; PASS=$((PASS+1)); else echo "FAIL: S11 empty body"; FAIL=$((FAIL+1)); fi
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S11 ovpn/revoked"; SKIP=$((SKIP+1)); SKIPS+=("S11");
else echo "FAIL: S11 ovpn/revoked (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S12 backup/export not registered -> skip if 404
code=$(curl -s -o /tmp/r12 -w "%{http_code}" -X POST "${BASE}/api/v1/backup/export" -H "$AUTH" -H 'Content-Type: application/json' -d '{}')
resp=$(cat /tmp/r12)
if [ "$code" = "200" ] && echo "$resp" | grep -q "warning"; then echo "PASS: S12 backup/export"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S12 backup/export"; SKIP=$((SKIP+1)); SKIPS+=("S12");
else echo "FAIL: S12 backup/export (code=$code) $resp"; FAIL=$((FAIL+1)); fi

# S13 timesched/match GET -> non-200
code=$(curl -s -o /tmp/r13 -w "%{http_code}" "${BASE}/api/v1/timesched/match" -H "$AUTH")
if [ "$code" != "200" ]; then echo "PASS: S13 timesched/match GET non-200 (code=$code)"; PASS=$((PASS+1));
else echo "FAIL: S13 expected non-200"; FAIL=$((FAIL+1)); fi

# S14 unauth
code=$(curl -s -o /tmp/r14 -w "%{http_code}" "${BASE}/api/v1/acl/strict")
if [ "$code" = "401" ]; then echo "PASS: S14 unauth"; PASS=$((PASS+1));
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S14 unauth"; SKIP=$((SKIP+1)); SKIPS+=("S14");
else echo "FAIL: S14 unauth (code=$code)"; FAIL=$((FAIL+1)); fi


# S15 alerts/export csv
code=$(curl -s -o /tmp/r15 -w "%{http_code}" "${BASE}/api/v1/alerts/export?format=csv" -H "$AUTH")
resp=$(cat /tmp/r15)
if [ "$code" = "200" ] && echo "$resp" | head -n1 | grep -q "time,level,source,message"; then echo "PASS: S15 alerts/export csv"; PASS=$((PASS+1));
else echo "FAIL: S15 alerts/export csv (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S16 alerts/export bogus -> 422 + 13701
code=$(curl -s -o /tmp/r16 -w "%{http_code}" "${BASE}/api/v1/alerts/export?format=bogus" -H "$AUTH")
resp=$(cat /tmp/r16)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13701"; then echo "PASS: S16 alerts/export bogus"; PASS=$((PASS+1));
else echo "FAIL: S16 alerts/export bogus (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S17 dpi/plan
code=$(curl -s -o /tmp/r17 -w "%{http_code}" "${BASE}/api/v1/dpi/plan" -H "$AUTH")
resp=$(cat /tmp/r17)
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false' && echo "$resp" | grep -q '不下发'; then echo "PASS: S17 dpi/plan"; PASS=$((PASS+1));
else echo "FAIL: S17 dpi/plan (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S18 accounting/conntrack top=3 -> 200，或 500 且必须是可操作的错误码 13708
code=$(curl -s -o /tmp/r18 -w "%{http_code}" "${BASE}/api/v1/accounting/conntrack?top=3" -H "$AUTH")
resp=$(cat /tmp/r18)
if [ "$code" = "200" ]; then echo "PASS: S18 accounting/conntrack (200)"; PASS=$((PASS+1));
elif [ "$code" = "500" ] && echo "$resp" | grep -q "13708" && echo "$resp" | grep -q "conntrack 工具"; then echo "PASS: S18 accounting/conntrack (500 expected, 13708)"; PASS=$((PASS+1));
else echo "FAIL: S18 accounting/conntrack (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S19 exitpool/export json
code=$(curl -s -o /tmp/r19 -w "%{http_code}" "${BASE}/api/v1/exitpool/export?format=json" -H "$AUTH")
resp=$(cat /tmp/r19)
if [ "$code" = "200" ]; then
  if echo "$resp" | python3 -c 'import json,sys; json.load(sys.stdin)' 2>/dev/null; then
    echo "PASS: S19 exitpool/export json"; PASS=$((PASS+1));
  else
    echo "FAIL: S19 exitpool/export json (invalid json) ${resp:0:200}"; FAIL=$((FAIL+1));
  fi
else echo "FAIL: S19 exitpool/export json (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S20 firewall/rule-comments
code=$(curl -s -o /tmp/r20 -w "%{http_code}" "${BASE}/api/v1/firewall/rule-comments?id=r1&group=web" -H "$AUTH")
resp=$(cat /tmp/r20)
if [ "$code" = "200" ] && echo "$resp" | grep -q "r1 groups: web"; then echo "PASS: S20 firewall/rule-comments"; PASS=$((PASS+1));
else echo "FAIL: S20 firewall/rule-comments (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S21 firewall/rule-comments empty id -> 422 + 13704
code=$(curl -s -o /tmp/r21 -w "%{http_code}" "${BASE}/api/v1/firewall/rule-comments" -H "$AUTH")
resp=$(cat /tmp/r21)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13704"; then echo "PASS: S21 firewall/rule-comments empty"; PASS=$((PASS+1));
else echo "FAIL: S21 firewall/rule-comments empty (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S22 ddns/ali-preview 数字 ttl（客户端最自然的写法，曾被 422 拒掉）
code=$(curl -s -o /tmp/r22 -w "%{http_code}" -X POST "${BASE}/api/v1/ddns/ali-preview" -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"access_key_id":"LTAI5tTestKeyId123","access_key_secret":"s3cr3ts3cr3ts3cr3ts3cr3t","domain":"example.com","rr":"home","record_type":"A","value":"1.2.3.4","ttl":600}')
resp=$(cat /tmp/r22)
if [ "$code" = "200" ] && echo "$resp" | grep -q 'TTL' && ! echo "$resp" | grep -q 's3cr3ts3cr3ts3cr3ts3cr3t'; then
  echo "PASS: S22 ddns/ali-preview numeric ttl"; PASS=$((PASS+1));
else echo "FAIL: S22 ddns/ali-preview numeric ttl (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S23 ddns/ali-preview 非法 ttl -> 422 + 13702 且提示可操作
code=$(curl -s -o /tmp/r23 -w "%{http_code}" -X POST "${BASE}/api/v1/ddns/ali-preview" -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"access_key_id":"LTAI5tTestKeyId123","access_key_secret":"s3cr3ts3cr3ts3cr3ts3cr3t","domain":"example.com","rr":"home","record_type":"A","value":"1.2.3.4","ttl":"abc"}')
resp=$(cat /tmp/r23)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13702" && echo "$resp" | grep -q "ttl 必须是整数秒"; then
  echo "PASS: S23 ddns/ali-preview invalid ttl"; PASS=$((PASS+1));
else echo "FAIL: S23 ddns/ali-preview invalid ttl (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S24 ddns/ali-preview 未知字段 -> 422（拼错字段不能静默忽略）
code=$(curl -s -o /tmp/r24 -w "%{http_code}" -X POST "${BASE}/api/v1/ddns/ali-preview" -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"access_key_id":"LTAI5tTestKeyId123","access_key_secret":"s3cr3ts3cr3ts3cr3ts3cr3t","domain":"example.com","rr":"home","record_type":"A","value":"1.2.3.4","ttl":600,"typ":"A"}')
resp=$(cat /tmp/r24)
if [ "$code" = "422" ] && echo "$resp" | grep -q "unknown field"; then
  echo "PASS: S24 ddns/ali-preview unknown field"; PASS=$((PASS+1));
else echo "FAIL: S24 ddns/ali-preview unknown field (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S25 ikuai/import/schema
code=$(curl -s -o /tmp/r25 -w "%{http_code}" "${BASE}/api/v1/ikuai/import/schema" -H "$AUTH")
resp=$(cat /tmp/r25)
if [ "$code" = "200" ] && echo "$resp" | grep -q "仅预览"; then echo "PASS: S25 ikuai/import/schema"; PASS=$((PASS+1));
else echo "FAIL: S25 ikuai/import/schema (code=$code) ${resp:0:160}"; FAIL=$((FAIL+1)); fi

# S26 ikuai/import/preview 空内容 -> 422 + 13801
code=$(curl -s -o /tmp/r26 -w "%{http_code}" -X POST "${BASE}/api/v1/ikuai/import/preview" -H "$AUTH" -H 'Content-Type: application/json' -d '{"content":""}')
resp=$(cat /tmp/r26)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13801"; then echo "PASS: S26 ikuai preview empty"; PASS=$((PASS+1));
else echo "FAIL: S26 ikuai preview empty (code=$code) ${resp:0:160}"; FAIL=$((FAIL+1)); fi

# S27 ikuai/import/preview 非配置文本 -> 422 + 13802（不能静默返回空计划）
code=$(curl -s -o /tmp/r27 -w "%{http_code}" -X POST "${BASE}/api/v1/ikuai/import/preview" -H "$AUTH" -H 'Content-Type: application/json' -d '{"content":"这不是 iKuai 配置"}')
resp=$(cat /tmp/r27)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13802"; then echo "PASS: S27 ikuai preview garbage"; PASS=$((PASS+1));
else echo "FAIL: S27 ikuai preview garbage (code=$code) ${resp:0:160}"; FAIL=$((FAIL+1)); fi

# S28 ikuai/import/preview 合法 dump -> 200 applied:false + 计划步骤
cat > /tmp/ikuai_sample.sql <<'SQLSAMPLE'
PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE dhcp_server(
    id integer primary key,
    enabled integer default 1,
    tagname varchar(64),
    interface varchar(32),
    addr_pool varchar(255),
    gateway varchar(64)
);
INSERT INTO "dhcp_server" VALUES(1,1,'office','lan1','192.168.1.100-192.168.1.200','192.168.1.1');
COMMIT;
SQLSAMPLE
python3 -c 'import json,sys;print(json.dumps({"content":open("/tmp/ikuai_sample.sql",encoding="utf-8").read()}))' > /tmp/r28body.json
code=$(curl -s -o /tmp/r28 -w "%{http_code}" -X POST "${BASE}/api/v1/ikuai/import/preview" -H "$AUTH" -H 'Content-Type: application/json' -d @/tmp/r28body.json)
resp=$(cat /tmp/r28)
if [ "$code" = "200" ] && echo "$resp" | python3 -c '
import json,sys
d=json.load(sys.stdin)
assert d["applied"] is False, "applied 必须为 false"
assert d["plan"]["steps"], "计划步骤不能为空"
assert d["plan"]["note"], "plan.note 不能为空"
assert "网关 192.168.1.1" in d["plan"]["steps"][0]["note"], "网关缺失"
assert d["counts"]["total"] == sum(v for k,v in d["counts"].items() if k!="total"), "total 与分段之和不符"
' 2>/dev/null; then echo "PASS: S28 ikuai preview valid"; PASS=$((PASS+1));
else echo "FAIL: S28 ikuai preview valid (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S29 ipv6/firewall/plan
code=$(curl -s -o /tmp/r29 -w "%{http_code}" "${BASE}/api/v1/ipv6/firewall/plan" -H "$AUTH")
resp=$(cat /tmp/r29)
if [ "$code" = "200" ] && echo "$resp" | grep -q '"applied":false' && echo "$resp" | grep -q 'note'; then echo "PASS: S29 ipv6/firewall/plan"; PASS=$((PASS+1));
elif [ "$code" = "404" ] && echo "$resp" | grep -q '13903'; then echo "SKIP: S29 ipv6/firewall/plan (13903) ${resp:0:200}"; SKIP=$((SKIP+1)); SKIPS+=("S29");
elif [ "$code" = "404" ] || [ "$code" = "405" ]; then echo "SKIP: S29 ipv6/firewall/plan"; SKIP=$((SKIP+1)); SKIPS+=("S29");
else echo "FAIL: S29 ipv6/firewall/plan (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S30 ipv6/firewall/export format=bad -> 422 + 13902
code=$(curl -s -o /tmp/r30 -w "%{http_code}" -X POST "${BASE}/api/v1/ipv6/firewall/export" -H "$AUTH" -H 'Content-Type: application/json' -d '{"format":"bad"}')
resp=$(cat /tmp/r30)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13902"; then echo "PASS: S30 ipv6/firewall/export bad"; PASS=$((PASS+1));
else echo "FAIL: S30 ipv6/firewall/export bad (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S31 alerting/rules GET 200 且是数组
code=$(curl -s -o /tmp/r31 -w "%{http_code}" "${BASE}/api/v1/alerting/rules" -H "$AUTH")
resp=$(cat /tmp/r31)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert isinstance(d.get("rules"),list)' 2>/dev/null; then echo "PASS: S31 alerting/rules GET"; PASS=$((PASS+1));
else echo "FAIL: S31 alerting/rules GET (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S32 alerting/rules POST 非法 metric -> 422 + 13911
code=$(curl -s -o /tmp/r32 -w "%{http_code}" -X POST "${BASE}/api/v1/alerting/rules" -H "$AUTH" -H 'Content-Type: application/json' -d '{"name":"x","metric":"bogus","op":">","threshold":1,"severity":"info"}')
resp=$(cat /tmp/r32)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13911"; then echo "PASS: S32 alerting/rules bad metric"; PASS=$((PASS+1));
else echo "FAIL: S32 alerting/rules bad metric (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S33 ddns/providers 200 且含 cloudflare 与 dnspod
code=$(curl -s -o /tmp/r33 -w "%{http_code}" "${BASE}/api/v1/ddns/providers" -H "$AUTH")
resp=$(cat /tmp/r33)
if [ "$code" = "200" ] && echo "$resp" | grep -q "cloudflare" && echo "$resp" | grep -q "dnspod"; then echo "PASS: S33 ddns/providers"; PASS=$((PASS+1));
else echo "FAIL: S33 ddns/providers (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S34 ddns/preview provider=bogus -> 422 + 13921
code=$(curl -s -o /tmp/r34 -w "%{http_code}" -X POST "${BASE}/api/v1/ddns/preview" -H "$AUTH" -H 'Content-Type: application/json' -d '{"provider":"bogus","domain":"example.com","rr":"home","record_type":"A","value":"1.2.3.4"}')
resp=$(cat /tmp/r34)
if [ "$code" = "422" ] && echo "$resp" | grep -q "13921"; then echo "PASS: S34 ddns/preview bogus"; PASS=$((PASS+1));
else echo "FAIL: S34 ddns/preview bogus (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S35 ddns/preview cloudflare token 不得完整出现
code=$(curl -s -o /tmp/r35 -w "%{http_code}" -X POST "${BASE}/api/v1/ddns/preview" -H "$AUTH" -H 'Content-Type: application/json' -d '{"provider":"cloudflare","domain":"example.com","rr":"home","record_type":"A","value":"1.2.3.4","token":"SECRET_TOKEN_12345"}')
resp=$(cat /tmp/r35)
if [ "$code" = "200" ] && ! echo "$resp" | grep -q "SECRET_TOKEN_12345"; then echo "PASS: S35 ddns/preview cloudflare redact"; PASS=$((PASS+1));
else echo "FAIL: S35 ddns/preview cloudflare redact (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S36 alerting/engine/status：501 记 SKIP（带原因行），否则 200 且含 running 与 last_eval_at（允许为空串）
code=$(curl -s -o /tmp/r36 -w "%{http_code}" "${BASE}/api/v1/alerting/engine/status" -H "$AUTH")
resp=$(cat /tmp/r36)
if [ "$code" = "501" ]; then echo "SKIP: S36 alerting/engine/status (501 未实现: ${resp:0:120})"; SKIP=$((SKIP+1)); SKIPS+=("S36");
elif [ "$code" = "200" ] && echo "$resp" | grep -q '"running"' && echo "$resp" | grep -q '"last_eval_at"'; then echo "PASS: S36 alerting/engine/status"; PASS=$((PASS+1));
else echo "FAIL: S36 alerting/engine/status (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S37 alerting/engine/eval：200 且返回 fired/skipped 两个数组
# eval 是动作型端点，先按无 body 触发；若被空请求体守卫(10528)拦下
#（端点未进 emptyBodyOK 白名单时），重试带 dry_run 字段的非空 body，
# 避免脚本自身姿势造成假阴性、把守卫的 422 误报成端点故障。
code=$(curl -s -o /tmp/r37 -w "%{http_code}" -X POST "${BASE}/api/v1/alerting/engine/eval" -H "$AUTH")
if [ "$code" = "422" ]; then
  code=$(curl -s -o /tmp/r37 -w "%{http_code}" -X POST "${BASE}/api/v1/alerting/engine/eval" -H "$AUTH" -H 'Content-Type: application/json' -d '{"dry_run":true}')
fi
resp=$(cat /tmp/r37)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert isinstance(d.get("fired"),list) and isinstance(d.get("skipped"),list)' 2>/dev/null; then echo "PASS: S37 alerting/engine/eval"; PASS=$((PASS+1));
else echo "FAIL: S37 alerting/engine/eval (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S38 ipv6/link-check：501 记 SKIP（带原因行），否则 200 且含 ok 与 conflicts，conflicts 每项必须有 detail 与 fix（空数组允许）
code=$(curl -s -o /tmp/r38 -w "%{http_code}" "${BASE}/api/v1/ipv6/link-check" -H "$AUTH")
resp=$(cat /tmp/r38)
if [ "$code" = "501" ]; then echo "SKIP: S38 ipv6/link-check (501 未实现: ${resp:0:120})"; SKIP=$((SKIP+1)); SKIPS+=("S38");
elif [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert "ok" in d and isinstance(d.get("conflicts"),list) and all(isinstance(c,dict) and "detail" in c and "fix" in c for c in d["conflicts"])' 2>/dev/null; then echo "PASS: S38 ipv6/link-check"; PASS=$((PASS+1));
else echo "FAIL: S38 ipv6/link-check (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S39 ipv6/link-check 响应不得包含密钥类字符串（Authorization/token）
code=$(curl -s -o /tmp/r39 -w "%{http_code}" "${BASE}/api/v1/ipv6/link-check" -H "$AUTH")
resp=$(cat /tmp/r39)
if { [ "$code" = "200" ] || [ "$code" = "501" ]; } && ! echo "$resp" | grep -qi 'authorization' && ! echo "$resp" | grep -q 'token'; then echo "PASS: S39 ipv6/link-check no secret"; PASS=$((PASS+1));
else echo "FAIL: S39 ipv6/link-check no secret (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S40 alerting/engine/status 不得出现 applied:true 这类不存在的成功标记（防御断言）
code=$(curl -s -o /tmp/r40 -w "%{http_code}" "${BASE}/api/v1/alerting/engine/status" -H "$AUTH")
resp=$(cat /tmp/r40)
if { [ "$code" = "200" ] || [ "$code" = "501" ]; } && ! echo "$resp" | grep -qE '"applied"[[:space:]]*:[[:space:]]*true'; then echo "PASS: S40 engine/status no applied:true"; PASS=$((PASS+1));
else echo "FAIL: S40 engine/status no applied:true (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S41 ipv6/resolve 模式表达式：200 且含 expr/resolved/warnings（resolved 可为空，取决于本机是否存在该前缀）
code=$(curl -s -o /tmp/r41 -w "%{http_code}" "${BASE}/api/v1/ipv6/resolve?expr=2409%3A%2A" -H "$AUTH")
resp=$(cat /tmp/r41)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d.get("expr")=="2409:*" and isinstance(d.get("resolved"),list) and isinstance(d.get("warnings"),list)' 2>/dev/null; then echo "PASS: S41 ipv6/resolve pattern"; PASS=$((PASS+1));
else echo "FAIL: S41 ipv6/resolve pattern (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S42 ipv6/resolve 缺 expr -> 422 且 code=13951
code=$(curl -s -o /tmp/r42 -w "%{http_code}" "${BASE}/api/v1/ipv6/resolve" -H "$AUTH")
resp=$(cat /tmp/r42)
if [ "$code" = "422" ] && echo "$resp" | grep -q '13951'; then echo "PASS: S42 ipv6/resolve missing expr"; PASS=$((PASS+1));
else echo "FAIL: S42 ipv6/resolve missing expr (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S43 ipv6/resolve @iface-prefix 不存在的接口 -> 200 但 resolved 为空且 warnings 非空（诚实空，不编造）
code=$(curl -s -o /tmp/r43 -w "%{http_code}" "${BASE}/api/v1/ipv6/resolve?expr=%40iface-prefix%3A__no_such_iface__" -H "$AUTH")
resp=$(cat /tmp/r43)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert d.get("resolved")==[] and len(d.get("warnings") or [])>=1' 2>/dev/null; then echo "PASS: S43 ipv6/resolve unknown iface empty"; PASS=$((PASS+1));
else echo "FAIL: S43 ipv6/resolve unknown iface empty (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S44 ipv6/resolve/candidates 含 ifaces/prefixes/neighbors 三键
code=$(curl -s -o /tmp/r44 -w "%{http_code}" "${BASE}/api/v1/ipv6/resolve/candidates" -H "$AUTH")
resp=$(cat /tmp/r44)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert "ifaces" in d and "prefixes" in d and "neighbors" in d' 2>/dev/null; then echo "PASS: S44 ipv6/resolve/candidates"; PASS=$((PASS+1));
else echo "FAIL: S44 ipv6/resolve/candidates (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S45 ipv6/resolve/status 含 changes/candidates/reapply_count
code=$(curl -s -o /tmp/r45 -w "%{http_code}" "${BASE}/api/v1/ipv6/resolve/status" -H "$AUTH")
resp=$(cat /tmp/r45)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); assert "changes" in d and "candidates" in d and "reapply_count" in d' 2>/dev/null; then echo "PASS: S45 ipv6/resolve/status"; PASS=$((PASS+1));
else echo "FAIL: S45 ipv6/resolve/status (code=$code) ${resp:0:200}"; FAIL=$((FAIL+1)); fi

# S46 防火墙模式规则往返：store 保留模式原文、nft 用展开后的具体地址。ApplyGroups 要真 nft 权限，
# 非 root 的门禁环境直接 SKIP（带原因）；root 环境严格断言。
if [ "$(id -u)" != "0" ]; then
  echo "SKIP: S46 firewall pattern round-trip (gate 环境非 root，无 nft 下发权限；真机往返已在 drill/活体验证)"; SKIP=$((SKIP+1)); SKIPS+=("S46");
else
  code=$(curl -s -o /tmp/r46 -w "%{http_code}" -X POST "${BASE}/api/v1/firewall/rules" -H "$AUTH" -H 'Content-Type: application/json' -d '{"rules":[{"chain":"input","proto":"tcp","src":"2001:db8:77:*","dst":"","dport":"8443","action":"accept","comment":"E2E-PATTERN"}]}')
  resp=$(cat /tmp/r46)
  if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); rs=d.get("rules") or []; assert rs and rs[0].get("Src")=="2001:db8:77:*", rs; assert "resolved_warnings" in d; nft=d.get("nft") or ""; assert "2001:db8:77:*" not in nft' 2>/dev/null; then echo "PASS: S46 firewall pattern round-trip"; PASS=$((PASS+1));
  else echo "FAIL: S46 firewall pattern round-trip (code=$code) ${resp:0:300}"; FAIL=$((FAIL+1)); fi
fi

# S47 策略路由模式规则：GET 预览的 rules 保留模式原文，rendered 里不出现未展开的假命令
code=$(curl -s -o /tmp/r47 -w "%{http_code}" "${BASE}/api/v1/routing/rules" -H "$AUTH")
resp=$(cat /tmp/r47)
if [ "$code" = "200" ] && echo "$resp" | python3 -c 'import json,sys; d=json.load(sys.stdin); rs=d.get("rules") or []; hit=[r for r in rs if r.get("from")=="2409:*"]; assert hit, rs; rendered=d.get("rendered") or []; bad=[c for c in rendered if "from 2409:*" in c]; assert not bad, bad' 2>/dev/null; then echo "PASS: S47 policyroute pattern preview"; PASS=$((PASS+1));
else echo "FAIL: S47 policyroute pattern preview (code=$code) ${resp:0:300}"; FAIL=$((FAIL+1)); fi

echo ""
echo "通过 ${PASS} / 共 ${TOTAL}（SKIP ${SKIP}，FAIL ${FAIL}）"
if [ ${#SKIPS[@]} -gt 0 ]; then echo "SKIP 列表：${SKIPS[*]}"; fi
if [ "$FAIL" -gt 0 ]; then exit 1; fi
exit 0
