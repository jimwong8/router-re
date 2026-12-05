#!/bin/bash
# 把 132 上的 mgmtd 超管口令从出厂默认换成随机强口令，并同步给 agent。
# 幂等：口令文件已存在就直接复用，不会把一个已经改过的设备再改一次。
set -uo pipefail

PWFILE=/root/.mgmtd-admin-password
OLD_DEFAULT=admin123
BASE=http://127.0.0.1:9090

if [ ! -s "$PWFILE" ]; then
  umask 077
  python3 -c 'import secrets,string;print("".join(secrets.choice(string.ascii_letters+string.digits) for _ in range(24)))' > "$PWFILE"
  echo "[1] 生成新口令 -> $PWFILE"
else
  echo "[1] 复用工口令文件 $PWFILE"
fi
chmod 600 "$PWFILE"
NEW=$(cat "$PWFILE")
[ ${#NEW} -eq 24 ] || { echo "口令长度异常，停止"; exit 1; }

# 已经有新口令能登录，说明之前改过，跳过改密只同步 env
if curl -s -m 8 -o /dev/null -w '%{http_code}' -X POST $BASE/api/v1/auth/login \
     -H 'content-type: application/json' \
     -d "{\"username\":\"admin\",\"password\":\"$NEW\"}" | grep -q 200; then
  echo "[2] 新口令已生效，跳过改密"
else
  TOK=$(curl -s -m 10 -X POST $BASE/api/v1/auth/login \
        -H 'content-type: application/json' \
        -d "{\"username\":\"admin\",\"password\":\"$OLD_DEFAULT\"}" \
        | python3 -c 'import sys,json;print(json.load(sys.stdin).get("token",""))')
  if [ -z "$TOK" ]; then
    echo "[2] 默认口令登录失败——口令可能已被改过但文件丢失，需人工处理"
    exit 1
  fi
  RESP=$(curl -s -m 10 -X POST $BASE/api/v1/auth/password \
         -H "Authorization: Bearer $TOK" -H 'content-type: application/json' \
         -d "{\"old_password\":\"$OLD_DEFAULT\",\"new_password\":\"$NEW\"}")
  echo "[2] 改密响应: $RESP"
fi

umask 077
printf 'MGM_ADMIN_USER=admin\nMGM_ADMIN_PASSWORD=%s\n' "$NEW" > /etc/router-re/agent.env
chmod 600 /etc/router-re/agent.env
echo "[3] agent env 已同步 (600)"

systemctl restart router-agent.service
sleep 6
echo "[4] agent = $(systemctl is-active router-agent.service)"

NEWC=$(curl -s -m 8 -o /dev/null -w '%{http_code}' -X POST $BASE/api/v1/auth/login \
       -H 'content-type: application/json' \
       -d "{\"username\":\"admin\",\"password\":\"$NEW\"}")
OLDC=$(curl -s -m 8 -o /dev/null -w '%{http_code}' -X POST $BASE/api/v1/auth/login \
       -H 'content-type: application/json' \
       -d "{\"username\":\"admin\",\"password\":\"$OLD_DEFAULT\"}")
echo "[5] 新口令 HTTP=$NEWC（期望 200） 旧默认口令 HTTP=$OLDC（期望 401）"

if [ "$NEWC" = "200" ] && [ "$OLDC" != "200" ]; then
  echo "RESULT=OK"
else
  echo "RESULT=FAIL"
  exit 1
fi
