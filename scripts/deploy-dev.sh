#!/bin/bash
# 一键部署到测试设备。
#
# 每次手工敲 scp + 备份 + mv + restart + 健康检查，出错点很多（我自己就漏过
# 好几次 rm 临时文件、漏过 md5 核对）。这个脚本把这些固定下来：
#
#   构建产物 → 压缩传输 → 备份旧版 → 原子替换 → 重启 → 健康检查 → 失败回滚
#
# 用法：
#   ./scripts/deploy-dev.sh                    # 用当前 /tmp/mgmtd-new
#   ./scripts/deploy-dev.sh --build 1.12.3     # 先构建再部署
#   HOST=10.100.1.132 ./scripts/deploy-dev.sh
#
# 只部署 mgmtd 二进制。router-cloud 体积大且改动少，用 --cloud 单独触发。

set -euo pipefail

HOST="${HOST:-10.100.1.132}"
CLOUD_HOST="${CLOUD_HOST:-100.88.33.61}"
SSH_OPTS=(-o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10)
LOCAL_BIN="${LOCAL_BIN:-/tmp/mgmtd-new}"
REMOTE_DIR="/data/router-re/mgmtd/bin"
REMOTE_BIN="mgmtd-132"
VERSION=""
DO_CLOUD=0

while [ $# -gt 0 ]; do
    case "$1" in
        --build) VERSION="$2"; shift 2 ;;
        --cloud) DO_CLOUD=1; shift ;;
        *) echo "未知参数: $1" >&2; exit 2 ;;
    esac
done

say() { printf '\033[1;36m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m!!\033[0m %s\n' "$*" >&2; exit 1; }

# ---- 1. 构建 ----
if [ -n "$VERSION" ]; then
    say "构建 $VERSION"
    ( cd "$(dirname "$0")/.." && ./scripts/build-all.sh "$VERSION" ) | tail -3
fi
[ -f "$LOCAL_BIN" ] || die "$LOCAL_BIN 不存在，先 --build 或手工构建"

LOCAL_MD5=$(md5sum "$LOCAL_BIN" | cut -d' ' -f1)
LOCAL_SIZE=$(stat -c%s "$LOCAL_BIN")
say "本地 $(basename "$LOCAL_BIN")  ${LOCAL_SIZE} 字节  md5 ${LOCAL_MD5:0:12}"

# ---- 2. 压缩传输 ----
#
# 直接 scp 20MB 要三分钟，gzip 后 10MB，一半时间。设备上有 gzip，
# 不依赖 rsync 的 delta（二进制每次编译全变，delta 效果本来就差）。
say "压缩传输"
TMPGZ=$(mktemp "${TMPDIR:-/tmp}/mgmtd.XXXXXX.gz")
trap 'rm -f "$TMPGZ"' EXIT
gzip -9 -c "$LOCAL_BIN" > "$TMPGZ"
say "  $(stat -c%s "$TMPGZ") 字节（节省 $(( 100 - $(stat -c%s "$TMPGZ") * 100 / LOCAL_SIZE ))%）"

REMOTE_TMP="/tmp/mgmtd-deploy-$$"
timeout 240 scp "${SSH_OPTS[@]}" "$TMPGZ" "root@${HOST}:${REMOTE_TMP}.gz" >/dev/null 2>&1 \
    || die "传输失败"

# ---- 3. 远端：解压、校验、备份、替换、重启、健康检查 ----
#
# 整段在远端 shell 里跑，中间任何一步失败都会回滚：
#   - 解压或 md5 不符 → 直接删临时文件退出，旧版本未动
#   - 替换后起不来 → 用备份恢复并重启
say "部署到 $HOST"
REMOTE_OUT=$(timeout 180 ssh "${SSH_OPTS[@]}" "root@${HOST}" "bash -s" <<EOF
set -euo pipefail
EXPECT_MD5="$LOCAL_MD5"
TMP="${REMOTE_TMP}"
gunzip -c "\${TMP}.gz" > "\${TMP}"
GOT=\$(md5sum "\${TMP}" | cut -d' ' -f1)
if [ "\$GOT" != "\$EXPECT_MD5" ]; then
    echo "MD5_MISMATCH \$GOT"
    rm -f "\${TMP}" "\${TMP}.gz"
    exit 11
fi
cd "${REMOTE_DIR}"
BACKUP="${REMOTE_BIN}.bak-before-deploy-\$(date +%Y%m%d-%H%M%S)"
cp -a "${REMOTE_BIN}" "\$BACKUP"
chmod +x "\${TMP}"
mv -f "\${TMP}" "${REMOTE_BIN}"
rm -f "\${TMP}.gz"
# 备份只留最近 10 个。每次部署都留一个的话，几十次之后磁盘就满了
# （实测 43 个备份占了 948MB）。只删 .bak-*，绝不动本体。
ls -1t ${REMOTE_BIN}.bak-* 2>/dev/null | tail -n +11 | while read -r old; do rm -f "\$old"; done
systemctl restart router-re-mgmtd.service
sleep 6
if ! systemctl is-active --quiet router-re-mgmtd.service; then
    echo "RESTART_FAILED"
    mv -f "\$BACKUP" "${REMOTE_BIN}"
    systemctl restart router-re-mgmtd.service || true
    exit 12
fi
# 健康检查：能登录说明 HTTP 栈和配置库都起来了
UP=\$(grep '^MGM_ADMIN_USER=' /etc/router-re/agent.env | cut -d= -f2-)
PP=\$(grep '^MGM_ADMIN_PASSWORD=' /etc/router-re/agent.env | cut -d= -f2-)
CODE=\$(curl -s -m 8 -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:9090/api/v1/auth/login \
    -H 'content-type: application/json' -d "{\"username\":\"\$UP\",\"password\":\"\$PP\"}" || echo 000)
if [ "\$CODE" != "200" ]; then
    echo "HEALTH_FAILED http=\$CODE"
    mv -f "\$BACKUP" "${REMOTE_BIN}"
    systemctl restart router-re-mgmtd.service || true
    exit 13
fi
echo "OK backup=\$BACKUP"
EOF
) || {
    echo "$REMOTE_OUT" | grep -E 'MD5_MISMATCH|RESTART_FAILED|HEALTH_FAILED' || true
    die "部署失败（已回滚）"
}

BACKUP_NAME=$(echo "$REMOTE_OUT" | sed -n 's/^OK backup=//p')
say "部署成功，备份 ${BACKUP_NAME:-（未知）}"

# ---- 4. 可选：router-cloud ----
if [ "$DO_CLOUD" = "1" ]; then
    say "推送 router-cloud（分块，约 3 分钟）"
    python3 "$HOME/.hermes/skills/devops/remote-execution/scripts/chunk_push.py" \
        /tmp/router-cloud-new /opt/router-cloud/router-cloud 131072 10 2>&1 | tail -2

    # 传完必须重启。漏这一步的后果实测过：二进制是新的（23:37 更新），
    # 进程还是旧的（23:03 启动），磁盘上对、内存里错，所有新代码都不生效。
    say "重启 router-cloud 并核对进程启动时间晚于二进制修改时间"
    timeout 120 ssh "${SSH_OPTS[@]}" "root@${CLOUD_HOST}" "bash -s" <<'CLOUD_EOF'
systemctl restart router-cloud.service
sleep 6
ACTIVE=$(systemctl is-active router-cloud.service)
PID=$(systemctl show router-cloud -p MainPID --value)
STARTED=$(ps -o lstart= -p "$PID" 2>/dev/null)
MODIFIED=$(stat -c %y /opt/router-cloud/router-cloud 2>/dev/null)
echo "  服务=$ACTIVE  进程启动=$STARTED"
echo "  二进制修改=$MODIFIED"
# 进程启动时间必须晚于二进制修改时间，否则说明跑的还是旧代码
if [ -n "$STARTED" ] && [ -n "$MODIFIED" ]; then
    S=$(date -d "$STARTED" +%s 2>/dev/null || echo 0)
    M=$(date -d "$MODIFIED" +%s 2>/dev/null || echo 0)
    if [ "$S" -lt "$M" ]; then
        echo "  !! 进程启动早于二进制修改，新代码没生效"
        exit 21
    fi
fi
[ "$ACTIVE" = "active" ] || exit 22
echo "  OK"
CLOUD_EOF
    [ $? -eq 0 ] || die "router-cloud 重启失败或新代码未生效"
fi

say "完成"
